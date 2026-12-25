package grouphistory

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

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
	if _, err := store.db.Exec(
		`UPDATE messages SET sent_at = ? WHERE platform_message_id = 'fresh'`,
		old.Unix(),
	); err != nil {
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
	if !CaptureEnabled("telegram") || !CaptureEnabled("dingtalk") || !CaptureEnabled("whatsapp_native") {
		t.Fatal("declared capture channels must be enabled")
	}
}

func TestCaptureInboundMessageSupportsMultiBotInstanceName(t *testing.T) {
	store := openTestStore(t)
	SetDefault(store)
	t.Cleanup(func() { SetDefault(nil) })

	// Private chats, empty chat IDs, and empty messages are rejected.
	CaptureInboundMessage("tg_team_bot", bus.InboundMessage{
		Context:   bus.InboundContext{ChatID: "u1", ChatType: "direct"},
		ChatID:    "u1",
		MessageID: "m-dm",
		Content:   "private message",
	}, nil)
	CaptureInboundMessage("tg_team_bot", bus.InboundMessage{
		Context:   bus.InboundContext{ChatID: "", ChatType: "group"},
		ChatID:    "",
		MessageID: "m-empty-chat",
		Content:   "no group id",
	}, nil)
	CaptureInboundMessage("tg_team_bot", bus.InboundMessage{
		Context:   bus.InboundContext{ChatID: "group-42", ChatType: "group"},
		ChatID:    "group-42",
		MessageID: "m-empty-body",
		Content:   "   ",
	}, nil)

	// Custom instance name bypasses the static allowlist and preserves instance name.
	CaptureInboundMessage("tg_team_bot", bus.InboundMessage{
		Context: bus.InboundContext{
			Channel:  "tg_team_bot",
			ChatID:   "group-42",
			ChatType: "group",
		},
		Channel:   "tg_team_bot",
		ChatID:    "group-42",
		SenderID:  "u1",
		MessageID: "m-group-1",
		Content:   "hello multi-bot group",
	}, nil)

	// DingTalk is also enabled in CaptureEnabled.
	CaptureInbound("dingtalk", bus.InboundMessage{
		Context:   bus.InboundContext{Channel: "dingtalk", ChatID: "dt-group-1", ChatType: "group"},
		Channel:   "dingtalk",
		ChatID:    "dt-group-1",
		SenderID:  "u2",
		MessageID: "dt-m1",
		Content:   "hello dingtalk group",
	}, nil)

	res, err := store.Query("tg_team_bot", "", "group-42", Query{Kind: "messages", Limit: 10})
	if err != nil {
		t.Fatalf("query tg_team_bot: %v", err)
	}
	if len(res.Messages) != 1 || res.Messages[0].Text != "hello multi-bot group" {
		t.Fatalf("tg_team_bot messages = %+v", res.Messages)
	}

	dtRes, err := store.Query("dingtalk", "", "dt-group-1", Query{Kind: "messages", Limit: 10})
	if err != nil {
		t.Fatalf("query dingtalk: %v", err)
	}
	if len(dtRes.Messages) != 1 || dtRes.Messages[0].Text != "hello dingtalk group" {
		t.Fatalf("dingtalk messages = %+v", dtRes.Messages)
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

func TestAttachmentIDIncludesGroupID(t *testing.T) {
	id1 := attachmentID("g_alpha", "msg-1", "media-0")
	id2 := attachmentID("g_beta", "msg-1", "media-0")
	if id1 == id2 {
		t.Fatalf("expected distinct attachment IDs across groups, both got %q", id1)
	}
}

func TestCaptureDuplicateDoesNotAttachToExistingMessage(t *testing.T) {
	store := openTestStore(t)
	now := time.Now()
	if err := store.Capture(Inbound{
		Channel:           "telegram",
		GroupID:           "chat-dup",
		PlatformMessageID: "dup-1",
		SentAt:            now,
		Text:              "first",
	}); err != nil {
		t.Fatalf("first capture: %v", err)
	}
	if err := store.Capture(Inbound{
		Channel:           "telegram",
		GroupID:           "chat-dup",
		PlatformMessageID: "dup-1",
		SentAt:            now,
		Text:              "second duplicate",
		Attachments: []Attachment{
			{Key: "media-0", Name: "evil.txt"},
		},
	}); err != nil {
		t.Fatalf("duplicate capture: %v", err)
	}
	var attCount int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM attachments`).Scan(&attCount); err != nil {
		t.Fatalf("count attachments: %v", err)
	}
	if attCount != 0 {
		t.Fatalf("duplicate message must not insert attachments, got %d", attCount)
	}
}

func TestCaptureAndCloseConcurrentNoPanic(t *testing.T) {
	root := t.TempDir()
	store, err := Open(Options{Root: root, RetentionDays: 14, MaxFileBytes: 1 << 20})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				_ = store.Capture(Inbound{
					Channel: "telegram",
					GroupID: "chat-race",
					PlatformMessageID: strings.Repeat(
						"m",
						1,
					) + string(
						rune('0'+worker),
					) + "-" + string(
						rune('a'+(i%26)),
					),
					SentAt: time.Now(),
					Text:   "race message",
					Attachments: []Attachment{
						{Key: "media-0", Name: "f.bin"},
					},
				})
			}
		}(w)
	}
	time.Sleep(2 * time.Millisecond)
	_ = store.Close()
	wg.Wait()
}

func TestTruncateRunesUTF8SafeInCaptureAndQuery(t *testing.T) {
	store := openTestStore(t)
	longZH := strings.Repeat("中", maxMessageChars+25)
	if err := store.Capture(Inbound{
		Channel:           "telegram",
		GroupID:           "chat-utf8",
		PlatformMessageID: "zh-1",
		SentAt:            time.Now(),
		Type:              "text",
		Text:              longZH,
	}); err != nil {
		t.Fatalf("Capture: %v", err)
	}
	res, err := store.Query("telegram", "", "chat-utf8", Query{Kind: "messages", Limit: 10})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(res.Messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(res.Messages))
	}
	got := res.Messages[0].Text
	if !utf8.ValidString(got) {
		t.Fatalf("truncated text is not valid UTF-8")
	}
	if rc := utf8.RuneCountInString(got); rc != maxMessageChars {
		t.Fatalf("rune count = %d, want %d", rc, maxMessageChars)
	}

	// Insert an overlong UTF-8 message directly to verify Query truncation too.
	if _, err := store.db.Exec(
		`INSERT INTO messages (group_id, platform_message_id, sent_at, received_at, type, text) VALUES (?, ?, ?, ?, ?, ?)`,
		groupIDFor("telegram", "", "chat-utf8"),
		"zh-2",
		time.Now().Unix(),
		time.Now().Unix(),
		"text",
		longZH,
	); err != nil {
		t.Fatalf("direct insert: %v", err)
	}
	res, err = store.Query("telegram", "", "chat-utf8", Query{Kind: "messages", Limit: 10})
	if err != nil {
		t.Fatalf("Query 2: %v", err)
	}
	var found bool
	for _, m := range res.Messages {
		if m.MessageID == "zh-2" {
			found = true
			if !m.TextTruncated {
				t.Fatal("expected TextTruncated=true for overlong DB row")
			}
			if !utf8.ValidString(m.Text) {
				t.Fatal("Query truncated text is not valid UTF-8")
			}
			if rc := utf8.RuneCountInString(m.Text); rc != maxMessageChars {
				t.Fatalf("Query rune count = %d, want %d", rc, maxMessageChars)
			}
		}
	}
	if !found {
		t.Fatal("did not find zh-2 in query result")
	}
}
