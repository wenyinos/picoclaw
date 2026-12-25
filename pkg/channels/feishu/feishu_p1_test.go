//go:build amd64 || arm64 || riscv64 || mips64 || ppc64

package feishu

import (
	"context"
	"testing"

	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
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
		if !isFeishuMenuPanelCommandForChatType(command, "direct") {
			t.Fatalf("isFeishuMenuPanelCommandForChatType(%q, direct) = false", command)
		}
	}
	for _, command := range []string{"status", "/clear", "/shell rm -rf /", ""} {
		if isFeishuMenuPanelCommand(command) {
			t.Fatalf("isFeishuMenuPanelCommand(%q) = true", command)
		}
	}
	for _, chatType := range []string{"group", ""} {
		for _, command := range []string{"/session", "/workspace", "/model"} {
			if isFeishuMenuPanelCommandForChatType(command, chatType) {
				t.Fatalf("isFeishuMenuPanelCommandForChatType(%q, %q) = true", command, chatType)
			}
		}
		for _, command := range []string{"/status", "/help", "/menu", "/m"} {
			if !isFeishuMenuPanelCommandForChatType(command, chatType) {
				t.Fatalf("isFeishuMenuPanelCommandForChatType(%q, %q) = false", command, chatType)
			}
		}
	}
}

func TestHandleCardActionTriggerInheritsChatTypeAndChannelName(t *testing.T) {
	msgBus := bus.NewMessageBus()
	defer msgBus.Close()

	cfg := &config.FeishuSettings{NativeCommandPanel: true}
	ch := &FeishuChannel{
		BaseChannel: channels.NewBaseChannel("feishu", cfg, msgBus, []string{"feishu_alt:u_1"}),
		config:      cfg,
	}
	ch.SetName("feishu_alt")
	ch.lastInbound.Store("oc_group", bus.InboundContext{ChatType: "group"})

	makeMenuEvent := func(chatID, command string) *callback.CardActionTriggerEvent {
		return &callback.CardActionTriggerEvent{
			Event: &callback.CardActionTriggerRequest{
				Operator: &callback.Operator{
					UserID: strPtr("u_1"),
					OpenID: "ou_1",
				},
				Action: &callback.CallBackAction{
					Value: map[string]any{"command": command},
				},
				Context: &callback.Context{
					OpenChatID:    chatID,
					OpenMessageID: "om_menu_1",
				},
			},
		}
	}

	// Group chat filters DirectOnly commands on click.
	if _, err := ch.handleCardActionTrigger(context.Background(), makeMenuEvent("oc_group", "/model")); err != nil {
		t.Fatalf("handleCardActionTrigger(/model, group) error = %v", err)
	}
	// Unknown chat (missing lastInbound) fails closed for DirectOnly commands.
	if _, err := ch.handleCardActionTrigger(context.Background(), makeMenuEvent("oc_unknown", "/model")); err != nil {
		t.Fatalf("handleCardActionTrigger(/model, unknown) error = %v", err)
	}
	// Allowed command in group inherits ChatType and uses c.Name().
	if _, err := ch.handleCardActionTrigger(context.Background(), makeMenuEvent("oc_group", "/status")); err != nil {
		t.Fatalf("handleCardActionTrigger(/status, group) error = %v", err)
	}

	select {
	case msg := <-msgBus.InboundChan():
		if msg.Channel != "feishu_alt" {
			t.Fatalf("Channel = %q, want feishu_alt", msg.Channel)
		}
		if msg.Context.ChatType != "group" {
			t.Fatalf("ChatType = %q, want group", msg.Context.ChatType)
		}
		if msg.Sender.Platform != "feishu_alt" || msg.Sender.CanonicalID != "feishu_alt:u_1" {
			t.Fatalf("unexpected sender: %+v", msg.Sender)
		}
		if msg.Content != "/status" {
			t.Fatalf("Content = %q, want /status", msg.Content)
		}
	default:
		t.Fatal("expected /status menu action to be published")
	}

	// NativeCommandPanel disabled ignores menu callbacks.
	ch.config.NativeCommandPanel = false
	if _, err := ch.handleCardActionTrigger(context.Background(), makeMenuEvent("oc_group", "/status")); err != nil {
		t.Fatalf("handleCardActionTrigger(disabled) error = %v", err)
	}
	select {
	case msg := <-msgBus.InboundChan():
		t.Fatalf("unexpected message when native_command_panel is disabled: %+v", msg)
	default:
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
