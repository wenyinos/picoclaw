package pico

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

func newTestPicoApprovalChannel(t *testing.T) (*PicoChannel, *bus.MessageBus) {
	t.Helper()
	msgBus := bus.NewMessageBus()
	cfg := &config.PicoSettings{
		Token: *config.NewSecureString("test-secret-token"),
	}
	bc := &config.Channel{
		Type:    config.ChannelPico,
		Enabled: true,
	}
	ch, err := NewPicoChannel(bc, cfg, msgBus)
	if err != nil {
		t.Fatalf("NewPicoChannel: %v", err)
	}
	ch.SetRunning(true)
	return ch, msgBus
}

func TestSendApprovalAndResolveBroadcastsUpdateWithoutTypingStop(t *testing.T) {
	ch, msgBus := newTestPicoApprovalChannel(t)
	defer msgBus.Close()

	var mu sync.Mutex
	var frames []PicoMessage
	ch.broadcastFn = func(_ string, msg PicoMessage) error {
		mu.Lock()
		frames = append(frames, msg)
		mu.Unlock()
		return nil
	}

	msgID, err := ch.SendApproval(context.Background(), "pico:sess-1", "pico-user", "ap-100", "exec", "ls -la")
	if err != nil {
		t.Fatalf("SendApproval: %v", err)
	}
	if msgID == "" {
		t.Fatalf("expected non-empty message id")
	}

	mu.Lock()
	if len(frames) != 1 {
		mu.Unlock()
		t.Fatalf("got %d frames, want 1", len(frames))
	}
	createFrame := frames[0]
	mu.Unlock()

	if createFrame.Type != TypeMessageCreate {
		t.Fatalf("create frame type = %q, want %q", createFrame.Type, TypeMessageCreate)
	}
	if createFrame.Payload[PayloadKeyKind] != MessageKindApproval {
		t.Fatalf("kind = %v, want %q", createFrame.Payload[PayloadKeyKind], MessageKindApproval)
	}
	if createFrame.Payload[PayloadKeyApprovalStatus] != ApprovalStatusPending {
		t.Fatalf("status = %v, want %q", createFrame.Payload[PayloadKeyApprovalStatus], ApprovalStatusPending)
	}

	body, _ := json.Marshal(map[string]any{
		"approval_id": "ap-100",
		"action":      "approve",
		"session_id":  "sess-1",
	})
	req := httptest.NewRequest(http.MethodPost, "/pico/approval", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-secret-token")
	rr := httptest.NewRecorder()
	ch.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /pico/approval status = %d, body = %s", rr.Code, rr.Body.String())
	}

	mu.Lock()
	defer mu.Unlock()
	if len(frames) != 2 {
		t.Fatalf("got %d frames after resolve, want 2", len(frames))
	}
	for _, f := range frames {
		if f.Type == TypeTypingStop {
			t.Fatalf("unexpected typing.stop frame during approval resolution")
		}
	}
	updateFrame := frames[1]
	if updateFrame.Type != TypeMessageUpdate {
		t.Fatalf("update frame type = %q, want %q", updateFrame.Type, TypeMessageUpdate)
	}
	if updateFrame.Payload[PayloadKeyApprovalStatus] != ApprovalStatusApproved {
		t.Fatalf("status = %v, want %q", updateFrame.Payload[PayloadKeyApprovalStatus], ApprovalStatusApproved)
	}
}

func TestClearApprovalMarksPendingExpired(t *testing.T) {
	ch, msgBus := newTestPicoApprovalChannel(t)
	defer msgBus.Close()

	var frames []PicoMessage
	ch.broadcastFn = func(_ string, msg PicoMessage) error {
		frames = append(frames, msg)
		return nil
	}

	if _, err := ch.SendApproval(
		context.Background(),
		"pico:sess-2",
		"pico-user",
		"ap-200",
		"write_file",
		"a.txt",
	); err != nil {
		t.Fatalf("SendApproval: %v", err)
	}
	ch.ClearApproval("ap-200")

	if len(frames) != 2 {
		t.Fatalf("got %d frames, want 2", len(frames))
	}
	if frames[1].Type != TypeMessageUpdate || frames[1].Payload[PayloadKeyApprovalStatus] != ApprovalStatusExpired {
		t.Fatalf("expected expired message.update, got %+v", frames[1])
	}
}

func TestUploadSafetyHelpers(t *testing.T) {
	if got := sanitizeUploadFilename("../../etc/passwd"); strings.Contains(got, "..") || strings.Contains(got, "/") {
		t.Fatalf("sanitizeUploadFilename failed to strip traversal: %q", got)
	}
	if _, ok := normalizeUploadMIME("notes.md", "text/markdown"); !ok {
		t.Fatalf("expected text/markdown to be allowed")
	}
	if _, ok := normalizeUploadMIME("malware.exe", "application/x-msdownload"); ok {
		t.Fatalf("expected application/x-msdownload to be rejected")
	}
	if _, ok := normalizeUploadMIME("report.pdf", "application/pdf"); !ok {
		t.Fatalf("expected application/pdf to be allowed")
	}
}
