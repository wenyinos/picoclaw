package media

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCleanExpiredImageOrphans(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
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
		if err := os.WriteFile(path, []byte("image"), 0o600); err != nil {
			t.Fatalf("WriteFile(%s): %v", name, err)
		}
		mod := now.Add(-age)
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatalf("Chtimes(%s): %v", name, err)
		}
		return path
	}

	oldOrphan := write(ImageCachePrefix+"old.png", 31*time.Minute)
	freshOrphan := write(ImageCachePrefix+"fresh.png", 5*time.Minute)
	oldOther := write("user-image.png", 31*time.Minute)
	registered := write(ImageCachePrefix+"registered.png", 31*time.Minute)
	if _, err := store.Store(registered, MediaMeta{Filename: "registered.png"}, "scope"); err != nil {
		t.Fatalf("Store: %v", err)
	}

	removed := store.cleanExpiredImageOrphans()
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	for _, path := range []string{freshOrphan, oldOther, registered} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("file %s should remain: %v", path, err)
		}
	}
	if _, err := os.Stat(oldOrphan); !os.IsNotExist(err) {
		t.Fatalf("old orphan should be deleted, stat err = %v", err)
	}
}
