package media

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/logger"
)

// ImageCachePrefix marks downloaded images owned by the send_image tool.
// Files with this prefix are safe for the media cleaner to remove once they
// expire; user-provided files keep their original names.
const ImageCachePrefix = "send-image-"

// TTSCacheCleanupResult reports a manual TTS cache cleanup.
type TTSCacheCleanupResult struct {
	RemovedFiles int
	FreedBytes   int64
}

func isTTSCacheFile(name string) bool {
	if !strings.HasPrefix(name, "tts-") {
		return false
	}
	// The TTS pipeline only produces MP3 now. SILK outbound support was
	// removed; never clean or claim .silk files (or other extensions).
	return strings.ToLower(filepath.Ext(name)) == ".mp3"
}

func isImageCacheFile(name string) bool {
	if !strings.HasPrefix(name, ImageCachePrefix) {
		return false
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp":
		return true
	default:
		return false
	}
}

// CleanupTTSCache removes cached TTS MP3 files older than minAge. It only
// touches regular files directly under dir whose names match tts-*.mp3, never
// directories, symlinks, .silk files or unrelated media. Files newer than
// minAge are kept so an in-flight synthesis is not deleted.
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
		if !isTTSCacheFile(name) {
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
