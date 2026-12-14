package proactive

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
)

type capturedSend struct {
	mu    sync.Mutex
	msgs  []bus.OutboundMessage
	media []bus.OutboundMediaMessage
	err   error
}

func (c *capturedSend) send(_ context.Context, msg bus.OutboundMessage) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.msgs = append(c.msgs, msg)
	return c.err
}

func (c *capturedSend) sendMedia(_ context.Context, msg bus.OutboundMediaMessage) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.media = append(c.media, msg)
	return c.err
}

func (c *capturedSend) messages() []bus.OutboundMessage {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]bus.OutboundMessage(nil), c.msgs...)
}

func newTestService(t *testing.T) (*Service, *Registry, *capturedSend) {
	t.Helper()
	reg, _ := newTestRegistry(t, 0)
	out := &capturedSend{}
	return NewService(reg, out.send, out.sendMedia), reg, out
}

func TestServiceSendSuccess(t *testing.T) {
	svc, reg, out := newTestService(t)
	target := mustCreate(t, reg, testTarget("bot-a"))

	receipt, err := svc.Send(context.Background(), "bot-a", target.TargetID, "hello", "")
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if receipt.Outcome != OutcomeSent || receipt.BotID != "bot-a" || receipt.TargetID != target.TargetID {
		t.Fatalf("receipt = %+v", receipt)
	}

	msgs := out.messages()
	if len(msgs) != 1 {
		t.Fatalf("sent %d messages, want 1", len(msgs))
	}
	msg := msgs[0]
	if msg.Channel != target.Channel || msg.ChatID != target.ChatID {
		t.Fatalf("routing = %s/%s", msg.Channel, msg.ChatID)
	}
	if msg.Content != "hello" {
		t.Fatalf("content = %q", msg.Content)
	}
	if msg.Context.ChatType != "direct" || msg.Context.TopicID != "thread-1" {
		t.Fatalf("context = %+v", msg.Context)
	}
	if msg.Context.Channel != target.Channel || msg.Context.ChatID != target.ChatID {
		t.Fatalf("context routing = %+v", msg.Context)
	}
}

func TestServiceMarkdownFormat(t *testing.T) {
	svc, reg, out := newTestService(t)
	target := mustCreate(t, reg, Target{BotID: "bot-a", Channel: "telegram_main", ChatID: "c"})
	plainTarget := mustCreate(t, reg, Target{BotID: "bot-b", Channel: "discord_main", ChatID: "c"})

	text := "# Title\n**bold** and [link](https://example.com)"
	if _, err := svc.Send(context.Background(), "bot-a", target.TargetID, text, "markdown"); err != nil {
		t.Fatalf("Send(markdown/telegram) error = %v", err)
	}
	if _, err := svc.Send(context.Background(), "bot-b", plainTarget.TargetID, text, "markdown"); err != nil {
		t.Fatalf("Send(markdown/discord) error = %v", err)
	}

	msgs := out.messages()
	if len(msgs) != 2 {
		t.Fatalf("sent %d messages, want 2", len(msgs))
	}
	if msgs[0].Content != text {
		t.Fatalf("telegram markdown was rewritten: %q", msgs[0].Content)
	}
	want := "Title\nbold and link (https://example.com)"
	if msgs[1].Content != want {
		t.Fatalf("discord content = %q, want %q", msgs[1].Content, want)
	}

	if !SupportsMarkdown("my_telegram") || !SupportsMarkdown("lark") || SupportsMarkdown("discord") {
		t.Fatal("SupportsMarkdown map mismatch")
	}
}

func TestServiceSendErrors(t *testing.T) {
	svc, reg, out := newTestService(t)
	target := mustCreate(t, reg, testTarget("bot-a"))

	_, err := svc.Send(context.Background(), "bot-missing", target.TargetID, "hi", "")
	if !IsCode(err, CodeUnknownBot) {
		t.Fatalf("unknown bot error = %v", err)
	}

	_, err = svc.Send(context.Background(), "bot-a", "tgt_0000000000000000", "hi", "")
	if !IsCode(err, CodeUnknownTarget) {
		t.Fatalf("unknown target error = %v", err)
	}

	_, err = svc.Send(context.Background(), "bot-a", target.TargetID, "  ", "")
	if !IsCode(err, CodeInvalidRequest) {
		t.Fatalf("empty text error = %v", err)
	}

	_, err = svc.Send(context.Background(), "bot-a", target.TargetID, "hi", "html")
	if !IsCode(err, CodeInvalidRequest) {
		t.Fatalf("bad format error = %v", err)
	}

	out.err = ErrTargetNotConnected
	_, err = svc.Send(context.Background(), "bot-a", target.TargetID, "hi", "")
	if !IsCode(err, CodeTargetNotConnected) {
		t.Fatalf("not connected error = %v", err)
	}

	out.err = errors.New("channel slack not found")
	_, err = svc.Send(context.Background(), "bot-a", target.TargetID, "hi", "")
	if !IsCode(err, CodeTargetNotConnected) {
		t.Fatalf("manager not-found error = %v", err)
	}

	out.err = errors.New("boom")
	_, err = svc.Send(context.Background(), "bot-a", target.TargetID, "hi", "")
	if !IsCode(err, CodeDeliveryFailed) {
		t.Fatalf("delivery failed error = %v", err)
	}

	out.err = ErrOutcomeUnknown
	receipt, err := svc.Send(context.Background(), "bot-a", target.TargetID, "hi", "")
	if err != nil || receipt.Outcome != OutcomeUnknown {
		t.Fatalf("unknown outcome = %+v, %v", receipt, err)
	}
}

func TestServiceNilAdapter(t *testing.T) {
	reg, _ := newTestRegistry(t, 0)
	target := mustCreate(t, reg, testTarget("bot-a"))

	svc := NewService(reg, nil, nil)
	_, err := svc.Send(context.Background(), "bot-a", target.TargetID, "hi", "")
	if !IsCode(err, CodeTargetNotConnected) {
		t.Fatalf("nil adapter error = %v", err)
	}
	_, err = svc.SendMedia(context.Background(), "bot-a", target.TargetID, []bus.MediaPart{{Type: "image"}})
	if !IsCode(err, CodeTargetNotConnected) {
		t.Fatalf("nil media adapter error = %v", err)
	}
}

func TestServiceExplicitBots(t *testing.T) {
	svc, reg, out := newTestService(t)
	target := mustCreate(t, reg, testTarget("bot-a"))

	svc.RegisterBot("bot-a", out.send, out.sendMedia)
	if _, err := svc.Send(context.Background(), "bot-a", target.TargetID, "hi", ""); err != nil {
		t.Fatalf("registered bot send error = %v", err)
	}
	if _, err := svc.Send(context.Background(), "bot-b", target.TargetID, "hi", ""); !IsCode(err, CodeUnknownBot) {
		t.Fatalf("unregistered bot error = %v", err)
	}

	other, _ := newTestRegistry(t, 0)
	otherTarget := mustCreate(t, other, testTarget("bot-c"))
	svc2 := NewService(other, nil, nil)
	svc2.RegisterBot("bot-c", nil, nil)
	_, err := svc2.Send(context.Background(), "bot-c", otherTarget.TargetID, "hi", "")
	if !IsCode(err, CodeTargetNotConnected) {
		t.Fatalf("explicit nil adapter error = %v", err)
	}
}

func TestServiceReceiptFunc(t *testing.T) {
	reg, _ := newTestRegistry(t, 0)
	target := mustCreate(t, reg, testTarget("bot-a"))

	called := 0
	svc := NewService(reg, nil, nil)
	svc.SetSendReceiptFunc(func(_ context.Context, msg bus.OutboundMessage) (DeliveryReceipt, error) {
		called++
		if msg.Content != "hi" {
			t.Fatalf("content = %q", msg.Content)
		}
		return DeliveryReceipt{MessageID: "platform-1"}, nil
	})

	receipt, err := svc.Send(context.Background(), "bot-a", target.TargetID, "hi", "")
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if receipt.MessageID != "platform-1" || receipt.Outcome != OutcomeSent {
		t.Fatalf("receipt = %+v", receipt)
	}
	if called != 1 {
		t.Fatalf("receipt func called %d times", called)
	}

	svc.SetSendReceiptFunc(func(context.Context, bus.OutboundMessage) (DeliveryReceipt, error) {
		return DeliveryReceipt{}, ErrOutcomeUnknown
	})
	receipt, err = svc.Send(context.Background(), "bot-a", target.TargetID, "hi", "")
	if err != nil || receipt.Outcome != OutcomeUnknown {
		t.Fatalf("unknown receipt = %+v, %v", receipt, err)
	}
}

func TestServiceSendMedia(t *testing.T) {
	svc, reg, out := newTestService(t)
	target := mustCreate(t, reg, testTarget("bot-a"))

	parts := []bus.MediaPart{{Type: "image", Ref: "media://x"}}
	receipt, err := svc.SendMedia(context.Background(), "bot-a", target.TargetID, parts)
	if err != nil {
		t.Fatalf("SendMedia() error = %v", err)
	}
	if receipt.Outcome != OutcomeSent {
		t.Fatalf("receipt = %+v", receipt)
	}
	out.mu.Lock()
	defer out.mu.Unlock()
	if len(out.media) != 1 || out.media[0].Context.TopicID != "thread-1" || len(out.media[0].Parts) != 1 {
		t.Fatalf("media = %+v", out.media)
	}
}

func TestMarkdownToPlain(t *testing.T) {
	input := "# Title\n\n> quote\n\n**bold** *italic* `code`\n\n" +
		"```go\nfmt.Println()\n```\n\n---\n\n[link](https://example.com)"
	got := markdownToPlain(input)
	for _, unwanted := range []string{"# Title", "> quote", "**", "```", "---"} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("markdownToPlain() still contains %q: %q", unwanted, got)
		}
	}
	wanted := []string{
		"Title", "quote", "bold", "italic", "code", "fmt.Println()", "link", "https://example.com",
	}
	for _, want := range wanted {
		if !strings.Contains(got, want) {
			t.Fatalf("markdownToPlain() lost %q: %q", want, got)
		}
	}
}

func TestServiceReceiptNonConfirmedOutcomesNotReportedSent(t *testing.T) {
	reg, _ := newTestRegistry(t, 0)
	target := mustCreate(t, reg, testTarget("bot-a"))
	svc := NewService(reg, nil, nil)
	for _, outcome := range []string{OutcomePartial, OutcomeUnknown} {
		svc.SetSendReceiptFunc(func(context.Context, bus.OutboundMessage) (DeliveryReceipt, error) {
			return DeliveryReceipt{Outcome: outcome, MessageID: "m-1"}, nil
		})
		receipt, err := svc.Send(context.Background(), "bot-a", target.TargetID, "hi", "")
		if err != nil || receipt.Outcome != outcome {
			t.Fatalf("outcome %q => %+v err=%v", outcome, receipt, err)
		}
	}
	svc.SetSendReceiptFunc(func(context.Context, bus.OutboundMessage) (DeliveryReceipt, error) {
		return DeliveryReceipt{Outcome: OutcomeFailed}, nil
	})
	if receipt, err := svc.Send(context.Background(), "bot-a", target.TargetID, "hi", ""); err == nil || receipt.Outcome != OutcomeFailed {
		t.Fatalf("failed outcome = %+v err=%v", receipt, err)
	}
}

func TestServiceSeesExternalTargetRevocationAndCreation(t *testing.T) {
	reg, path := newTestRegistry(t, 0)
	out := &capturedSend{}
	svc := NewService(reg, out.send, out.sendMedia)
	target := mustCreate(t, reg, testTarget("bot-a"))
	if receipt, err := svc.Send(context.Background(), "bot-a", target.TargetID, "hi", ""); err != nil || receipt.Outcome != OutcomeSent {
		t.Fatalf("initial send = %+v err=%v", receipt, err)
	}
	editor, err := NewRegistry(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := editor.Delete("bot-a", target.TargetID); err != nil {
		t.Fatal(err)
	}
	before := len(out.messages())
	_, err = svc.Send(context.Background(), "bot-a", target.TargetID, "revoked", "")
	if err == nil || !IsCode(err, CodeUnknownTarget) && !IsCode(err, CodeUnknownBot) {
		t.Fatalf("send to revoked target error = %v", err)
	}
	if len(out.messages()) != before {
		t.Fatal("revoked target received a message")
	}
	newTarget := mustCreate(t, editor, testTarget("bot-a"))
	if receipt, err := svc.Send(context.Background(), "bot-a", newTarget.TargetID, "fresh", ""); err != nil || receipt.Outcome != OutcomeSent {
		t.Fatalf("send to newly created target = %+v err=%v", receipt, err)
	}
}

func TestServiceDisabledRejectsDelivery(t *testing.T) {
	svc, reg, out := newTestService(t)
	target := mustCreate(t, reg, testTarget("bot-a"))
	svc.SetEnabled(false)
	if _, err := svc.Send(context.Background(), "bot-a", target.TargetID, "hi", ""); !IsCode(err, CodeNotEnabled) {
		t.Fatalf("disabled Send error = %v, want not-enabled", err)
	}
	if _, err := svc.SendMedia(context.Background(), "bot-a", target.TargetID, []bus.MediaPart{{Type: "image"}}); !IsCode(err, CodeNotEnabled) {
		t.Fatalf("disabled SendMedia error = %v, want not-enabled", err)
	}
	if len(out.messages()) != 0 {
		t.Fatalf("disabled service delivered %d messages", len(out.messages()))
	}
	svc.SetEnabled(true)
	if receipt, err := svc.Send(context.Background(), "bot-a", target.TargetID, "hi", ""); err != nil || receipt.Outcome != OutcomeSent {
		t.Fatalf("re-enabled send = %+v err=%v", receipt, err)
	}
}
