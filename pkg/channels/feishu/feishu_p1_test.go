//go:build amd64 || arm64 || riscv64 || mips64 || ppc64

package feishu

import (
	"testing"

	"github.com/larksuite/oapi-sdk-go/v3/service/im/v1"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

func strPtr(value string) *string { return &value }

func TestAutoTopicMentionRequiresKnownRoot(t *testing.T) {
	ch := &FeishuChannel{config: &config.FeishuSettings{AutoTopicOnMention: true}}
	message := &larkim.EventMessage{
		ThreadId: strPtr("omt_1"),
		RootId:   strPtr("om_root_1"),
	}

	if ch.autoTopicMention(message) {
		t.Fatal("unknown thread root must not count as a mention")
	}

	ch.autoTopicRoots.Store("om_root_1", struct{}{})
	if !ch.autoTopicMention(message) {
		t.Fatal("recorded thread root should count as a mention")
	}

	if ch.autoTopicMention(&larkim.EventMessage{RootId: strPtr("om_root_1")}) {
		t.Fatal("message outside a thread must not count as a mention")
	}

	ch.config.AutoTopicOnMention = false
	if ch.autoTopicMention(message) {
		t.Fatal("disabled auto_topic_on_mention must not count")
	}
}

func TestOutboundSendOptionsAutoTopic(t *testing.T) {
	ch := &FeishuChannel{config: &config.FeishuSettings{AutoTopicOnMention: true}}
	group := bus.InboundContext{ChatType: "group", MessageID: "om_user_1", Mentioned: true}

	opts := ch.outboundSendOptions(bus.OutboundMessage{Context: group})
	if !opts.replyInThread || opts.replyToMessageID != "om_user_1" || opts.autoTopicRoot != "om_user_1" {
		t.Fatalf("opts = %+v", opts)
	}

	// A later message in the same thread keeps using the original root.
	threadReply := bus.InboundContext{
		ChatType:  "group",
		MessageID: "om_user_2",
		Raw:       map[string]string{"thread_id": "omt_1", "root_id": "om_user_1"},
	}
	opts = ch.outboundSendOptions(bus.OutboundMessage{Context: threadReply})
	if !opts.replyInThread || opts.replyToMessageID != "om_user_2" || opts.autoTopicRoot != "om_user_1" {
		t.Fatalf("thread opts = %+v", opts)
	}

	// A non-mentioned top-level group message is not threaded.
	opts = ch.outboundSendOptions(bus.OutboundMessage{
		Context: bus.InboundContext{ChatType: "group", MessageID: "om_user_3"},
	})
	if opts.replyInThread {
		t.Fatalf("non-mention opts = %+v", opts)
	}

	// Direct chats are never threaded.
	opts = ch.outboundSendOptions(bus.OutboundMessage{
		Context: bus.InboundContext{ChatType: "direct", MessageID: "om_user_4", Mentioned: true},
	})
	if opts.replyInThread {
		t.Fatalf("direct opts = %+v", opts)
	}
}

func TestFeishuMenuPanelCommandWhitelist(t *testing.T) {
	for _, command := range []string{"/status", "/help", "/new", "/model", "/history", "/context", "/menu", "/m"} {
		if !isFeishuMenuPanelCommand(command) {
			t.Fatalf("isFeishuMenuPanelCommand(%q) = false", command)
		}
	}
	for _, command := range []string{"status", "/clear", "/shell rm -rf /", ""} {
		if isFeishuMenuPanelCommand(command) {
			t.Fatalf("isFeishuMenuPanelCommand(%q) = true", command)
		}
	}
}

func TestIsNewSessionCommand(t *testing.T) {
	for _, content := range []string{"/new", "/new chat title", "/reset"} {
		if !isNewSessionCommand(content) {
			t.Fatalf("isNewSessionCommand(%q) = false", content)
		}
	}
	for _, content := range []string{"new", "/news", "/status", ""} {
		if isNewSessionCommand(content) {
			t.Fatalf("isNewSessionCommand(%q) = true", content)
		}
	}
}

func TestOutboundSendOptionsUsesLastInboundFallback(t *testing.T) {
	ch := &FeishuChannel{config: &config.FeishuSettings{AutoTopicOnMention: true}}
	ch.lastInbound.Store("oc_chat", bus.InboundContext{
		Channel:   "feishu",
		ChatID:    "oc_chat",
		ChatType:  "group",
		MessageID: "om_inbound",
		Mentioned: true,
		Raw:       map[string]string{"thread_id": "", "root_id": ""},
	})

	opts := ch.outboundSendOptions(bus.OutboundMessage{
		Context: bus.InboundContext{Channel: "feishu", ChatID: "oc_chat", ChatType: "group"},
	})
	if !opts.replyInThread || opts.replyToMessageID != "om_inbound" || opts.autoTopicRoot != "om_inbound" {
		t.Fatalf("opts = %+v", opts)
	}
}
