package media

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCleanupTTSCacheRemovesOnlyOldTTSMP3Files(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	oldTime := time.Now().Add(-2 * time.Minute)

	writeAged := func(name string, aged bool) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name), 0o600); err != nil {
			t.Fatalf("WriteFile(%s): %v", name, err)
		}
		if aged {
			if err := os.Chtimes(path, oldTime, oldTime); err != nil {
				t.Fatalf("Chtimes(%s): %v", name, err)
			}
		}
		return path
	}

	oldPath := writeAged("tts-old.mp3", true)
	oldSilk := writeAged("tts-old.silk", true)
	freshSilk := writeAged("tts-fresh.silk", false)
	recentPath := writeAged("tts-recent.mp3", false)
	otherPath := writeAged("image.png", true)
	otherTTS := writeAged("tts-other.wav", true)
	subdir := filepath.Join(dir, "tts-dir.mp3")
	if err := os.Mkdir(subdir, 0o700); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	if err := os.Chtimes(subdir, oldTime, oldTime); err != nil {
		t.Fatalf("Chtimes(dir): %v", err)
	}
	symlink := filepath.Join(dir, "tts-link.mp3")
	_ = os.Symlink(oldPath, symlink)
	if _, err := os.Lstat(symlink); err == nil {
		if err := os.Chtimes(symlink, oldTime, oldTime); err != nil {
			// Chtimes follows the symlink; ignore if not supported.
			_ = err
		}
	}

	result, err := CleanupTTSCache(dir, time.Minute)
	if err != nil {
		t.Fatalf("CleanupTTSCache: %v", err)
	}
	if result.RemovedFiles != 1 || result.FreedBytes != int64(len("tts-old.mp3")) {
		t.Fatalf("result = %+v", result)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("old TTS mp3 still exists: %v", err)
	}
	for _, path := range []string{oldSilk, freshSilk, recentPath, otherPath, otherTTS} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("file %s should not be removed: %v", path, err)
		}
	}
	if info, err := os.Stat(subdir); err != nil || !info.IsDir() {
		t.Fatalf("TTS-named directory removed: %v", err)
	}
	if info, err := os.Lstat(symlink); err == nil && info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink was replaced/deleted")
	}
}

func TestCleanupTTSCacheMissingDirectoryIsNoop(t *testing.T) {
	t.Parallel()
	result, err := CleanupTTSCache(filepath.Join(t.TempDir(), "missing"), time.Minute)
	if err != nil {
		t.Fatalf("CleanupTTSCache: %v", err)
	}
	if result.RemovedFiles != 0 || result.FreedBytes != 0 {
		t.Fatalf("result = %+v", result)
	}
}
