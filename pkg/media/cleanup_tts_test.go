package media

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCleanExpiredTTSOrphans(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	store := NewFileMediaStoreWithCleanup(MediaCleanerConfig{
		Enabled:  true,
		MaxAge:   30 * time.Minute,
		Interval: 5 * time.Minute,
		Dir:      dir,
	})
	store.nowFunc = func() time.Time { return now }

	write := func(name string, age time.Duration) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("audio"), 0o600); err != nil {
			t.Fatalf("WriteFile(%s): %v", name, err)
		}
		mod := now.Add(-age)
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatalf("Chtimes(%s): %v", name, err)
		}
		return path
	}

	oldOrphan := write("tts-old.mp3", 31*time.Minute)
	oldSilk := write("tts-old.silk", 31*time.Minute)
	freshOrphan := write("tts-fresh.mp3", 5*time.Minute)
	oldOther := write("image-old.png", 31*time.Minute)
	registered := write("tts-registered.mp3", 31*time.Minute)
	if _, err := store.Store(registered, MediaMeta{Filename: "tts-registered.mp3"}, "scope"); err != nil {
		t.Fatalf("Store: %v", err)
	}

	symlink := filepath.Join(dir, "tts-link.mp3")
	if err := os.Symlink(oldOrphan, symlink); err != nil {
		t.Logf("symlink skipped: %v", err)
	}

	removed := store.cleanExpiredTTSOrphans()
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	for _, path := range []string{oldSilk, freshOrphan, oldOther, registered} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("file %s should remain: %v", path, err)
		}
	}
	if _, err := os.Stat(oldOrphan); !os.IsNotExist(err) {
		t.Fatalf("old orphan should be deleted, stat err = %v", err)
	}
	if _, err := os.Lstat(symlink); err == nil {
		// A symlink surviving is expected; ensure the cleaner never follows or
		// removes it as a regular file.
		if info, statErr := os.Lstat(symlink); statErr == nil && info.Mode()&os.ModeSymlink == 0 {
			t.Fatal("cleaner replaced or removed the symlink")
		}
	}

	now = now.Add(31 * time.Minute)
	if removed := store.CleanExpired(); removed != 1 {
		t.Fatalf("CleanExpired removed = %d, want registered file removed", removed)
	}
}
