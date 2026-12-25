package dingtalk

import (
	"context"
	"testing"
	"time"

	"github.com/open-dingtalk/dingtalk-stream-sdk-go/chatbot"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/grouphistory"
)

func newTestDingTalkChannel(
	t *testing.T,
	cfg config.DingTalkSettings,
	bc *config.Channel,
) (*DingTalkChannel, *bus.MessageBus) {
	t.Helper()

	if cfg.ClientID == "" {
		cfg.ClientID = "test-client-id"
	}
	if cfg.ClientSecret.String() == "" {
		cfg.ClientSecret.Set("test-client-secret")
	}

	msgBus := bus.NewMessageBus()
	if bc == nil {
		bc = &config.Channel{Type: config.ChannelDingTalk, Enabled: true}
	}
	ch, err := NewDingTalkChannel(bc, &cfg, msgBus)
	if err != nil {
		t.Fatalf("new channel: %v", err)
	}
	return ch, msgBus
}

func mustReceiveInbound(t *testing.T, msgBus *bus.MessageBus) bus.InboundMessage {
	t.Helper()
	select {
	case msg := <-msgBus.InboundChan():
		return msg
	case <-time.After(time.Second):
		t.Fatal("expected inbound message")
		return bus.InboundMessage{}
	}
}

func TestOnChatBotMessageReceived_GroupMentionOnlyUsesIsInAtListAndStripsMention(t *testing.T) {
	bc := &config.Channel{
		Type:         config.ChannelDingTalk,
		Enabled:      true,
		GroupTrigger: config.GroupTriggerConfig{MentionOnly: true},
	}
	ch, msgBus := newTestDingTalkChannel(t, config.DingTalkSettings{}, bc)

	_, err := ch.onChatBotMessageReceived(context.Background(), &chatbot.BotCallbackDataModel{
		Text:             chatbot.BotCallbackDataTextModel{Content: "  @bot /help  "},
		SenderStaffId:    "staff-123",
		SenderNick:       "Alice",
		ConversationType: "2",
		ConversationId:   "group-abc",
		SessionWebhook:   "https://example.com/webhook",
		IsInAtList:       true,
	})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}

	inbound := mustReceiveInbound(t, msgBus)
	if inbound.Channel != "dingtalk" {
		t.Fatalf("channel=%q", inbound.Channel)
	}
	if inbound.ChatID != "group-abc" {
		t.Fatalf("chat_id=%q", inbound.ChatID)
	}
	if inbound.Context.ChatType != "group" {
		t.Fatalf("chat_type=%q", inbound.Context.ChatType)
	}
	if inbound.Content != "/help" {
		t.Fatalf("content=%q", inbound.Content)
	}
}

func TestOnChatBotMessageReceived_DirectFallbackSenderIDUsesConversationID(t *testing.T) {
	ch, msgBus := newTestDingTalkChannel(t, config.DingTalkSettings{}, nil)

	_, err := ch.onChatBotMessageReceived(context.Background(), &chatbot.BotCallbackDataModel{
		Text:             chatbot.BotCallbackDataTextModel{Content: "ping"},
		SenderStaffId:    "",
		SenderId:         "openid-user-42",
		SenderNick:       "Bob",
		ConversationType: "1",
		ConversationId:   "conv-direct-42",
		SessionWebhook:   "https://example.com/webhook-direct",
	})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}

	inbound := mustReceiveInbound(t, msgBus)
	if inbound.ChatID != "conv-direct-42" {
		t.Fatalf("chat_id=%q", inbound.ChatID)
	}
	if inbound.Context.ChatType != "direct" {
		t.Fatalf("chat_type=%q", inbound.Context.ChatType)
	}
	if inbound.SenderID != "openid-user-42" {
		t.Fatalf("sender_id=%q", inbound.SenderID)
	}
	if inbound.Sender.CanonicalID != "dingtalk:openid-user-42" {
		t.Fatalf("sender canonical_id=%q", inbound.Sender.CanonicalID)
	}

	if _, ok := ch.sessionWebhooks.Load("conv-direct-42"); !ok {
		t.Fatal("expected session webhook keyed by conversation_id")
	}
	if _, ok := ch.sessionWebhooks.Load(""); ok {
		t.Fatal("unexpected empty chat_id webhook key")
	}
}

func TestStripLeadingAtMentions(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantOut string
	}{
		{name: "single mention and command", input: "@bot /help", wantOut: "/help"},
		{name: "multiple mentions", input: "@bot @alice /new", wantOut: "/new"},
		{name: "no mention", input: "/help", wantOut: "/help"},
		{name: "mention only", input: "@bot", wantOut: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripLeadingAtMentions(tt.input)
			if got != tt.wantOut {
				t.Fatalf("stripLeadingAtMentions(%q)=%q want=%q", tt.input, got, tt.wantOut)
			}
		})
	}
}

func TestOnChatBotMessageReceived_GroupHistoryCapturedAndDisallowedSkipped(t *testing.T) {
	store, err := grouphistory.Open(grouphistory.Options{Root: t.TempDir()})
	if err != nil {
		t.Fatalf("open grouphistory: %v", err)
	}
	defer func() { _ = store.Close() }()
	grouphistory.SetDefault(store)
	t.Cleanup(func() { grouphistory.SetDefault(nil) })

	bc := &config.Channel{
		Type:         config.ChannelDingTalk,
		Enabled:      true,
		AllowFrom:    config.FlexibleStringSlice{"staff-allowed"},
		GroupTrigger: config.GroupTriggerConfig{MentionOnly: true},
	}
	ch, msgBus := newTestDingTalkChannel(t, config.DingTalkSettings{}, bc)

	// Disallowed sender must be ignored before group trigger or history capture.
	if _, err := ch.onChatBotMessageReceived(context.Background(), &chatbot.BotCallbackDataModel{
		MsgId:            "msg-stranger",
		Text:             chatbot.BotCallbackDataTextModel{Content: "unauthorized note"},
		SenderStaffId:    "staff-stranger",
		SenderNick:       "Stranger",
		ConversationType: "2",
		ConversationId:   "group-hist",
		SessionWebhook:   "https://example.com/webhook-stranger",
	}); err != nil {
		t.Fatalf("stranger handler error: %v", err)
	}

	// Allowed sender without mention returns early but records group history.
	if _, err := ch.onChatBotMessageReceived(context.Background(), &chatbot.BotCallbackDataModel{
		MsgId:            "msg-passive",
		Text:             chatbot.BotCallbackDataTextModel{Content: "passive chat"},
		SenderStaffId:    "staff-allowed",
		SenderNick:       "Alice",
		ConversationType: "2",
		ConversationId:   "group-hist",
		SessionWebhook:   "https://example.com/webhook-passive",
	}); err != nil {
		t.Fatalf("passive handler error: %v", err)
	}

	select {
	case msg := <-msgBus.InboundChan():
		t.Fatalf("unexpected inbound message before mention: %+v", msg)
	default:
	}
	if _, ok := ch.sessionWebhooks.Load("group-hist"); ok {
		t.Fatal("webhook must not be cached for filtered or unauthorized group messages")
	}

	res, err := store.Query("dingtalk", "", "group-hist", grouphistory.Query{Kind: "messages", Limit: 10})
	if err != nil {
		t.Fatalf("query grouphistory: %v", err)
	}
	if len(res.Messages) != 1 || res.Messages[0].Text != "passive chat" {
		t.Fatalf("group history messages = %+v, want only passive chat", res.Messages)
	}

	// Mentioned allowed sender propagates MessageID and Channel.
	if _, err := ch.onChatBotMessageReceived(context.Background(), &chatbot.BotCallbackDataModel{
		MsgId:            "msg-active",
		Text:             chatbot.BotCallbackDataTextModel{Content: "@bot ping"},
		SenderStaffId:    "staff-allowed",
		SenderNick:       "Alice",
		ConversationType: "2",
		ConversationId:   "group-hist",
		SessionWebhook:   "https://example.com/webhook-active",
		IsInAtList:       true,
	}); err != nil {
		t.Fatalf("active handler error: %v", err)
	}

	inbound := mustReceiveInbound(t, msgBus)
	if inbound.Channel != ch.Name() {
		t.Fatalf("inbound.Channel = %q, want %q", inbound.Channel, ch.Name())
	}
	if inbound.MessageID != "msg-active" {
		t.Fatalf("inbound.MessageID = %q, want msg-active", inbound.MessageID)
	}
	if inbound.Content != "ping" {
		t.Fatalf("inbound.Content = %q, want ping", inbound.Content)
	}
}
