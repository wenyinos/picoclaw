package media

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCleanupTTSCacheRemovesOnlyOldTTSFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	oldPath := filepath.Join(dir, "tts-old.mp3")
	if err := os.WriteFile(oldPath, []byte("old-audio"), 0o600); err != nil {
		t.Fatalf("WriteFile old: %v", err)
	}
	oldTime := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(oldPath, oldTime, oldTime); err != nil {
		t.Fatalf("Chtimes old: %v", err)
	}

	oldSilk := filepath.Join(dir, "tts-old.silk")
	if err := os.WriteFile(oldSilk, []byte("old-silk"), 0o600); err != nil {
		t.Fatalf("WriteFile old silk: %v", err)
	}
	if err := os.Chtimes(oldSilk, oldTime, oldTime); err != nil {
		t.Fatalf("Chtimes old silk: %v", err)
	}

	recentPath := filepath.Join(dir, "tts-recent.mp3")
	if err := os.WriteFile(recentPath, []byte("recent-audio"), 0o600); err != nil {
		t.Fatalf("WriteFile recent: %v", err)
	}
	otherPath := filepath.Join(dir, "image.png")
	if err := os.WriteFile(otherPath, []byte("not-audio"), 0o600); err != nil {
		t.Fatalf("WriteFile other: %v", err)
	}
	otherTTS := filepath.Join(dir, "tts-other.wav")
	if err := os.WriteFile(otherTTS, []byte("not-mp3"), 0o600); err != nil {
		t.Fatalf("WriteFile otherTTS: %v", err)
	}
	subdir := filepath.Join(dir, "tts-dir.mp3")
	if err := os.Mkdir(subdir, 0o700); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}

	result, err := CleanupTTSCache(dir, time.Minute)
	if err != nil {
		t.Fatalf("CleanupTTSCache: %v", err)
	}
	if result.RemovedFiles != 2 || result.FreedBytes != int64(len("old-audio")+len("old-silk")) {
		t.Fatalf("result = %+v", result)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("old TTS file still exists: %v", err)
	}
	if _, err := os.Stat(oldSilk); !os.IsNotExist(err) {
		t.Fatalf("old SILK file still exists: %v", err)
	}
	for _, path := range []string{recentPath, otherPath, otherTTS} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("unrelated file %s removed: %v", path, err)
		}
	}
	if info, err := os.Stat(subdir); err != nil || !info.IsDir() {
		t.Fatalf("TTS-named directory removed: %v", err)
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
