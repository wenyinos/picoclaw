package fstools

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/utils"
)

const (
	defaultDownloadMaxBytes = 20 << 20
	downloadTimeout         = 60 * time.Second
)

var reUnsafeDownloadName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

type DownloadFileTool struct {
	workspace    string
	restrict     bool
	patterns     []*regexp.Regexp
	maxSize      int64
	client       *http.Client
	allowPrivate bool
}

func NewDownloadFileTool(
	workspace string,
	restrict bool,
	maxSize int,
	proxy string,
	allowPaths ...[]*regexp.Regexp,
) (*DownloadFileTool, error) {
	if maxSize <= 0 {
		maxSize = defaultDownloadMaxBytes
	}
	client, err := utils.CreateSafeHTTPClient(utils.SafeHTTPClientOptions{
		ProxyURL:     proxy,
		Timeout:      downloadTimeout,
		MaxRedirects: 5,
	})
	if err != nil {
		return nil, fmt.Errorf("download_file: create HTTP client: %w", err)
	}
	var patterns []*regexp.Regexp
	if len(allowPaths) > 0 {
		patterns = allowPaths[0]
	}
	return &DownloadFileTool{
		workspace: workspace,
		restrict:  restrict,
		patterns:  patterns,
		maxSize:   int64(maxSize),
		client:    client,
	}, nil
}

func (t *DownloadFileTool) Name() string { return "download_file" }

func (t *DownloadFileTool) Description() string {
	return "Download a public http(s) URL into the workspace. Saves the response to the requested path or downloads/<filename>, enforces the signed size limit and SSRF protections, and returns the saved path. Use send_file to send it to the user afterwards."
}

func (t *DownloadFileTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"url": map[string]any{
				"type":        "string",
				"description": "Public http(s) URL to download.",
			},
			"path": map[string]any{
				"type":        "string",
				"description": "Optional destination path relative to the workspace. A trailing slash or existing directory appends the downloaded filename. Defaults to downloads/<filename>.",
			},
			"filename": map[string]any{
				"type":        "string",
				"description": "Optional filename override when path is a directory or omitted.",
			},
			"overwrite": map[string]any{
				"type":        "boolean",
				"description": "Allow replacing an existing destination file. Defaults to false.",
			},
		},
		"required": []string{"url"},
	}
}

func (t *DownloadFileTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	if strings.TrimSpace(t.workspace) == "" {
		return ErrorResult("workspace is not defined")
	}
	rawURL := strings.TrimSpace(stringArg(args, "url"))
	if rawURL == "" {
		return ErrorResult("url is required")
	}
	if !t.allowPrivate {
		if err := utils.ValidateSafeHTTPURL(rawURL, nil, nil); err != nil {
			return ErrorResult(err.Error())
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return ErrorResult(fmt.Sprintf("create download request: %v", err))
	}
	req.Header.Set("User-Agent", userAgentForDownload)
	utils.AllowConfiguredProxyFirstHop(req, t.client.Transport)

	resp, err := t.client.Do(req)
	if err != nil {
		return ErrorResult(fmt.Sprintf("download failed: %v", err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ErrorResult(fmt.Sprintf("download returned status %d", resp.StatusCode))
	}
	if resp.ContentLength > t.maxSize {
		return ErrorResult(fmt.Sprintf("download exceeds %d bytes", t.maxSize))
	}

	filename := strings.TrimSpace(stringArg(args, "filename"))
	if filename == "" {
		filename = downloadFilenameFromHeaders(resp.Header.Get("Content-Disposition"))
	}
	if filename == "" {
		if parsed, parseErr := url.Parse(rawURL); parseErr == nil {
			filename = filepath.Base(parsed.Path)
		}
	}
	filename = sanitizeDownloadFilename(filename)

	destArg := strings.TrimSpace(stringArg(args, "path"))
	dest, err := t.resolveDestination(destArg, filename)
	if err != nil {
		return ErrorResult(err.Error())
	}
	if isProtectedMemoryDBPath(dest) {
		return ErrorResult(protectedMemoryDBError(dest).Error())
	}
	overwrite := boolArg(args, "overwrite")
	if !overwrite {
		if _, statErr := os.Stat(dest); statErr == nil {
			return ErrorResult(fmt.Sprintf("destination already exists: %s (set overwrite=true to replace it)", dest))
		}
	}
	destDir := filepath.Dir(dest)
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return ErrorResult(fmt.Sprintf("create download directory: %v", err))
	}

	tmp, err := os.CreateTemp(destDir, ".download-*.tmp")
	if err != nil {
		return ErrorResult(fmt.Sprintf("create temp download file: %v", err))
	}
	tmpPath := tmp.Name()
	removeTmp := true
	defer func() {
		if removeTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	written, err := io.Copy(tmp, io.LimitReader(resp.Body, t.maxSize+1))
	if err != nil {
		_ = tmp.Close()
		return ErrorResult(fmt.Sprintf("read download: %v", err))
	}
	if written > t.maxSize {
		_ = tmp.Close()
		return ErrorResult(fmt.Sprintf("download exceeds %d bytes", t.maxSize))
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return ErrorResult(fmt.Sprintf("chmod download: %v", err))
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return ErrorResult(fmt.Sprintf("sync download: %v", err))
	}
	if err := tmp.Close(); err != nil {
		return ErrorResult(fmt.Sprintf("close download: %v", err))
	}
	if !overwrite {
		if err := os.Link(tmpPath, dest); err != nil {
			if os.IsExist(err) {
				return ErrorResult(
					fmt.Sprintf("destination already exists: %s (set overwrite=true to replace it)", dest),
				)
			}
			return ErrorResult(fmt.Sprintf("write download: %v", err))
		}
	} else {
		if err := os.Rename(tmpPath, dest); err != nil {
			return ErrorResult(fmt.Sprintf("write download: %v", err))
		}
		removeTmp = false
	}

	displayPath := dest
	if absWorkspace, absErr := filepath.Abs(t.workspace); absErr == nil {
		if rel, relErr := filepath.Rel(absWorkspace, dest); relErr == nil {
			displayPath = filepath.ToSlash(rel)
		}
	}
	return NewToolResult(fmt.Sprintf(
		"Downloaded %d bytes to %s (content-type: %s)",
		written,
		displayPath,
		strings.TrimSpace(resp.Header.Get("Content-Type")),
	))
}

func (t *DownloadFileTool) resolveDestination(pathArg, filename string) (string, error) {
	if pathArg == "" {
		return validatePathWithAllowPaths(
			filepath.Join("downloads", filename),
			t.workspace,
			t.restrict,
			t.patterns,
		)
	}

	resolved, err := validatePathWithAllowPaths(pathArg, t.workspace, t.restrict, t.patterns)
	if err != nil {
		return "", err
	}
	if strings.HasSuffix(pathArg, "/") || strings.HasSuffix(pathArg, string(filepath.Separator)) {
		return validatePathWithAllowPaths(
			filepath.Join(resolved, filename),
			t.workspace,
			t.restrict,
			t.patterns,
		)
	}
	if info, statErr := os.Stat(resolved); statErr == nil && info.IsDir() {
		return validatePathWithAllowPaths(
			filepath.Join(resolved, filename),
			t.workspace,
			t.restrict,
			t.patterns,
		)
	}
	return resolved, nil
}

func downloadFilenameFromHeaders(contentDisposition string) string {
	if strings.TrimSpace(contentDisposition) == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(contentDisposition)
	if err != nil {
		return ""
	}
	if filename := strings.TrimSpace(params["filename"]); filename != "" {
		return filename
	}
	return strings.TrimSpace(params["filename*"])
}

func sanitizeDownloadFilename(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	name = reUnsafeDownloadName.ReplaceAllString(name, "_")
	name = strings.Trim(name, "._-")
	if name == "" {
		return "download.bin"
	}
	if len(name) > 120 {
		origExt := filepath.Ext(name)
		ext := origExt
		if len(ext) > 20 {
			ext = ext[:20]
		}
		stem := strings.TrimSuffix(name, origExt)
		maxStem := 120 - len(ext)
		if maxStem < 1 {
			maxStem = 1
		}
		if len(stem) > maxStem {
			stem = stem[:maxStem]
		}
		stem = strings.TrimRight(stem, "._-")
		if stem == "" {
			stem = "download"
		}
		name = stem + ext
	}
	return name
}

func boolArg(args map[string]any, key string) bool {
	value, _ := args[key].(bool)
	return value
}

const userAgentForDownload = "Mozilla/5.0 (compatible; picoclaw; +https://github.com/wenyinos/picoclaw)"
