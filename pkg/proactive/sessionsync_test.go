package proactive

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

func newTestSessionSync(t *testing.T, mirror, answers bool) (*SessionSync, *Registry, *capturedSend) {
	t.Helper()
	reg, _ := newTestRegistry(t, 0)
	out := &capturedSend{}
	svc := NewService(reg, out.send, out.sendMedia)
	svc.SetSendReceiptFunc(func(_ context.Context, msg bus.OutboundMessage) (DeliveryReceipt, error) {
		out.mu.Lock()
		defer out.mu.Unlock()
		out.msgs = append(out.msgs, msg)
		if out.err != nil {
			return DeliveryReceipt{}, out.err
		}
		return DeliveryReceipt{MessageID: fmt.Sprintf("m-%d", len(out.msgs))}, nil
	})
	return NewSessionSync(svc, mirror, answers), reg, out
}

func TestSessionSyncMirrorAndDedup(t *testing.T) {
	sync, reg, out := newTestSessionSync(t, true, true)
	target := mustCreate(t, reg, testTarget("bot-a"))
	if err := sync.BindSession("bot-a", target.TargetID, "s1"); err != nil {
		t.Fatalf("BindSession() error = %v", err)
	}

	if err := sync.OnUserMessage("s1", "web", "web-chat", "hello"); err != nil {
		t.Fatalf("OnUserMessage() error = %v", err)
	}
	if err := sync.OnUserMessage("s1", "web", "web-chat", "hello"); err != nil {
		t.Fatalf("duplicate OnUserMessage() error = %v", err)
	}
	if got := len(out.messages()); got != 1 {
		t.Fatalf("user mirror messages = %d, want 1", got)
	}
	if got := sync.LastMirroredMessageID("s1"); got != "m-1" {
		t.Fatalf("LastMirroredMessageID = %q", got)
	}

	if err := sync.OnTurnEnd("s1", "answer", true); err != nil {
		t.Fatalf("OnTurnEnd() error = %v", err)
	}
	if err := sync.OnTurnEnd("s1", "answer", true); err != nil {
		t.Fatalf("duplicate OnTurnEnd() error = %v", err)
	}
	if got := len(out.messages()); got != 2 {
		t.Fatalf("messages after answer = %d, want 2", got)
	}
	if got := sync.LastMirroredMessageID("s1"); got != "m-2" {
		t.Fatalf("LastMirroredMessageID = %q", got)
	}

	// A new turn with the same user text is delivered again.
	if err := sync.OnUserMessage("s1", "web", "web-chat", "hello"); err != nil {
		t.Fatalf("second turn OnUserMessage() error = %v", err)
	}
	if err := sync.OnTurnEnd("s1", "second answer", true); err != nil {
		t.Fatalf("second turn OnTurnEnd() error = %v", err)
	}
	if got := len(out.messages()); got != 4 {
		t.Fatalf("messages after second turn = %d, want 4", got)
	}
}

func TestSessionSyncAnswerEqualToUserTextSkipped(t *testing.T) {
	sync, reg, out := newTestSessionSync(t, true, true)
	target := mustCreate(t, reg, testTarget("bot-a"))
	if err := sync.BindSession("bot-a", target.TargetID, "s1"); err != nil {
		t.Fatal(err)
	}

	if err := sync.OnUserMessage("s1", "web", "c", "same"); err != nil {
		t.Fatal(err)
	}
	if err := sync.OnTurnEnd("s1", "same", true); err != nil {
		t.Fatal(err)
	}
	if got := len(out.messages()); got != 1 {
		t.Fatalf("messages = %d, want 1", got)
	}
}

func TestSessionSyncSwitches(t *testing.T) {
	for name, tc := range map[string]struct {
		mirror  bool
		answers bool
	}{
		"all off":      {false, false},
		"mirror only":  {true, false},
		"answers only": {false, true},
	} {
		t.Run(name, func(t *testing.T) {
			sync, reg, out := newTestSessionSync(t, tc.mirror, tc.answers)
			target := mustCreate(t, reg, testTarget("bot-a"))
			if err := sync.BindSession("bot-a", target.TargetID, "s1"); err != nil {
				t.Fatal(err)
			}
			if err := sync.OnUserMessage("s1", "web", "c", "hello"); err != nil {
				t.Fatal(err)
			}
			if err := sync.OnTurnEnd("s1", "answer", true); err != nil {
				t.Fatal(err)
			}
			want := 0
			if tc.mirror {
				want++
			}
			if tc.answers {
				want++
			}
			if got := len(out.messages()); got != want {
				t.Fatalf("messages = %d, want %d", got, want)
			}
		})
	}
}

func TestSessionSyncRequiresTargetFlag(t *testing.T) {
	sync, reg, out := newTestSessionSync(t, true, true)
	target := testTarget("bot-a")
	target.SyncSession = false
	created := mustCreate(t, reg, target)
	if err := sync.BindSession("bot-a", created.TargetID, "s1"); err != nil {
		t.Fatal(err)
	}

	if err := sync.OnUserMessage("s1", "web", "c", "hello"); err != nil {
		t.Fatal(err)
	}
	if err := sync.OnTurnEnd("s1", "answer", true); err != nil {
		t.Fatal(err)
	}
	if got := len(out.messages()); got != 0 {
		t.Fatalf("messages = %d, want 0", got)
	}
}

func TestSessionSyncIncompleteTurnAndUnbound(t *testing.T) {
	sync, reg, out := newTestSessionSync(t, true, true)
	target := mustCreate(t, reg, testTarget("bot-a"))
	if err := sync.BindSession("bot-a", target.TargetID, "s1"); err != nil {
		t.Fatal(err)
	}

	if err := sync.OnUserMessage("s1", "web", "c", "hello"); err != nil {
		t.Fatal(err)
	}
	if err := sync.OnTurnEnd("s1", "partial", false); err != nil {
		t.Fatal(err)
	}
	if got := len(out.messages()); got != 1 {
		t.Fatalf("incomplete turn sent %d messages", got)
	}

	if err := sync.OnUserMessage("unbound", "web", "c", "hello"); err != nil {
		t.Fatal(err)
	}
	if got := len(out.messages()); got != 1 {
		t.Fatalf("unbound session sent %d messages", got)
	}

	if err := sync.OnTurnEnd("s1", "final", true); err != nil {
		t.Fatal(err)
	}
	if got := len(out.messages()); got != 2 {
		t.Fatalf("completed turn did not send: %d", got)
	}
}

func TestSessionSyncBindErrors(t *testing.T) {
	sync, reg, _ := newTestSessionSync(t, true, true)
	target := mustCreate(t, reg, testTarget("bot-a"))

	if err := sync.BindSession("bot-a", target.TargetID, " "); err == nil {
		t.Fatal("empty session key should fail")
	}
	if err := sync.BindSession("bot-a", "tgt_0000000000000000", "s1"); !errors.Is(err, ErrTargetNotFound) {
		t.Fatalf("unknown target error = %v", err)
	}
}

func TestSessionSyncRetryAfterSendFailure(t *testing.T) {
	sync, reg, out := newTestSessionSync(t, true, true)
	target := mustCreate(t, reg, testTarget("bot-a"))
	if err := sync.BindSession("bot-a", target.TargetID, "s1"); err != nil {
		t.Fatal(err)
	}

	out.mu.Lock()
	out.err = errors.New("boom")
	out.mu.Unlock()

	if err := sync.OnUserMessage("s1", "web", "c", "hello"); err == nil {
		t.Fatal("expected delivery failure")
	}
	if got := len(out.messages()); got != 1 {
		t.Fatalf("failed attempt was not captured: %d", got)
	}

	out.mu.Lock()
	out.err = nil
	out.mu.Unlock()

	if err := sync.OnUserMessage("s1", "web", "c", "hello"); err != nil {
		t.Fatalf("retry error = %v", err)
	}
	if got := len(out.messages()); got != 2 {
		t.Fatalf("retry messages = %d, want 2 (failed attempt + retry)", got)
	}
}

func TestSessionSyncUpdateConfigDisablesAndUnbinds(t *testing.T) {
	sync, reg, out := newTestSessionSync(t, true, true)
	target := mustCreate(t, reg, testTarget("bot-a"))
	if err := sync.BindSession("bot-a", target.TargetID, "s1"); err != nil {
		t.Fatal(err)
	}
	if err := sync.OnUserMessage("s1", "web", "c", "before"); err != nil {
		t.Fatal(err)
	}
	sync.UpdateConfig(config.ProactiveDeliveryConfig{Enabled: false, MirrorUserInput: true, DeliverModelAnswers: true})
	before := len(out.messages())
	if err := sync.OnUserMessage("s1", "web", "c", "after-off"); err != nil {
		t.Fatal(err)
	}
	if err := sync.OnTurnEnd("s1", "answer-off", true); err != nil {
		t.Fatal(err)
	}
	if len(out.messages()) != before {
		t.Fatalf("disabled mirroring still delivered: %d -> %d", before, len(out.messages()))
	}
	// Re-enabling does not silently resurrect the cleared binding.
	sync.UpdateConfig(config.ProactiveDeliveryConfig{Enabled: true, MirrorUserInput: true, DeliverModelAnswers: true})
	if err := sync.OnUserMessage("s1", "web", "c", "after-on"); err != nil {
		t.Fatal(err)
	}
	if len(out.messages()) != before {
		t.Fatalf("binding was not cleared on disable: %d -> %d", before, len(out.messages()))
	}
	if err := sync.BindSession("bot-a", target.TargetID, "s1"); err != nil {
		t.Fatal(err)
	}
	if err := sync.OnUserMessage("s1", "web", "c", "rebound"); err != nil {
		t.Fatal(err)
	}
	if len(out.messages()) != before+1 {
		t.Fatalf("rebound mirror did not deliver: %d", len(out.messages()))
	}
}
