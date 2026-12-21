package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
)

func TestOutboundOutboxPersistsLimitsAndDrains(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "outbound-failed.json")
	o := newOutboundOutbox(path)
	for i := 0; i < outboundOutboxMaxPerChat+2; i++ {
		o.Add(bus.OutboundMessage{
			Channel: "telegram",
			ChatID:  "chat-1",
			Content: fmt.Sprintf("reply-%d", i),
			Context: bus.InboundContext{ChatType: "direct"},
		})
	}
	entries := o.loadLocked()
	if len(entries) != outboundOutboxMaxPerChat {
		t.Fatalf("entries = %d, want %d", len(entries), outboundOutboxMaxPerChat)
	}
	for i, entry := range entries {
		want := fmt.Sprintf("reply-%d", i+2)
		if entry.Content != want {
			t.Fatalf("entries[%d].Content = %q, want %q", i, entry.Content, want)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}

	sent := 0
	got := o.Drain(context.Background(), func(context.Context, bus.OutboundMessage) error {
		sent++
		return nil
	})
	if got != len(entries) || sent != len(entries) {
		t.Fatalf("drained = %d, sent = %d, want %d", got, sent, len(entries))
	}
	if entries = o.loadLocked(); len(entries) != 0 {
		t.Fatalf("entries after drain = %d", len(entries))
	}
}

func TestOutboundOutboxRetriesStopAtLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "outbound-failed.json")
	o := newOutboundOutbox(path)
	o.Add(bus.OutboundMessage{Channel: "telegram", ChatID: "chat-1", Content: "reply"})
	for i := 0; i < outboundOutboxMaxTries+1; i++ {
		o.Drain(context.Background(), func(context.Context, bus.OutboundMessage) error {
			return errors.New("temporary")
		})
	}
	entries := o.loadLocked()
	if len(entries) != 1 || entries[0].Attempts != outboundOutboxMaxTries {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestOutboundOutboxRetainsFailureAndClearsAfterRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "outbound-failed.json")
	o := newOutboundOutbox(path)
	o.Add(bus.OutboundMessage{Channel: "telegram", ChatID: "chat-1", Content: "reply"})
	got := o.Drain(context.Background(), func(context.Context, bus.OutboundMessage) error {
		return errors.New("temporary failure")
	})
	if got != 0 {
		t.Fatalf("drained = %d, want 0", got)
	}
	entries := o.loadLocked()
	if len(entries) != 1 || entries[0].Attempts != 1 {
		t.Fatalf("entries after failure = %+v", entries)
	}
	got = o.Drain(context.Background(), func(context.Context, bus.OutboundMessage) error { return nil })
	if got != 1 {
		t.Fatalf("drained after recovery = %d, want 1", got)
	}
	if entries = o.loadLocked(); len(entries) != 0 {
		t.Fatalf("entries after recovery = %+v", entries)
	}
}

func TestOutboundOutboxDoesNotAutoRetryUnknownOrPartial(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"unknown", fmt.Errorf("ambiguous: %w", channels.ErrOutcomeUnknown)},
		{"partial", fmt.Errorf("partial: %w", errOutboundPartialDelivery)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state", "outbound-failed.json")
			o := newOutboundOutbox(path)
			o.Add(bus.OutboundMessage{Channel: "telegram", ChatID: "chat-1", Content: "reply"})
			calls := 0
			for i := 0; i < 2; i++ {
				o.Drain(context.Background(), func(context.Context, bus.OutboundMessage) error {
					calls++
					return tc.err
				})
			}
			if calls != 1 {
				t.Fatalf("unknown/partial entry was replayed %d times", calls)
			}
			entries := o.loadLocked()
			if len(entries) != 1 || entries[0].Outcome == "" {
				t.Fatalf("entries = %+v", entries)
			}
		})
	}
}

func TestOutboundOutboxAddWithOutcomeReplaysOnlyFailed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "outbound-failed.json")
	o := newOutboundOutbox(path)
	o.AddWithOutcome(
		bus.OutboundMessage{Channel: "telegram", ChatID: "chat-1", Content: "unknown-msg"},
		string(channels.DeliveryUnknown),
	)
	o.AddWithOutcome(
		bus.OutboundMessage{Channel: "telegram", ChatID: "chat-1", Content: "partial-msg"},
		string(channels.DeliveryPartial),
	)
	o.AddWithOutcome(
		bus.OutboundMessage{Channel: "telegram", ChatID: "chat-1", Content: "failed-msg"},
		string(channels.DeliveryFailed),
	)

	var replayed []string
	got := o.Drain(context.Background(), func(_ context.Context, msg bus.OutboundMessage) error {
		replayed = append(replayed, msg.Content)
		return nil
	})
	if got != 1 || len(replayed) != 1 || replayed[0] != "failed-msg" {
		t.Fatalf("got = %d, replayed = %v, want [failed-msg]", got, replayed)
	}
	entries := o.loadLocked()
	if len(entries) != 2 {
		t.Fatalf("remaining entries = %+v, want 2 (unknown and partial)", entries)
	}
}
