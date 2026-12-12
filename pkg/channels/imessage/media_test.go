package imessage

import (
	"context"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
)

type fakeMediaStore struct {
	path string
	meta media.MediaMeta
}

func (f *fakeMediaStore) Store(localPath string, meta media.MediaMeta, _ string) (string, error) {
	f.path = localPath
	f.meta = meta
	return "media://test", nil
}

func (f *fakeMediaStore) Resolve(ref string) (string, error) {
	return f.path, nil
}

func (f *fakeMediaStore) ResolveWithMeta(ref string) (string, media.MediaMeta, error) {
	return f.path, f.meta, nil
}

func (f *fakeMediaStore) ReleaseAll(scope string) error { return nil }

func TestBuildAppleScriptFileEscapesPath(t *testing.T) {
	script := buildAppleScriptFile(`+1555"12`, `/tmp/a"b\c.jpg`, "iMessage")
	if !strings.Contains(script, `POSIX file "/tmp/a\"b\\c.jpg"`) {
		t.Fatalf("script = %s", script)
	}
	if !strings.Contains(script, `buddy "+1555\"12"`) {
		t.Fatalf("script = %s", script)
	}
}

func TestSendMediaAppleScript(t *testing.T) {
	ch, _ := newTestChannel(t, &config.IMessageSettings{Service: "iMessage"})
	ch.mode = modeAppleScript
	ch.SetRunning(true)
	path := filepath.Join(t.TempDir(), "photo.jpg")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := &fakeMediaStore{path: path, meta: media.MediaMeta{Filename: "photo.jpg", ContentType: "image/jpeg"}}
	ch.SetMediaStore(store)

	var script string
	ch.execCmd = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		if name == "osascript" && len(args) == 2 && args[0] == "-e" {
			script = args[1]
		}
		return exec.CommandContext(ctx, "true")
	}

	ids, err := ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		ChatID: "+15551234567",
		Parts:  []bus.MediaPart{{Type: "image", Ref: "media://test"}},
	})
	if err != nil {
		t.Fatalf("SendMedia: %v", err)
	}
	if len(ids) != 1 || ids[0] != "media://test" {
		t.Fatalf("ids = %v", ids)
	}
	if !strings.Contains(script, `POSIX file "`+path+`"`) {
		t.Fatalf("script = %s", script)
	}
}

func TestAttachmentRefsFromChatDB(t *testing.T) {
	ch, _ := newTestChannel(t, &config.IMessageSettings{})
	store := &fakeMediaStore{}
	ch.SetMediaStore(store)

	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		CREATE TABLE message_attachment_join (message_id INTEGER, attachment_id INTEGER);
		CREATE TABLE attachment (ROWID INTEGER PRIMARY KEY, filename TEXT, mime_type TEXT, transfer_name TEXT);
	`); err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(dir, "IMG_0001.jpeg")
	if err := os.WriteFile(filePath, []byte("img"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO attachment (ROWID, filename, mime_type, transfer_name) VALUES (1, ?, 'image/jpeg', 'IMG_0001.jpeg')`,
		filePath,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO message_attachment_join (message_id, attachment_id) VALUES (42, 1)`); err != nil {
		t.Fatal(err)
	}
	ch.receiver = &chatDBPoller{db: db}

	refs := ch.attachmentRefs(context.Background(), 42)
	if len(refs) != 1 || refs[0] != "media://test" {
		t.Fatalf("refs = %v", refs)
	}
	if store.path != filePath || store.meta.ContentType != "image/jpeg" {
		t.Fatalf("stored = %#v", store)
	}
}
