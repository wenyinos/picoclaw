package whatsapp

import (
	"context"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func TestStart_DoesNotMutateDefaultDialer(t *testing.T) {
	orig := websocket.DefaultDialer.HandshakeTimeout
	t.Cleanup(func() {
		websocket.DefaultDialer.HandshakeTimeout = orig
	})

	messageBus := bus.NewMessageBus()
	ch := &WhatsAppChannel{
		BaseChannel: channels.NewBaseChannel("whatsapp", config.WhatsAppSettings{}, messageBus, nil),
		url:         "ws://127.0.0.1:1/nonexistent",
	}
	_ = ch.Start(context.Background())

	if got := websocket.DefaultDialer.HandshakeTimeout; got != orig {
		t.Fatalf(
			"websocket.DefaultDialer.HandshakeTimeout mutated: got %v, want %v (expected != %v)",
			got,
			orig,
			10*time.Second,
		)
	}
}

func TestHandleIncomingMessage_DoesNotConsumeGenericCommandsLocally(t *testing.T) {
	messageBus := bus.NewMessageBus()
	ch := &WhatsAppChannel{
		BaseChannel: channels.NewBaseChannel("whatsapp", config.WhatsAppSettings{}, messageBus, nil),
		ctx:         context.Background(),
	}

	ch.handleIncomingMessage(map[string]any{
		"type":    "message",
		"id":      "mid1",
		"from":    "user1",
		"chat":    "chat1",
		"content": "/help",
	})

	inbound, ok := <-messageBus.InboundChan()
	if !ok {
		t.Fatal("expected inbound message to be forwarded")
	}
	if inbound.Channel != "whatsapp" {
		t.Fatalf("channel=%q", inbound.Channel)
	}
	if inbound.Content != "/help" {
		t.Fatalf("content=%q", inbound.Content)
	}
}
