package agent

import (
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bottext"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

func TestChatSessionEpochAndBinding(t *testing.T) {
	al := &AgentLoop{chatBindings: newChatBindingStore()}
	msg := bus.InboundMessage{Channel: "telegram", ChatID: "42"}

	agentID, key := al.applyChatBinding(msg, "main", "sk_v1_base")
	if agentID != "main" || key != "sk_v1_base" {
		t.Fatalf("initial binding = %s/%s", agentID, key)
	}

	newKey := al.newChatSession(msg, "sk_v1_base")
	if newKey != "sk_v1_base#e1" {
		t.Fatalf("new session key = %q", newKey)
	}
	_, key = al.applyChatBinding(msg, "main", "sk_v1_base")
	if key != "sk_v1_base#e1" {
		t.Fatalf("epoch key = %q", key)
	}

	al.setChatSession(msg, "sk_v1_other")
	_, key = al.applyChatBinding(msg, "main", "sk_v1_base")
	if key != "sk_v1_other" {
		t.Fatalf("explicit binding = %q", key)
	}
}

func TestBatchInputCollectAndSubmit(t *testing.T) {
	al := &AgentLoop{batchInput: newBatchInputStore()}
	sessionKey := "sk_v1_test"

	msg := &bus.InboundMessage{Content: "/batch", Context: bus.InboundContext{ChatType: "direct"}}
	handled, reply := al.handleBatchInput(msg, sessionKey)
	if !handled || !strings.Contains(reply, "Batch input started") {
		t.Fatalf("batch start = %v/%q", handled, reply)
	}
	for _, text := range []string{"first", "second"} {
		msg = &bus.InboundMessage{Content: text, Context: bus.InboundContext{ChatType: "direct"}}
		handled, _ = al.handleBatchInput(msg, sessionKey)
		if !handled {
			t.Fatal("collected message should be handled")
		}
	}
	msg = &bus.InboundMessage{Content: "/send", Context: bus.InboundContext{ChatType: "direct"}}
	handled, _ = al.handleBatchInput(msg, sessionKey)
	if handled {
		t.Fatal("/send should fall through to the agent")
	}
	if msg.Content != "first\nsecond" {
		t.Fatalf("joined content = %q", msg.Content)
	}

	wantDirectOnly := bottext.T(bottext.DefaultLanguage, "command.direct_only")
	for _, chatType := range []string{"group", ""} {
		for _, cmd := range []string{"/batch", "/send", "/cancel"} {
			msg = &bus.InboundMessage{Content: cmd, Context: bus.InboundContext{ChatType: chatType}}
			handled, reply = al.handleBatchInput(msg, sessionKey)
			if !handled || reply != wantDirectOnly {
				t.Fatalf("chatType=%q %s = %v/%q, want true/%q", chatType, cmd, handled, reply, wantDirectOnly)
			}
		}
	}

	// Non-private plain text must not join an active private batch.
	msg = &bus.InboundMessage{Content: "/batch", Context: bus.InboundContext{ChatType: "direct"}}
	if handled, _ = al.handleBatchInput(msg, sessionKey); !handled {
		t.Fatal("expected private /batch to be handled")
	}
	for _, chatType := range []string{"group", ""} {
		msg = &bus.InboundMessage{Content: "leak", Context: bus.InboundContext{ChatType: chatType}}
		handled, reply = al.handleBatchInput(msg, sessionKey)
		if !handled || reply != wantDirectOnly {
			t.Fatalf("chatType=%q collecting text = %v/%q, want true/%q", chatType, handled, reply, wantDirectOnly)
		}
	}
	msg = &bus.InboundMessage{Content: "/send", Context: bus.InboundContext{ChatType: "direct"}}
	handled, reply = al.handleBatchInput(msg, sessionKey)
	if !handled || reply != "No messages were collected." {
		t.Fatalf("expected no leaked messages after non-private text, got %v/%q", handled, reply)
	}
}

func TestBusyQueuePersistsAcrossRestart(t *testing.T) {
	path := t.TempDir() + "/pending-inbound.json"
	first := newBusyQueue(path)
	if ok, err := first.push("sk_v1_test", bus.InboundMessage{
		Channel: "telegram", ChatID: "42", Content: "queued text",
	}); !ok || err != nil {
		t.Fatalf("push failed: ok=%v err=%v", ok, err)
	}

	second := newBusyQueue(path)
	restored := second.load()
	items := restored["sk_v1_test"]
	if len(items) != 1 || items[0].Content != "queued text" {
		t.Fatalf("restored = %+v", restored)
	}
	if items[0].Context.Raw["queue_restored"] != "true" {
		t.Fatalf("restored marker missing: %+v", items[0].Context.Raw)
	}

	second.clear()
	third := newBusyQueue(path)
	if got := third.load(); len(got) != 0 {
		t.Fatalf("clear left entries: %+v", got)
	}
}

func TestTurnJournalRestartNotice(t *testing.T) {
	path := t.TempDir() + "/inflight-turns.json"
	first := newTurnJournal(path)
	first.markStart("sk_v1_test", "telegram", "42")

	second := newTurnJournal(path)
	turns := second.takeInterrupted()
	if len(turns) != 1 || turns[0].Channel != "telegram" || turns[0].ChatID != "42" {
		t.Fatalf("interrupted turns = %+v", turns)
	}
	if got := second.takeInterrupted(); len(got) != 0 {
		t.Fatalf("journal should clear after take: %+v", got)
	}

	second.markStart("sk_v1_done", "telegram", "43")
	second.markEnd("sk_v1_done")
	third := newTurnJournal(path)
	if got := third.takeInterrupted(); len(got) != 0 {
		t.Fatalf("completed turn leaked: %+v", got)
	}
}

func TestApplyContextEnhancement(t *testing.T) {
	cfg := config.DefaultConfig()
	bc := &config.Channel{Type: config.ChannelTelegram}
	bc.ContextEnhancement = &config.ContextEnhancementConfig{
		Group: config.ContextEnhancementScene{
			Enabled: true,
			Fields:  []string{"channel", "senderId"},
			Prompt:  "Answer as the group assistant.",
		},
	}
	cfg.Channels["telegram"] = bc
	al := &AgentLoop{cfg: cfg}

	msg := bus.InboundMessage{
		Channel:  "telegram",
		ChatID:   "c1",
		SenderID: "u1",
		Content:  "hello",
		Context:  bus.InboundContext{Channel: "telegram", ChatID: "c1", ChatType: "group", SenderID: "u1"},
	}
	out := al.applyContextEnhancement(msg)
	if !strings.Contains(out.Content, "<im_source>") ||
		!strings.Contains(out.Content, "senderId: u1") ||
		!strings.Contains(out.Content, "Answer as the group assistant.") {
		t.Fatalf("enhanced content = %q", out.Content)
	}

	cmd := msg
	cmd.Content = "/status"
	if got := al.applyContextEnhancement(cmd); got.Content != "/status" {
		t.Fatalf("command must bypass enhancement, got %q", got.Content)
	}

	bc.ContextEnhancement.Group.Enabled = false
	if got := al.applyContextEnhancement(msg); got.Content != "hello" {
		t.Fatalf("disabled scene must not inject, got %q", got.Content)
	}
}
