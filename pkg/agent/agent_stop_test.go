package agent

import (
	"context"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
)

func TestTryHandleStopCommandSilentSuppressesReply(t *testing.T) {
	t.Parallel()

	al, _, msgBus, _, cleanup := newTestAgentLoop(t)
	defer cleanup()

	handled := al.tryHandleStopCommand(context.Background(), bus.InboundMessage{
		Context: bus.InboundContext{
			Channel:  "pico",
			ChatID:   "pico:silent",
			ChatType: "direct",
			SenderID: "pico-user",
			Raw:      map[string]string{bus.MetadataSilentStop: "true"},
		},
		Content: "/stop",
	}, "session-silent")
	if !handled {
		t.Fatal("expected stop command to be handled")
	}

	select {
	case outbound := <-msgBus.OutboundChan():
		t.Fatalf("unexpected silent stop reply: %q", outbound.Content)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestTryHandleStopCommandPublishesReplyWithoutSilentFlag(t *testing.T) {
	t.Parallel()

	al, _, msgBus, _, cleanup := newTestAgentLoop(t)
	defer cleanup()

	handled := al.tryHandleStopCommand(context.Background(), bus.InboundMessage{
		Context: bus.InboundContext{
			Channel:  "pico",
			ChatID:   "pico:normal",
			ChatType: "direct",
			SenderID: "pico-user",
		},
		Content: "/stop",
	}, "session-normal")
	if !handled {
		t.Fatal("expected stop command to be handled")
	}

	select {
	case outbound := <-msgBus.OutboundChan():
		if outbound.Content == "" {
			t.Fatal("expected a stop reply")
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for stop reply")
	}
}
