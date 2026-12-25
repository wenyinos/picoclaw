package dingtalk

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func TestSend_MarkdownFallsBackToText(t *testing.T) {
	fake := &fakeDingTalkServer{webhookMarkdownFail: true}
	ch, srv := fake.newChannel(t, config.DingTalkSettings{})
	ch.sessionWebhooks.Store("chat-1", srv.URL+"/webhook")

	if _, err := ch.Send(context.Background(), bus.OutboundMessage{
		Channel: "dingtalk",
		ChatID:  "chat-1",
		Content: "**hello**",
	}); err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	_, _, _, _, webhooks, _ := fake.snapshot()
	if len(webhooks) != 2 {
		t.Fatalf("webhook calls = %d, want markdown then text", len(webhooks))
	}
	if msgType := stringValue(webhooks[0]["msgtype"]); msgType != "markdown" {
		t.Fatalf("first msgtype = %q, want markdown", msgType)
	}
	if msgType := stringValue(webhooks[1]["msgtype"]); msgType != "text" {
		t.Fatalf("second msgtype = %q, want text", msgType)
	}
	textBody, ok := webhooks[1]["text"].(map[string]any)
	if !ok {
		t.Fatalf("text body missing: %+v", webhooks[1])
	}
	if got := stringValue(textBody["content"]); got != "**hello**" {
		t.Fatalf("fallback content = %q, want **hello**", got)
	}
}

func TestSend_MarkdownErrCodeFallsBackToText(t *testing.T) {
	fake := &fakeDingTalkServer{webhookMarkdownErrcode: true}
	ch, srv := fake.newChannel(t, config.DingTalkSettings{})
	ch.sessionWebhooks.Store("chat-1", srv.URL+"/webhook")

	if _, err := ch.Send(context.Background(), bus.OutboundMessage{
		Channel: "dingtalk",
		ChatID:  "chat-1",
		Content: "hello",
	}); err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	_, _, _, _, webhooks, _ := fake.snapshot()
	if len(webhooks) != 2 {
		t.Fatalf("webhook calls = %d, want markdown + text", len(webhooks))
	}
	if msgType := stringValue(webhooks[1]["msgtype"]); msgType != "text" {
		t.Fatalf("fallback msgtype = %q, want text", msgType)
	}
}

func TestSend_SplitsLongContent(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, srv := fake.newChannel(t, config.DingTalkSettings{})
	ch.sessionWebhooks.Store("chat-1", srv.URL+"/webhook")

	content := strings.Repeat("a", 25_000)
	if _, err := ch.Send(context.Background(), bus.OutboundMessage{
		Channel: "dingtalk",
		ChatID:  "chat-1",
		Content: content,
	}); err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	wantChunks := channels.SplitMessage(content, ch.MaxMessageLength())
	if len(wantChunks) < 2 {
		t.Fatalf("test content should split into at least 2 chunks, got %d", len(wantChunks))
	}

	_, _, _, _, webhooks, _ := fake.snapshot()
	if len(webhooks) != len(wantChunks) {
		t.Fatalf("webhook calls = %d, want %d", len(webhooks), len(wantChunks))
	}

	var combined strings.Builder
	for i, body := range webhooks {
		if msgType := stringValue(body["msgtype"]); msgType != "markdown" {
			t.Fatalf("chunk %d msgtype = %q, want markdown", i, msgType)
		}
		combined.WriteString(webhookMarkdownText(t, body))
	}
	if combined.String() != content {
		t.Fatalf("combined chunks length = %d, want %d", combined.Len(), len(content))
	}
}

func TestSend_RobotMarkdownFallbackWithoutWebhook(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{RobotCode: "robot-1"})

	if _, err := ch.Send(context.Background(), bus.OutboundMessage{
		Channel: "dingtalk",
		ChatID:  "cid-group",
		Context: bus.InboundContext{ChatType: "group"},
		Content: "hello from robot",
	}); err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	_, _, _, calls, _, _ := fake.snapshot()
	if len(calls) != 1 {
		t.Fatalf("robot calls = %d, want 1", len(calls))
	}
	if calls[0].Path != "/v1.0/robot/groupMessages/send" {
		t.Fatalf("robot path = %q", calls[0].Path)
	}
	if calls[0].MsgKey != "sampleMarkdown" {
		t.Fatalf("msgKey = %q, want sampleMarkdown", calls[0].MsgKey)
	}
	if !strings.Contains(calls[0].MsgParam, "hello from robot") {
		t.Fatalf("msgParam = %q, want content", calls[0].MsgParam)
	}
}

func TestSend_RobotFallsBackToTextWhenMarkdownRejected(t *testing.T) {
	fake := &fakeDingTalkServer{robotFail: true}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{RobotCode: "robot-1"})

	// robotFail rejects every robot call, so markdown and text both fail and
	// Send must surface a clear permanent-ish error.
	_, err := ch.Send(context.Background(), bus.OutboundMessage{
		Channel: "dingtalk",
		ChatID:  "cid-group",
		Context: bus.InboundContext{ChatType: "group"},
		Content: "hello",
	})
	if err == nil {
		t.Fatal("Send() error = nil, want robot failure")
	}

	_, _, _, calls, _, _ := fake.snapshot()
	if len(calls) != 2 {
		t.Fatalf("robot calls = %d, want markdown + text attempts", len(calls))
	}
	if calls[0].MsgKey != "sampleMarkdown" || calls[1].MsgKey != "sampleText" {
		t.Fatalf("msgKeys = %q, %q", calls[0].MsgKey, calls[1].MsgKey)
	}
}

func TestSend_WithoutWebhookOrRobotFails(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{})

	if _, err := ch.Send(context.Background(), bus.OutboundMessage{
		Channel: "dingtalk",
		ChatID:  "chat-1",
		Content: "hello",
	}); err == nil {
		t.Fatal("Send() error = nil, want missing target error")
	}
}

func TestSend_EmptyContentIsNoop(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, srv := fake.newChannel(t, config.DingTalkSettings{})
	ch.sessionWebhooks.Store("chat-1", srv.URL+"/webhook")

	if _, err := ch.Send(context.Background(), bus.OutboundMessage{
		Channel: "dingtalk",
		ChatID:  "chat-1",
		Content: "   ",
	}); err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	_, _, _, _, webhooks, _ := fake.snapshot()
	if len(webhooks) != 0 {
		t.Fatalf("webhook calls = %d, want 0", len(webhooks))
	}
}

func TestSend_RequiresRunningChannel(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{})
	ch.SetRunning(false)

	_, err := ch.Send(context.Background(), bus.OutboundMessage{ChatID: "chat-1", Content: "hi"})
	if !errors.Is(err, channels.ErrNotRunning) {
		t.Fatalf("Send() error = %v, want ErrNotRunning", err)
	}
}

func TestSend_TextReplyFormatUsesTextOnly(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, srv := fake.newChannel(t, config.DingTalkSettings{ReplyFormat: "text"})
	ch.sessionWebhooks.Store("chat-1", srv.URL+"/webhook")

	if _, err := ch.Send(context.Background(), bus.OutboundMessage{
		Channel: "dingtalk",
		ChatID:  "chat-1",
		Content: "**hello**",
	}); err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	_, _, _, _, webhooks, _ := fake.snapshot()
	if len(webhooks) != 1 {
		t.Fatalf("webhook calls = %d, want 1", len(webhooks))
	}
	if msgType := stringValue(webhooks[0]["msgtype"]); msgType != "text" {
		t.Fatalf("msgtype = %q, want text", msgType)
	}
}

func TestSend_RobotTextReplyFormatSkipsMarkdown(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{RobotCode: "robot-1", ReplyFormat: "text"})

	if _, err := ch.Send(context.Background(), bus.OutboundMessage{
		Channel: "dingtalk",
		ChatID:  "cid-group",
		Context: bus.InboundContext{ChatType: "group"},
		Content: "**hello**",
	}); err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	_, _, _, calls, _, _ := fake.snapshot()
	if len(calls) != 1 || calls[0].MsgKey != "sampleText" {
		t.Fatalf("robot calls = %+v, want one sampleText call", calls)
	}
}

func TestDingTalkMenuCommandDetection(t *testing.T) {
	for _, text := range []string{"/menu", "/m", " /menu ", "/menu@bot"} {
		if !isDingTalkMenuCommand(text) {
			t.Fatalf("isDingTalkMenuCommand(%q) = false, want true", text)
		}
	}
	for _, text := range []string{"menu", "/menu extra", "/status", ""} {
		if isDingTalkMenuCommand(text) {
			t.Fatalf("isDingTalkMenuCommand(%q) = true, want false", text)
		}
	}
}

func TestSendMenuCard(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{
		RobotCode:      "robot-1",
		CardTemplateID: "card-template-1",
		CardMenu:       true,
	})

	if !ch.sendMenuCard(context.Background(), "cid-group", "group") {
		t.Fatal("sendMenuCard() = false, want true")
	}

	_, creates, _, _, _, _ := fake.snapshot()
	if len(creates) != 1 {
		t.Fatalf("card creates = %d, want 1", len(creates))
	}
	data, ok := creates[0]["cardData"].(map[string]any)
	if !ok {
		t.Fatalf("cardData missing: %+v", creates[0])
	}
	params, ok := data["cardParamMap"].(map[string]any)
	if !ok {
		t.Fatalf("cardParamMap missing: %+v", data)
	}
	content := stringValue(params["content"])
	if !strings.Contains(content, "/menu") || !strings.Contains(content, "/compact") {
		t.Fatalf("menu content = %q", content)
	}
	for _, hidden := range []string{"/reload", "/switch", "/use", "/model", "/session"} {
		if strings.Contains(content, hidden) {
			t.Fatalf("group menu leaked direct-only command %q: %q", hidden, content)
		}
	}
}

func TestSendMenuCard_DirectIncludesDirectOnly(t *testing.T) {
	fake := &fakeDingTalkServer{}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{
		RobotCode:      "robot-1",
		CardTemplateID: "card-template-1",
		CardMenu:       true,
	})

	if !ch.sendMenuCard(context.Background(), "user-1", "direct") {
		t.Fatal("sendMenuCard() = false, want true")
	}

	_, creates, _, _, _, _ := fake.snapshot()
	if len(creates) != 1 {
		t.Fatalf("card creates = %d, want 1", len(creates))
	}
	data, ok := creates[0]["cardData"].(map[string]any)
	if !ok {
		t.Fatalf("cardData missing: %+v", creates[0])
	}
	params, ok := data["cardParamMap"].(map[string]any)
	if !ok {
		t.Fatalf("cardParamMap missing: %+v", data)
	}
	content := stringValue(params["content"])
	for _, want := range []string{"/menu", "/reload", "/model", "/session"} {
		if !strings.Contains(content, want) {
			t.Fatalf("direct menu missing command %q: %q", want, content)
		}
	}
}

func TestSendMenuCardFailureFallsBack(t *testing.T) {
	fake := &fakeDingTalkServer{createFail: true}
	ch, _ := fake.newChannel(t, config.DingTalkSettings{
		RobotCode:      "robot-1",
		CardTemplateID: "card-template-1",
		CardMenu:       true,
	})

	if ch.sendMenuCard(context.Background(), "cid-group", "group") {
		t.Fatal("sendMenuCard() = true, want fallback on create failure")
	}
	if ch.cardMenuEnabled() != true {
		t.Fatal("cardMenuEnabled() should stay true when configured")
	}
}
