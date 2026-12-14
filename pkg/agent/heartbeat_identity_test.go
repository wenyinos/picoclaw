package agent

import (
	"context"
	"testing"
	"time"
)

func TestHeartbeatDoesNotOverwriteRealInboundIdentity(t *testing.T) {
	al, _, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	if err := al.state.SetLastChannel("telegram:user-real"); err != nil {
		t.Fatal(err)
	}
	if err := al.state.SetLastChatType("direct"); err != nil {
		t.Fatal(err)
	}
	// Give the synthetic turn a group target; it must neither become "direct"
	// nor replace the real inbound destination.
	if _, err := al.ProcessHeartbeatWithDestination(context.Background(),
		"check heartbeat", "telegram", "group-99", "group"); err != nil {
		t.Fatalf("ProcessHeartbeatWithDestination: %v", err)
	}
	channel, _, chatType := al.state.LastSnapshot()
	if channel != "telegram:user-real" || chatType != "direct" {
		t.Fatalf("heartbeat overwrote state: channel=%q chatType=%q", channel, chatType)
	}
}

func TestHeartbeatDestinationChatTypeNotForcedDirect(t *testing.T) {
	al, _, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	// No state yet: a heartbeat with unknown chat type must not record the
	// synthetic address as a real direct conversation.
	if _, err := al.ProcessHeartbeatWithDestination(context.Background(),
		"check heartbeat", "telegram", "chat-1", ""); err != nil {
		t.Fatalf("ProcessHeartbeatWithDestination: %v", err)
	}
	time.Sleep(10 * time.Millisecond)
	channel, _, chatType := al.state.LastSnapshot()
	if channel != "" || chatType != "" {
		t.Fatalf("heartbeat recorded synthetic destination: channel=%q chatType=%q", channel, chatType)
	}
}
