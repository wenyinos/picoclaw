package wecom

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
)

func TestWeComMenuCommandRespondsWithTextAndSkipsTurn(t *testing.T) {
	t.Parallel()

	messageBus := bus.NewMessageBus()
	ch := newTestWeComChannel(t, messageBus)

	var commands []wecomCommand
	ch.commandSend = func(cmd wecomCommand, _ time.Duration) (wecomEnvelope, error) {
		commands = append(commands, cmd)
		return wecomTestAck(nil), nil
	}

	msg := wecomIncomingMessage{
		MsgID:    "menu-1",
		ChatID:   "chat-1",
		ChatType: "direct",
		MsgType:  "text",
		Text: &struct {
			Content string `json:"content"`
		}{Content: "/menu"},
	}
	msg.From.UserID = "user-1"

	if err := ch.dispatchIncoming("req-menu", msg); err != nil {
		t.Fatalf("dispatchIncoming() error = %v", err)
	}

	select {
	case inbound := <-messageBus.InboundChan():
		t.Fatalf("menu command must not be dispatched to the agent: %+v", inbound)
	default:
	}
	if _, ok := ch.getTurn("chat-1"); ok {
		t.Fatal("menu command must not create a stream turn")
	}
	if len(commands) != 1 {
		t.Fatalf("commands = %d, want 1", len(commands))
	}
	body, ok := commands[0].Body.(wecomRespondMsgBody)
	if !ok || body.Stream == nil {
		t.Fatalf("body = %#v, want stream response", commands[0].Body)
	}
	if !body.Stream.Finish {
		t.Fatal("menu response should finish the stream")
	}
	if !strings.Contains(body.Stream.Content, "/new") || !strings.Contains(body.Stream.Content, "/menu") {
		t.Fatalf("menu content = %q", body.Stream.Content)
	}
	for _, want := range []string{"/reload", "/model", "/session"} {
		if !strings.Contains(body.Stream.Content, want) {
			t.Fatalf("direct menu missing command %q: %q", want, body.Stream.Content)
		}
	}
}

func TestWeComMenuCommand_GroupHidesDirectOnly(t *testing.T) {
	t.Parallel()

	messageBus := bus.NewMessageBus()
	ch := newTestWeComChannel(t, messageBus)
	var commands []wecomCommand
	ch.commandSend = func(cmd wecomCommand, _ time.Duration) (wecomEnvelope, error) {
		commands = append(commands, cmd)
		return wecomTestAck(nil), nil
	}

	msg := wecomIncomingMessage{
		MsgID:    "menu-group-1",
		ChatID:   "group-1",
		ChatType: "group",
		MsgType:  "text",
		Text: &struct {
			Content string `json:"content"`
		}{Content: "/menu"},
	}
	msg.From.UserID = "user-1"

	if err := ch.dispatchIncoming("req-menu-group", msg); err != nil {
		t.Fatalf("dispatchIncoming() error = %v", err)
	}
	if _, ok := ch.getTurn("group-1"); ok {
		t.Fatal("group menu command must not create a stream turn")
	}
	if len(commands) != 1 {
		t.Fatalf("commands = %d, want 1", len(commands))
	}
	body, ok := commands[0].Body.(wecomRespondMsgBody)
	if !ok || body.Stream == nil {
		t.Fatalf("body = %#v, want stream response", commands[0].Body)
	}
	if !strings.Contains(body.Stream.Content, "/new") || !strings.Contains(body.Stream.Content, "/menu") {
		t.Fatalf("group menu missing public commands: %q", body.Stream.Content)
	}
	for _, hidden := range []string{"/reload", "/switch", "/use", "/model", "/session"} {
		if strings.Contains(body.Stream.Content, hidden) {
			t.Fatalf("group menu leaked direct-only command %q: %q", hidden, body.Stream.Content)
		}
	}
}

func TestWeComSend_ApprovalBypassesThrottleAndKeepsTurnOpen(t *testing.T) {
	t.Parallel()

	ch := newTestWeComChannel(t, bus.NewMessageBus())
	ch.SetRunning(true)
	ch.queueTurn("chat-1", wecomTurn{
		ReqID:     "req-1",
		ChatID:    "chat-1",
		ChatType:  1,
		StreamID:  "stream-1",
		CreatedAt: time.Now(),
	})

	var commands []wecomCommand
	ch.commandSend = func(cmd wecomCommand, _ time.Duration) (wecomEnvelope, error) {
		commands = append(commands, cmd)
		return wecomTestAck(nil), nil
	}

	// Prime the progress throttle window first.
	if _, err := ch.Send(context.Background(), bus.OutboundMessage{
		Channel: "wecom",
		ChatID:  "chat-1",
		Content: "working...",
		Context: bus.InboundContext{Raw: map[string]string{"message_kind": "tool_feedback"}},
	}); err != nil {
		t.Fatalf("tool feedback Send() error = %v", err)
	}

	for _, text := range []string{"approve step 1?", "approve step 2?"} {
		if _, err := ch.Send(context.Background(), bus.OutboundMessage{
			Channel: "wecom",
			ChatID:  "chat-1",
			Content: text,
			Context: bus.InboundContext{Raw: map[string]string{"message_kind": "approval"}},
		}); err != nil {
			t.Fatalf("approval Send(%q) error = %v", text, err)
		}
	}

	if len(commands) != 3 {
		t.Fatalf("commands = %d, want 1 tool_feedback + 2 unthrottled approvals", len(commands))
	}
	for i := 1; i <= 2; i++ {
		if commands[i].Cmd != wecomCmdRespondMsg {
			t.Fatalf("command[%d].Cmd = %q, want %q", i, commands[i].Cmd, wecomCmdRespondMsg)
		}
		body, ok := commands[i].Body.(wecomRespondMsgBody)
		if !ok || body.Stream == nil {
			t.Fatalf("command[%d].Body = %#v, want stream body", i, commands[i].Body)
		}
		if body.Stream.Finish {
			t.Fatalf("approval command[%d] must not finish stream", i)
		}
		if body.Stream.ID != "stream-1" {
			t.Fatalf("approval command[%d] stream ID = %q, want stream-1", i, body.Stream.ID)
		}
	}
	turn, ok := ch.getTurn("chat-1")
	if !ok || turn.ReqID != "req-1" {
		t.Fatalf("turn must stay open after approvals, got ok=%v turn=%+v", ok, turn)
	}

	// Without an active turn, approval falls back to active push.
	if _, err := ch.Send(context.Background(), bus.OutboundMessage{
		Channel: "wecom",
		ChatID:  "chat-no-turn",
		Content: "approve out-of-band?",
		Context: bus.InboundContext{Raw: map[string]string{"message_kind": "approval"}},
	}); err != nil {
		t.Fatalf("out-of-band approval Send() error = %v", err)
	}
	if len(commands) != 4 || commands[3].Cmd != wecomCmdSendMsg {
		t.Fatalf("last command = %#v, want active push %q", commands[3], wecomCmdSendMsg)
	}
}

func TestWeComMenuAlias(t *testing.T) {
	t.Parallel()

	messageBus := bus.NewMessageBus()
	ch := newTestWeComChannel(t, messageBus)
	var commands []wecomCommand
	ch.commandSend = func(cmd wecomCommand, _ time.Duration) (wecomEnvelope, error) {
		commands = append(commands, cmd)
		return wecomTestAck(nil), nil
	}

	msg := wecomIncomingMessage{
		MsgID:    "menu-2",
		ChatID:   "chat-1",
		ChatType: "direct",
		MsgType:  "text",
		Text: &struct {
			Content string `json:"content"`
		}{Content: "/m"},
	}
	msg.From.UserID = "user-1"

	if err := ch.dispatchIncoming("req-m", msg); err != nil {
		t.Fatalf("dispatchIncoming() error = %v", err)
	}
	if len(commands) != 1 {
		t.Fatalf("commands = %d, want 1", len(commands))
	}
}

func TestWeComStreamRotatesBeforePlatformTimeout(t *testing.T) {
	t.Parallel()

	ch := newTestWeComChannel(t, bus.NewMessageBus())
	ch.config.Streaming.Enabled = true
	ch.SetRunning(true)

	oldStreamID := "stream-old"
	ch.queueTurn("chat-1", wecomTurn{
		ReqID:     "req-1",
		ChatID:    "chat-1",
		ChatType:  1,
		StreamID:  oldStreamID,
		CreatedAt: time.Now().Add(-wecomStreamRotateInterval - time.Minute),
	})

	var commands []wecomCommand
	ch.commandSend = func(cmd wecomCommand, _ time.Duration) (wecomEnvelope, error) {
		commands = append(commands, cmd)
		return wecomTestAck(nil), nil
	}

	streamer, err := ch.BeginStream(context.Background(), "chat-1")
	if err != nil {
		t.Fatalf("BeginStream() error = %v", err)
	}
	if err := streamer.Update(context.Background(), "still working"); err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	if len(commands) != 2 {
		t.Fatalf("commands = %d, want rotate + update", len(commands))
	}
	first := commands[0].Body.(wecomRespondMsgBody)
	if first.Stream == nil || !first.Stream.Finish || first.Stream.ID != oldStreamID {
		t.Fatalf("first command = %#v, want finish of old stream", first)
	}
	second := commands[1].Body.(wecomRespondMsgBody)
	if second.Stream == nil || second.Stream.Finish || second.Stream.ID == oldStreamID {
		t.Fatalf("second command = %#v, want new stream", second)
	}
	if second.Stream.ID == "" || second.Stream.Content != "still working" {
		t.Fatalf("second stream = %#v", second.Stream)
	}

	turn, ok := ch.getTurn("chat-1")
	if !ok || turn.StreamID != second.Stream.ID {
		t.Fatalf("turn = %#v, want rotated stream id %q", turn, second.Stream.ID)
	}
}

func TestWeComReasoningIsThrottledAndDoesNotReplaceAnswer(t *testing.T) {
	t.Parallel()

	ch := newTestWeComChannel(t, bus.NewMessageBus())
	ch.config.Streaming.Enabled = true
	ch.SetRunning(true)
	ch.queueTurn("chat-1", wecomTurn{
		ReqID:     "req-1",
		ChatID:    "chat-1",
		ChatType:  1,
		StreamID:  "stream-1",
		CreatedAt: time.Now(),
	})

	var commands []wecomCommand
	ch.commandSend = func(cmd wecomCommand, _ time.Duration) (wecomEnvelope, error) {
		commands = append(commands, cmd)
		return wecomTestAck(nil), nil
	}

	streamer, err := ch.BeginStream(context.Background(), "chat-1")
	if err != nil {
		t.Fatalf("BeginStream() error = %v", err)
	}
	reasoning, ok := streamer.(bus.ReasoningStreamer)
	if !ok {
		t.Fatal("wecom streamer must implement bus.ReasoningStreamer")
	}
	if err := reasoning.UpdateReasoning(context.Background(), "🔧 `read_file`"); err != nil {
		t.Fatalf("UpdateReasoning() error = %v", err)
	}
	// Second update within the throttle window must be dropped.
	if err := reasoning.UpdateReasoning(context.Background(), "🔧 `write_file`"); err != nil {
		t.Fatalf("UpdateReasoning() error = %v", err)
	}
	if len(commands) != 1 {
		t.Fatalf("commands = %d, want 1 throttled progress frame", len(commands))
	}

	if err := streamer.Update(context.Background(), "final answer"); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if err := reasoning.UpdateReasoning(context.Background(), "latereasoning"); err != nil {
		t.Fatalf("UpdateReasoning() error = %v", err)
	}
	if len(commands) != 2 {
		t.Fatalf("commands = %d, reasoning must not overwrite a started answer", len(commands))
	}
	if err := streamer.Finalize(context.Background(), "final answer"); err != nil {
		t.Fatalf("Finalize() error = %v", err)
	}
}

func TestWeComCapabilities(t *testing.T) {
	t.Parallel()

	ch := newTestWeComChannel(t, bus.NewMessageBus())
	got := channels.DetectCapabilities(ch)
	for _, want := range []channels.Capability{
		channels.CapabilityStreaming,
		channels.CapabilityMedia,
		channels.CapabilityFile,
		channels.CapabilityImage,
		channels.CapabilityVoice,
		channels.CapabilityCommands,
	} {
		if !got[want] {
			t.Fatalf("capability %q missing from %v", want, got)
		}
	}
}
