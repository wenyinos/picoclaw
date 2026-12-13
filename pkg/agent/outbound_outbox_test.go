package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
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
