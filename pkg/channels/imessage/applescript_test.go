package imessage

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
)

func TestStateRoundTripAndPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "imessage-state.json")

	if _, found, err := loadState(path); err != nil {
		t.Fatalf("loadState(missing) error = %v", err)
	} else if found {
		t.Fatal("loadState(missing) found = true, want false")
	}

	if err := saveState(path, 1234); err != nil {
		t.Fatalf("saveState() error = %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat state file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("state file mode = %#o, want 0600", perm)
	}

	state, found, err := loadState(path)
	if err != nil {
		t.Fatalf("loadState() error = %v", err)
	}
	if !found || state.LastRowID != 1234 {
		t.Fatalf("loadState() = %+v found=%v, want LastRowID=1234", state, found)
	}

	// Corrupt state is reported, not silently accepted.
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write corrupt state: %v", err)
	}
	if _, found, err := loadState(path); err == nil || found {
		t.Fatalf("loadState(corrupt) = found=%v err=%v, want error", found, err)
	}
}

func TestExtractAttributedBodyText(t *testing.T) {
	raw := []byte("streamtyped\x00NSAttributedString\x00|hello attributed world\x00")
	if got := extractAttributedBodyText(raw); got != "hello attributed world" {
		t.Fatalf("extractAttributedBodyText() = %q, want %q", got, "hello attributed world")
	}

	rawUTF8 := append([]byte{0x00, 0x84, 0x01, 0x2b}, []byte("你好世界")...)
	rawUTF8 = append(rawUTF8, 0x00)
	if got := extractAttributedBodyText(rawUTF8); got != "你好世界" {
		t.Fatalf("extractAttributedBodyText(utf8) = %q, want 你好世界", got)
	}
}

func TestPollOncePublishesNewMessages(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses SQLite temp files only; driver is available, but keep parity")
	}
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "chat.db")

	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open fixture db: %v", err)
	}
	stmts := []string{
		`CREATE TABLE handle (id TEXT)`,
		`CREATE TABLE message (
			text TEXT,
			attributedBody BLOB,
			is_from_me INTEGER NOT NULL DEFAULT 0,
			date INTEGER,
			service TEXT,
			handle_id INTEGER
		)`,
		`INSERT INTO handle (ROWID, id) VALUES (1, '+15551234567')`,
	}
	for _, stmt := range stmts {
		if _, err := rawDB.Exec(stmt); err != nil {
			t.Fatalf("fixture exec %q: %v", stmt, err)
		}
	}

	// chat.db stores nanoseconds since 2001-01-01.
	date := (time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC).Unix() - appleEpochUnix) * int64(time.Second)
	if _, err := rawDB.Exec(
		`INSERT INTO message (ROWID, text, is_from_me, date, service, handle_id)
		 VALUES (7, 'hello chat.db', 0, ?, 'iMessage', 1)`,
		date,
	); err != nil {
		t.Fatalf("insert message: %v", err)
	}
	if _, err := rawDB.Exec(
		`INSERT INTO message (ROWID, text, is_from_me, date, service, handle_id)
		 VALUES (8, 'from me', 1, ?, 'iMessage', 1)`,
		date,
	); err != nil {
		t.Fatalf("insert outbound message: %v", err)
	}
	if _, err := rawDB.Exec(
		`INSERT INTO message (ROWID, text, is_from_me, date, service, handle_id)
		 VALUES (9, 'via sms', 0, ?, 'SMS', 1)`,
		date,
	); err != nil {
		t.Fatalf("insert sms message: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close fixture db: %v", err)
	}

	ch, messageBus := newTestChannel(t, &config.IMessageSettings{
		Service:      "iMessage",
		DatabasePath: dbPath,
	})
	ch.statePath = filepath.Join(dir, stateFileName)
	if err := saveState(ch.statePath, 0); err != nil {
		t.Fatalf("saveState(): %v", err)
	}
	receiver, err := openChatDB(dbPath)
	if err != nil {
		t.Fatalf("openChatDB() error = %v", err)
	}
	defer receiver.Close()
	ch.receiver = receiver
	ch.ctx = context.Background()

	ch.pollOnce()

	select {
	case msg := <-messageBus.InboundChan():
		if msg.Context.ChatID != "+15551234567" {
			t.Errorf("ChatID = %q", msg.Context.ChatID)
		}
		if msg.Context.SenderID != "+15551234567" {
			t.Errorf("SenderID = %q", msg.Context.SenderID)
		}
		if msg.Context.ChatType != "direct" {
			t.Errorf("ChatType = %q, want direct", msg.Context.ChatType)
		}
		if msg.Context.MessageID != "imsg-7" {
			t.Errorf("MessageID = %q, want imsg-7", msg.Context.MessageID)
		}
		if msg.Content != "hello chat.db" {
			t.Errorf("Content = %q, want hello chat.db", msg.Content)
		}
		if !strings.HasPrefix(msg.Context.Raw["date"], "2024-01-02T03:04:05") {
			t.Errorf("Raw[date] = %q, want 2024-01-02T03:04:05 prefix", msg.Context.Raw["date"])
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for chat.db inbound message")
	}

	// is_from_me=1 and service=SMS rows must not be published, but the
	// position must advance past them.
	select {
	case msg := <-messageBus.InboundChan():
		t.Fatalf("unexpected second inbound message: %#v", msg)
	case <-time.After(200 * time.Millisecond):
	}

	state, found, err := loadState(ch.statePath)
	if err != nil {
		t.Fatalf("loadState() error = %v", err)
	}
	if !found || state.LastRowID != 9 {
		t.Fatalf("state = %+v found=%v, want LastRowID=9", state, found)
	}
}

func TestLoadStateMissingIsNotAnError(t *testing.T) {
	_, found, err := loadState(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil || found {
		t.Fatalf("loadState() = found=%v err=%v, want false/nil", found, err)
	}
}

func TestSaveStateIsValidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := saveState(path, 99); err != nil {
		t.Fatalf("saveState() error = %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	var parsed imessageState
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("state is not valid JSON: %v", err)
	}
	if parsed.LastRowID != 99 {
		t.Fatalf("LastRowID = %d, want 99", parsed.LastRowID)
	}
}
