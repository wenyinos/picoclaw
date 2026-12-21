package wecomapp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/media"
)

type fakeWeComAPI struct {
	tokenCalls  atomic.Int32
	sendCalls   atomic.Int32
	uploadCalls atomic.Int32

	mu           sync.Mutex
	sendPayloads []wecomSendMessageRequest
	uploadTypes  []string
	failMarkdown bool
}

func (f *fakeWeComAPI) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/cgi-bin/gettoken", func(w http.ResponseWriter, r *http.Request) {
		f.tokenCalls.Add(1)
		writeJSON(w, map[string]any{
			"errcode":      0,
			"errmsg":       "ok",
			"access_token": "test-access-token",
			"expires_in":   7200,
		})
	})
	mux.HandleFunc("/cgi-bin/message/send", func(w http.ResponseWriter, r *http.Request) {
		f.sendCalls.Add(1)
		body, _ := io.ReadAll(r.Body)
		var payload wecomSendMessageRequest
		_ = json.Unmarshal(body, &payload)

		f.mu.Lock()
		f.sendPayloads = append(f.sendPayloads, payload)
		failMarkdown := f.failMarkdown
		f.mu.Unlock()

		if failMarkdown && payload.MsgType == "markdown" {
			writeJSON(w, map[string]any{"errcode": 40058, "errmsg": "invalid markdown"})
			return
		}
		writeJSON(w, map[string]any{"errcode": 0, "errmsg": "ok"})
	})
	mux.HandleFunc("/cgi-bin/media/upload", func(w http.ResponseWriter, r *http.Request) {
		f.uploadCalls.Add(1)
		if _, _, err := r.FormFile("media"); err != nil {
			writeJSON(w, map[string]any{"errcode": 40004, "errmsg": "invalid media"})
			return
		}
		f.mu.Lock()
		f.uploadTypes = append(f.uploadTypes, r.URL.Query().Get("type"))
		f.mu.Unlock()
		writeJSON(w, map[string]any{"errcode": 0, "errmsg": "ok", "media_id": "MID-1", "type": "image"})
	})
	return mux
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func newAPIChannel(t *testing.T) (*WeComAppChannel, *fakeWeComAPI) {
	t.Helper()
	fake := &fakeWeComAPI{}
	server := httptest.NewServer(fake.handler())
	t.Cleanup(server.Close)

	settings := testSettings()
	settings.APIBaseURL = server.URL
	ch, _ := newTestChannel(t, settings)
	if err := ch.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return ch, fake
}

func TestSendMessageRequestAndTokenCache(t *testing.T) {
	ch, fake := newAPIChannel(t)
	ctx := context.Background()

	if _, err := ch.Send(ctx, bus.OutboundMessage{ChatID: "zhangsan", Content: "hello"}); err != nil {
		t.Fatalf("first Send: %v", err)
	}
	if _, err := ch.Send(ctx, bus.OutboundMessage{ChatID: "zhangsan", Content: "again"}); err != nil {
		t.Fatalf("second Send: %v", err)
	}

	if got := fake.tokenCalls.Load(); got != 1 {
		t.Fatalf("token calls = %d, want 1 (cache should be reused)", got)
	}
	if got := fake.sendCalls.Load(); got != 2 {
		t.Fatalf("send calls = %d, want 2", got)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	first := fake.sendPayloads[0]
	if first.ToUser != "zhangsan" || first.MsgType != "text" || first.AgentID != 1000002 {
		t.Fatalf("unexpected payload: %+v", first)
	}
	if first.Text == nil || first.Text.Content != "hello" {
		t.Fatalf("unexpected text: %+v", first.Text)
	}
}

func TestSendMarkdownFallsBackToText(t *testing.T) {
	ch, fake := newAPIChannel(t)
	fake.failMarkdown = true

	if _, err := ch.Send(context.Background(), bus.OutboundMessage{
		ChatID:  "zhangsan",
		Content: "**bold**",
	}); err != nil {
		t.Fatalf("Send: %v", err)
	}

	if got := fake.sendCalls.Load(); got != 2 {
		t.Fatalf("send calls = %d, want 2 (markdown then text)", got)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.sendPayloads[0].MsgType != "markdown" {
		t.Fatalf("first msgtype = %q, want markdown", fake.sendPayloads[0].MsgType)
	}
	if fake.sendPayloads[1].MsgType != "text" {
		t.Fatalf("second msgtype = %q, want text", fake.sendPayloads[1].MsgType)
	}
}

func TestTokenCacheRefresh(t *testing.T) {
	ch, fake := newAPIChannel(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ch.api.now = func() time.Time { return base }

	ctx := context.Background()
	if _, err := ch.Send(ctx, bus.OutboundMessage{ChatID: "u", Content: "one"}); err != nil {
		t.Fatalf("first Send: %v", err)
	}
	if got := fake.tokenCalls.Load(); got != 1 {
		t.Fatalf("token calls after first send = %d, want 1", got)
	}

	// Move beyond the 7200s TTL minus the refresh skew.
	ch.api.now = func() time.Time { return base.Add(3 * time.Hour) }
	if _, err := ch.Send(ctx, bus.OutboundMessage{ChatID: "u", Content: "two"}); err != nil {
		t.Fatalf("second Send: %v", err)
	}
	if got := fake.tokenCalls.Load(); got != 2 {
		t.Fatalf("token calls after refresh = %d, want 2", got)
	}
}

func TestSendSplitsLongMessages(t *testing.T) {
	ch, fake := newAPIChannel(t)
	content := strings.Repeat("a", 5000)

	if _, err := ch.Send(context.Background(), bus.OutboundMessage{ChatID: "u", Content: content}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got := fake.sendCalls.Load(); got < 2 {
		t.Fatalf("send calls = %d, want >= 2", got)
	}
}

func TestSendMediaUploadsAndSends(t *testing.T) {
	ch, fake := newAPIChannel(t)
	store := media.NewFileMediaStore()
	ch.SetMediaStore(store)
	t.Cleanup(func() { _ = store.ReleaseAll("wecomapp-test") })

	path := filepath.Join(t.TempDir(), "picture.png")
	if err := os.WriteFile(path, []byte("\x89PNG\r\n\x1a\nfake"), 0o600); err != nil {
		t.Fatalf("write temp image: %v", err)
	}
	ref, err := store.Store(path, media.MediaMeta{Filename: "picture.png"}, "wecomapp-test")
	if err != nil {
		t.Fatalf("store temp image: %v", err)
	}

	if _, err := ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		ChatID: "zhangsan",
		Parts:  []bus.MediaPart{{Type: "image", Ref: ref, Filename: "picture.png"}},
	}); err != nil {
		t.Fatalf("SendMedia: %v", err)
	}

	if got := fake.uploadCalls.Load(); got != 1 {
		t.Fatalf("upload calls = %d, want 1", got)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.uploadTypes) != 1 || fake.uploadTypes[0] != "image" {
		t.Fatalf("upload types = %v, want [image]", fake.uploadTypes)
	}
	last := fake.sendPayloads[len(fake.sendPayloads)-1]
	if last.MsgType != "image" || last.Image == nil || last.Image.MediaID != "MID-1" {
		t.Fatalf("unexpected media payload: %+v", last)
	}
}

func TestSendMediaRespectsAttachmentLimit(t *testing.T) {
	ch, fake := newAPIChannel(t)
	ch.config.MaxAttachmentBytes = 1
	store := media.NewFileMediaStore()
	ch.SetMediaStore(store)
	t.Cleanup(func() { _ = store.ReleaseAll("wecomapp-test") })

	path := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(path, []byte("too large"), 0o600); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	ref, err := store.Store(path, media.MediaMeta{Filename: "big.bin"}, "wecomapp-test")
	if err != nil {
		t.Fatalf("store temp file: %v", err)
	}

	if _, err := ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		ChatID: "u",
		Parts:  []bus.MediaPart{{Type: "file", Ref: ref, Filename: "big.bin"}},
	}); err == nil {
		t.Fatal("expected attachment limit error")
	}
	if got := fake.uploadCalls.Load(); got != 0 {
		t.Fatalf("upload calls = %d, want 0", got)
	}
}

func TestResolveOutboundPart_RejectsUnsafeRefs(t *testing.T) {
	ch, _ := newAPIChannel(t)
	cases := []string{
		"file:///etc/passwd",
		"/etc/passwd",
		"http://127.0.0.1:8080/secret.png",
		"http://169.254.169.254/latest/meta-data",
	}
	for _, ref := range cases {
		t.Run(ref, func(t *testing.T) {
			if _, _, _, _, err := ch.resolveOutboundPart(context.Background(), bus.MediaPart{Ref: ref}); err == nil {
				t.Fatalf("resolveOutboundPart(%q) expected error", ref)
			}
		})
	}
}
