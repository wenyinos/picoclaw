package grouphistory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	root := t.TempDir()
	store, err := Open(Options{Root: root, RetentionDays: 14, MaxFileBytes: 1 << 20})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func waitReady(t *testing.T, store *Store) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		res, err := store.Query("telegram", "", "chat-1", Query{Kind: "files", Limit: 10})
		if err != nil {
			t.Fatalf("query files: %v", err)
		}
		if len(res.Files) > 0 && res.Files[0].Status == "ready" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("attachment did not become ready")
}

func TestCaptureQueryAndMaterialize(t *testing.T) {
	store := openTestStore(t)
	dir := t.TempDir()
	filePath := filepath.Join(dir, "minutes.txt")
	if err := os.WriteFile(filePath, []byte("delivery date: 2026-12-20"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := store.Capture(Inbound{
		Channel:           "telegram",
		GroupID:           "chat-1",
		PlatformMessageID: "m1",
		SenderID:          "u1",
		SenderName:        "Alice",
		SentAt:            now.Add(-2 * time.Minute),
		Type:              "text",
		Text:              "first message",
	}); err != nil {
		t.Fatalf("capture text: %v", err)
	}
	if err := store.Capture(Inbound{
		Channel:           "telegram",
		GroupID:           "chat-1",
		PlatformMessageID: "m2",
		SenderID:          "u2",
		SenderName:        "Bob",
		SentAt:            now.Add(-time.Minute),
		Type:              "attachment",
		Text:              "see attached",
		Attachments: []Attachment{{
			Key: "f1", Name: "minutes.txt", MIMEType: "text/plain", LocalPath: filePath,
		}},
	}); err != nil {
		t.Fatalf("capture attachment: %v", err)
	}
	waitReady(t, store)

	res, err := store.Query("telegram", "", "chat-1", Query{Kind: "messages", Limit: 10})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(res.Messages) != 2 {
		t.Fatalf("messages = %d, want 2", len(res.Messages))
	}
	if res.Messages[0].Text != "see attached" || res.Messages[1].Text != "first message" {
		t.Fatalf("unexpected order: %+v", res.Messages)
	}
	if len(res.Messages[0].Attachments) != 1 || res.Messages[0].Attachments[0].Status != "ready" {
		t.Fatalf("attachments = %+v", res.Messages[0].Attachments)
	}

	files, err := store.Query("telegram", "", "chat-1", Query{Kind: "files", Limit: 10})
	if err != nil {
		t.Fatalf("query files: %v", err)
	}
	if len(files.Files) != 1 {
		t.Fatalf("files = %d, want 1", len(files.Files))
	}
	path, cleanup, err := store.Materialize("telegram", "", "chat-1", files.Files[0].ID, dir)
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	defer cleanup()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read copy: %v", err)
	}
	if !strings.Contains(string(data), "2026-12-20") {
		t.Fatalf("copy content = %q", data)
	}

	block, err := store.RecentContext("telegram", "", "chat-1", 10, 4000)
	if err != nil {
		t.Fatalf("recent context: %v", err)
	}
	if !strings.Contains(block, "group_history_context") ||
		!strings.Contains(block, "first message") ||
		!strings.Contains(block, "Alice") {
		t.Fatalf("unexpected context block: %s", block)
	}
}

func TestRetentionSkipsOldAndSweeps(t *testing.T) {
	store := openTestStore(t)
	old := time.Now().Add(-15 * 24 * time.Hour)
	if err := store.Capture(Inbound{
		Channel:           "telegram",
		GroupID:           "chat-1",
		PlatformMessageID: "old",
		SentAt:            old,
		Text:              "too old",
	}); err != nil {
		t.Fatalf("capture old: %v", err)
	}
	res, err := store.Query("telegram", "", "chat-1", Query{Kind: "messages", Limit: 10})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(res.Messages) != 0 {
		t.Fatalf("old message should be skipped, got %+v", res.Messages)
	}

	// Insert a message directly, then sweep it.
	if err := store.Capture(Inbound{
		Channel: "telegram", GroupID: "chat-1", PlatformMessageID: "fresh",
		SentAt: time.Now(), Text: "fresh",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`UPDATE messages SET sent_at = ? WHERE platform_message_id = 'fresh'`, old.Unix()); err != nil {
		t.Fatal(err)
	}
	if err := store.Sweep(time.Now()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	var count int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM messages`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("messages after sweep = %d, want 0", count)
	}
}

func TestCaptureInboundRequiresGroupAndSupportedChannel(t *testing.T) {
	if CaptureEnabled("irc") {
		t.Fatal("irc must not capture group history")
	}
	if !CaptureEnabled("telegram") || !CaptureEnabled("whatsapp_native") {
		t.Fatal("declared capture channels must be enabled")
	}
}

func TestCaptureInboundIgnoresAccountForScope(t *testing.T) {
	store := openTestStore(t)
	SetDefault(store)
	t.Cleanup(func() { SetDefault(nil) })

	CaptureInbound("telegram", bus.InboundMessage{
		Context: bus.InboundContext{
			Channel:  "telegram",
			Account:  "account-a",
			ChatID:   "chat-9",
			ChatType: "group",
		},
		Channel:   "telegram",
		ChatID:    "chat-9",
		SenderID:  "u1",
		MessageID: "m9",
		Content:   "hello group",
	}, nil)

	res, err := store.Query("telegram", "", "chat-9", Query{Kind: "messages", Limit: 10})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(res.Messages) != 1 || res.Messages[0].Text != "hello group" {
		t.Fatalf("messages = %+v", res.Messages)
	}
}
