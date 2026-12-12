package imessage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

func TestBridgeRoundTrip(t *testing.T) {
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "bridge.sh")
	script := `#!/bin/sh
while IFS= read -r line; do
  printf '%s\n' '{"ok":true}'
  printf '%s\n' '{"event":"message","id":"42","from":"+15551234567","text":"hello from bridge","date":"2024-01-02T03:04:05Z","service":"iMessage"}'
done
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write bridge script: %v", err)
	}

	ch, messageBus := newTestChannel(t, &config.IMessageSettings{
		Service:       "iMessage",
		BridgeCommand: scriptPath,
	})
	ch.probe = platformProbe{
		GOOS: "linux",
		LookPath: func(string) (string, error) {
			return "", os.ErrNotExist
		},
	}

	ctx := context.Background()
	if err := ch.Start(ctx); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if !ch.IsRunning() {
		t.Fatal("IsRunning() = false, want true with a running bridge")
	}

	if _, err := ch.Send(ctx, bus.OutboundMessage{ChatID: "+15551234567", Content: "outbound"}); err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	select {
	case msg := <-messageBus.InboundChan():
		if msg.Context.ChatID != "+15551234567" {
			t.Errorf("ChatID = %q, want +15551234567", msg.Context.ChatID)
		}
		if msg.Context.SenderID != "+15551234567" {
			t.Errorf("SenderID = %q, want +15551234567", msg.Context.SenderID)
		}
		if msg.Context.ChatType != "direct" {
			t.Errorf("ChatType = %q, want direct", msg.Context.ChatType)
		}
		if msg.Context.MessageID != "42" {
			t.Errorf("MessageID = %q, want 42", msg.Context.MessageID)
		}
		if msg.Content != "hello from bridge" {
			t.Errorf("Content = %q, want hello from bridge", msg.Content)
		}
		if msg.Context.Raw["date"] != "2024-01-02T03:04:05Z" {
			t.Errorf("Raw[date] = %q, want 2024-01-02T03:04:05Z", msg.Context.Raw["date"])
		}
		if msg.Sender.CanonicalID != "imessage:+15551234567" {
			t.Errorf("CanonicalID = %q, want imessage:+15551234567", msg.Sender.CanonicalID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for bridge inbound message")
	}

	if err := ch.Stop(ctx); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if ch.IsRunning() {
		t.Fatal("IsRunning() = true after Stop()")
	}
}

func TestBridgeIgnoresMismatchedService(t *testing.T) {
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "bridge.sh")
	script := `#!/bin/sh
printf '%s\n' '{"event":"message","id":"1","from":"sms@example.com","text":"sms","service":"SMS"}'
printf '%s\n' '{"event":"message","id":"2","from":"im@example.com","text":"im","service":"iMessage"}'
while IFS= read -r line; do :; done
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write bridge script: %v", err)
	}

	ch, messageBus := newTestChannel(t, &config.IMessageSettings{
		Service:       "iMessage",
		BridgeCommand: scriptPath,
	})
	ch.probe = platformProbe{GOOS: "linux", LookPath: func(string) (string, error) { return "", os.ErrNotExist }}

	ctx := context.Background()
	if err := ch.Start(ctx); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	defer ch.Stop(ctx)

	select {
	case msg := <-messageBus.InboundChan():
		if msg.Context.ChatID != "im@example.com" {
			t.Fatalf("ChatID = %q, want only the iMessage sender", msg.Context.ChatID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for matching bridge message")
	}

	select {
	case msg := <-messageBus.InboundChan():
		t.Fatalf("unexpected second inbound message: %#v", msg)
	case <-time.After(200 * time.Millisecond):
	}
}
