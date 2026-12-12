package wecomapp

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/media"
)

// defaultMaxAttachmentBytes caps outbound media when the settings do not
// specify a limit. WeCom temporary file media is limited to 20 MiB.
const defaultMaxAttachmentBytes = 20 << 20

func sanitizeFilename(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "." || name == string(filepath.Separator) || name == "" {
		return ""
	}
	return name
}

func normalizeContentType(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if idx := strings.Index(value, ";"); idx >= 0 {
		value = strings.TrimSpace(value[:idx])
	}
	return value
}

func isGenericContentType(value string) bool {
	switch normalizeContentType(value) {
	case "", "application/octet-stream", "binary/octet-stream", "application/unknown", "application/binary":
		return true
	default:
		return false
	}
}

func detectLocalContentType(path, hint string) string {
	if contentType := normalizeContentType(hint); !isGenericContentType(contentType) {
		return contentType
	}
	if ext := strings.ToLower(filepath.Ext(path)); ext != "" {
		if byExt := normalizeContentType(mime.TypeByExtension(ext)); byExt != "" {
			return byExt
		}
	}
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	buf := make([]byte, 512)
	n, err := file.Read(buf)
	if err != nil && err != io.EOF {
		return ""
	}
	if n == 0 {
		return ""
	}
	return normalizeContentType(http.DetectContentType(buf[:n]))
}

func mediaExt(msgType, contentType string) string {
	switch normalizeContentType(contentType) {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "audio/amr", "audio/amr-wb":
		return ".amr"
	case "audio/mpeg":
		return ".mp3"
	case "video/mp4":
		return ".mp4"
	}
	switch strings.ToLower(strings.TrimSpace(msgType)) {
	case "image":
		return ".jpg"
	case "voice":
		return ".amr"
	case "video":
		return ".mp4"
	default:
		return ".bin"
	}
}

func writeTempFile(prefix, filename string, data []byte) (string, error) {
	dir := filepath.Join(os.TempDir(), "picoclaw_media")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("mkdir media dir: %w", err)
	}
	ext := strings.ToLower(filepath.Ext(filename))
	file, err := os.CreateTemp(dir, prefix+"-*"+ext)
	if err != nil {
		return "", fmt.Errorf("create temp file: %w", err)
	}
	path := file.Name()
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("write temp file: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("close temp file: %w", err)
	}
	return path, nil
}

// storeInboundMedia downloads a media_id and registers it with the media
// store. The caller receives a media:// ref for the inbound message.
func (c *WeComAppChannel) storeInboundMedia(
	ctx context.Context,
	scope, messageID, mediaID, msgType string,
) (string, error) {
	store := c.GetMediaStore()
	if store == nil {
		return "", fmt.Errorf("no media store available")
	}

	data, contentType, filename, err := c.api.downloadMedia(ctx, mediaID)
	if err != nil {
		return "", err
	}
	if len(data) == 0 {
		return "", fmt.Errorf("downloaded media is empty")
	}
	if filename == "" {
		filename = "wecom-app-" + messageID
	}
	if filepath.Ext(filename) == "" {
		filename += mediaExt(msgType, contentType)
	}

	tmpPath, err := writeTempFile("wecom-app-inbound", filename, data)
	if err != nil {
		return "", err
	}
	if contentType == "" {
		contentType = detectLocalContentType(tmpPath, "")
	}
	ref, err := store.Store(tmpPath, media.MediaMeta{
		Filename:      filename,
		ContentType:   contentType,
		Source:        "wecom_app",
		CleanupPolicy: media.CleanupPolicyDeleteOnCleanup,
	}, scope)
	if err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return ref, nil
}

// resolveOutboundPart turns a MediaPart ref into a local file. The returned
// cleanup function removes any temporary download.
func (c *WeComAppChannel) resolveOutboundPart(
	ctx context.Context,
	part bus.MediaPart,
) (localPath, filename, contentType string, cleanup func(), err error) {
	cleanup = func() {}
	filename = sanitizeFilename(part.Filename)
	contentType = normalizeContentType(part.ContentType)
	ref := strings.TrimSpace(part.Ref)

	switch {
	case ref == "":
		return "", filename, contentType, cleanup, nil

	case strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://"):
		path, name, ct, dlErr := c.downloadToTemp(ctx, ref, filename)
		if dlErr != nil {
			return "", "", "", cleanup, dlErr
		}
		return path, name, ct, func() { _ = os.Remove(path) }, nil

	case strings.HasPrefix(ref, "media://"):
		store := c.GetMediaStore()
		if store == nil {
			return "", "", "", cleanup, fmt.Errorf("no media store available")
		}
		path, meta, resolveErr := store.ResolveWithMeta(ref)
		if resolveErr != nil {
			return "", "", "", cleanup, resolveErr
		}
		if filename == "" {
			filename = sanitizeFilename(meta.Filename)
		}
		if contentType == "" {
			contentType = normalizeContentType(meta.ContentType)
		}
		if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
			tmpPath, name, ct, dlErr := c.downloadToTemp(ctx, path, filename)
			if dlErr != nil {
				return "", "", "", cleanup, dlErr
			}
			return tmpPath, name, ct, func() { _ = os.Remove(tmpPath) }, nil
		}
		if _, statErr := os.Stat(path); statErr != nil {
			return "", "", "", cleanup, statErr
		}
		if filename == "" {
			filename = sanitizeFilename(filepath.Base(path))
		}
		if contentType == "" {
			contentType = detectLocalContentType(path, "")
		}
		return path, filename, contentType, cleanup, nil

	case strings.HasPrefix(ref, "file://"):
		parsed, parseErr := url.Parse(ref)
		if parseErr != nil {
			return "", "", "", cleanup, parseErr
		}
		path := parsed.Path
		if _, statErr := os.Stat(path); statErr != nil {
			return "", "", "", cleanup, statErr
		}
		if filename == "" {
			filename = sanitizeFilename(filepath.Base(path))
		}
		if contentType == "" {
			contentType = detectLocalContentType(path, "")
		}
		return path, filename, contentType, cleanup, nil

	default:
		if _, statErr := os.Stat(ref); statErr != nil {
			return "", "", "", cleanup, statErr
		}
		if filename == "" {
			filename = sanitizeFilename(filepath.Base(ref))
		}
		if contentType == "" {
			contentType = detectLocalContentType(ref, "")
		}
		return ref, filename, contentType, cleanup, nil
	}
}

func (c *WeComAppChannel) downloadToTemp(
	ctx context.Context,
	resourceURL, fallbackName string,
) (string, string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, resourceURL, nil)
	if err != nil {
		return "", "", "", fmt.Errorf("build download request: %w", err)
	}
	resp, err := c.api.client.Do(req)
	if err != nil {
		return "", "", "", fmt.Errorf("download media: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", "", fmt.Errorf("download media returned HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", "", fmt.Errorf("read downloaded media: %w", err)
	}

	filename := sanitizeFilename(fallbackName)
	if disposition := resp.Header.Get("Content-Disposition"); disposition != "" {
		if _, params, parseErr := mime.ParseMediaType(disposition); parseErr == nil {
			if name := sanitizeFilename(params["filename"]); name != "" {
				filename = name
			}
		}
	}
	if filename == "" {
		filename = "media"
	}
	contentType := detectLocalContentType("", resp.Header.Get("Content-Type"))
	if contentType == "" {
		contentType = normalizeContentType(http.DetectContentType(data))
	}
	if filepath.Ext(filename) == "" {
		if exts, extErr := mime.ExtensionsByType(contentType); extErr == nil && len(exts) > 0 {
			filename += exts[0]
		}
	}

	path, err := writeTempFile("wecom-app-outbound", filename, data)
	if err != nil {
		return "", "", "", err
	}
	return path, filename, contentType, nil
}

func uploadKindForPart(part bus.MediaPart, filename, contentType string) string {
	switch strings.ToLower(strings.TrimSpace(part.Type)) {
	case "image":
		return "image"
	case "audio", "voice":
		return "voice"
	case "video":
		return "video"
	case "file":
		return "file"
	}

	switch {
	case strings.HasPrefix(contentType, "image/"):
		return "image"
	case strings.HasPrefix(contentType, "audio/"):
		return "voice"
	case strings.HasPrefix(contentType, "video/"):
		return "video"
	default:
		_ = filename
		return "file"
	}
}

func (c *WeComAppChannel) maxAttachmentBytes() int64 {
	limit := c.config.MaxAttachmentBytes
	if limit <= 0 {
		return defaultMaxAttachmentBytes
	}
	return limit
}

var _ channels.MediaSender = (*WeComAppChannel)(nil)
