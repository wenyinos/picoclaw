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

// GeneratedImageCachePrefix marks images produced by the generate_image tool
// so they can be cleaned independently from send_image downloads.
const GeneratedImageCachePrefix = "generate-image-"

// TTSCacheCleanupResult reports a manual TTS cache cleanup.
type TTSCacheCleanupResult struct {
	RemovedFiles int
	FreedBytes   int64
}

// ImageCacheCleanupResult reports a manual generated-image cache cleanup.
type ImageCacheCleanupResult struct {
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
	return matchesImageCacheName(name, []string{ImageCachePrefix, GeneratedImageCachePrefix})
}

func isGeneratedImageCacheFile(name string) bool {
	return matchesImageCacheName(name, []string{GeneratedImageCachePrefix})
}

func matchesImageCacheName(name string, prefixes []string) bool {
	matched := false
	for _, prefix := range prefixes {
		if strings.HasPrefix(name, prefix) {
			matched = true
			break
		}
	}
	if !matched {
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
	removed, freed, err := cleanupCacheFiles(dir, minAge, isTTSCacheFile, "manual cache cleanup")
	if err != nil {
		return TTSCacheCleanupResult{}, err
	}
	return TTSCacheCleanupResult{RemovedFiles: removed, FreedBytes: freed}, nil
}

// CleanupGeneratedImageCache removes cached generated images older than
// minAge. It only touches regular files directly under dir whose names match
// generate-image-* with an image extension, never directories, symlinks or
// unrelated media. Files newer than minAge are kept so an in-flight send is
// not deleted.
func CleanupGeneratedImageCache(dir string, minAge time.Duration) (ImageCacheCleanupResult, error) {
	removed, freed, err := cleanupCacheFiles(dir, minAge, isGeneratedImageCacheFile, "manual image cache cleanup")
	if err != nil {
		return ImageCacheCleanupResult{}, err
	}
	return ImageCacheCleanupResult{RemovedFiles: removed, FreedBytes: freed}, nil
}

func cleanupCacheFiles(
	dir string,
	minAge time.Duration,
	match func(string) bool,
	stage string,
) (int, int64, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return 0, 0, nil
	}
	if minAge <= 0 {
		minAge = time.Minute
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, 0, nil
		}
		return 0, 0, err
	}
	cutoff := time.Now().Add(-minAge)
	var removed int
	var freed int64
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		name := entry.Name()
		if !match(name) {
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
			logger.WarnCF("media", stage+": failed to remove file", map[string]any{
				"path":  path,
				"error": err.Error(),
			})
			continue
		}
		removed++
		freed += info.Size()
	}
	return removed, freed, nil
}
