package media

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/logger"
)

// TTSCacheCleanupResult reports a manual TTS cache cleanup.
type TTSCacheCleanupResult struct {
	RemovedFiles int
	FreedBytes   int64
}

// CleanupTTSCache removes cached TTS MP3 files older than minAge. It only
// touches regular files directly under dir whose names match tts-*.mp3, never
// directories, symlinks or unrelated media. Files newer than minAge are kept
// so an in-flight synthesis is not deleted.
func CleanupTTSCache(dir string, minAge time.Duration) (TTSCacheCleanupResult, error) {
	var result TTSCacheCleanupResult
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return result, nil
	}
	if minAge <= 0 {
		minAge = time.Minute
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return result, nil
		}
		return result, err
	}

	cutoff := time.Now().Add(-minAge)
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "tts-") || !strings.HasSuffix(strings.ToLower(name), ".mp3") {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || !info.ModTime().Before(cutoff) {
			continue
		}
		path := filepath.Join(dir, name)
		if err := os.Remove(path); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			logger.WarnCF("media", "manual cache cleanup: failed to remove file", map[string]any{
				"path":  path,
				"error": err.Error(),
			})
			continue
		}
		result.RemovedFiles++
		result.FreedBytes += info.Size()
	}
	return result, nil
}
