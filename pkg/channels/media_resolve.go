package channels

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/media"
	"github.com/sipeed/picoclaw/pkg/utils"
)

// SanitizeOutboundFilename normalizes a candidate media filename using
// utils.SanitizeFilename and returns "" for empty or root-only values.
func SanitizeOutboundFilename(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return ""
	}
	sanitized := utils.SanitizeFilename(trimmed)
	if sanitized == "" || sanitized == "." || sanitized == "/" || sanitized == string(filepath.Separator) {
		return ""
	}
	return sanitized
}

// OutboundMediaResolveOptions customizes ResolveOutboundMediaPart for each
// channel adapter while preserving shared scheme and SSRF guardrails.
type OutboundMediaResolveOptions struct {
	GetMediaStore        func() media.MediaStore
	AllowEmptyRef        bool
	StatLocal            bool
	TrimRef              bool
	NormalizeContentType func(string) string
	DetectContentType    func(path, hint string) string
	SanitizeFilename     func(string) string
	Download             func(ctx context.Context, rawURL, fallbackName string) (localPath, filename, contentType string, err error)
}

// ResolveOutboundMediaPart resolves a bus.MediaPart reference into a local file
// path, sanitized filename, content type, and cleanup function.
//
// Only media:// and http(s):// references are accepted (plus empty refs when
// AllowEmptyRef is true). file:// URLs and bare local paths are rejected, and
// remote HTTP(S) URLs are validated with utils.ValidateSafeHTTPURL before
// invoking Download.
func ResolveOutboundMediaPart(
	ctx context.Context,
	part bus.MediaPart,
	opts OutboundMediaResolveOptions,
) (string, string, string, func(), error) {
	cleanup := func() {}
	sanitize := opts.SanitizeFilename
	if sanitize == nil {
		sanitize = SanitizeOutboundFilename
	}
	normalizeCT := opts.NormalizeContentType
	if normalizeCT == nil {
		normalizeCT = strings.TrimSpace
	}

	filename := sanitize(part.Filename)
	contentType := normalizeCT(part.ContentType)
	ref := part.Ref
	if opts.TrimRef {
		ref = strings.TrimSpace(ref)
	}

	downloadRemote := func(rawURL string) (string, string, string, func(), error) {
		if opts.Download == nil {
			return "", "", "", cleanup, fmt.Errorf("remote media download not configured")
		}
		if err := utils.ValidateSafeHTTPURL(rawURL, nil, nil); err != nil {
			return "", "", "", cleanup, err
		}
		localPath, name, ct, err := opts.Download(ctx, rawURL, filename)
		if err != nil {
			return "", "", "", cleanup, err
		}
		return localPath, name, ct, func() { _ = os.Remove(localPath) }, nil
	}

	switch {
	case opts.AllowEmptyRef && ref == "":
		return "", filename, contentType, cleanup, nil

	case strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://"):
		return downloadRemote(ref)

	case strings.HasPrefix(ref, "media://"):
		var store media.MediaStore
		if opts.GetMediaStore != nil {
			store = opts.GetMediaStore()
		}
		if store == nil {
			return "", "", "", cleanup, fmt.Errorf("no media store available")
		}
		localPath, meta, err := store.ResolveWithMeta(ref)
		if err != nil {
			return "", "", "", cleanup, err
		}
		if filename == "" {
			filename = sanitize(meta.Filename)
		}
		if contentType == "" {
			contentType = normalizeCT(meta.ContentType)
		}
		if strings.HasPrefix(localPath, "http://") || strings.HasPrefix(localPath, "https://") {
			return downloadRemote(localPath)
		}
		if opts.StatLocal {
			if _, err := os.Stat(localPath); err != nil {
				return "", "", "", cleanup, err
			}
		}
		if filename == "" {
			filename = sanitize(filepath.Base(localPath))
		}
		if contentType == "" && opts.DetectContentType != nil {
			contentType = opts.DetectContentType(localPath, "")
		}
		return localPath, filename, contentType, cleanup, nil

	default:
		return "", "", "", cleanup, fmt.Errorf("unsupported outbound media ref: only media:// or http(s):// allowed")
	}
}
