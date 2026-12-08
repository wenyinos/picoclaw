package integrationtools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/utils"
)

const (
	zhihuTimestampHeader = "X-Request-Timestamp"
	zhihuIdempotencyKey  = "Idempotency-Key"

	zhihuMaxUploadBytes        = 100 << 20
	zhihuMaxPDFBytes           = 50 << 20
	zhihuMaxPDFTextRunes       = 40000
	zhihuFullPDFTextRunes      = 200000
	zhihuKnowledgeSnippetRunes = 800
	zhihuTaskPollInterval      = 3 * time.Second
	zhihuPDFPollWait           = 150 * time.Second
	zhihuPPTPollWait           = 180 * time.Second
)

var zhihuKnowledgeExtensions = map[string]bool{
	".pdf": true, ".md": true, ".txt": true, ".ppt": true, ".pptx": true,
	".xlsx": true, ".xls": true, ".docx": true, ".doc": true,
	".webp": true, ".png": true, ".jpg": true, ".jpeg": true,
	".mobi": true, ".epub": true, ".csv": true, ".azw3": true,
}

type zhihuEnvelope struct {
	Code    int             `json:"Code"`
	Message string          `json:"Message"`
	Data    json.RawMessage `json:"Data"`
}

type zhihuAPIClient struct {
	baseURL string
	secret  string
	client  *http.Client
	timeout time.Duration
}

func newZhihuAPIClient(baseURL, secret, proxy string) (*zhihuAPIClient, error) {
	client, err := utils.CreateSafeHTTPClient(utils.SafeHTTPClientOptions{
		ProxyURL:     proxy,
		Timeout:      60 * time.Second,
		MaxRedirects: 5,
	})
	if err != nil {
		return nil, fmt.Errorf("zhihu api: create HTTP client: %w", err)
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = "https://developer.zhihu.com"
	}
	return &zhihuAPIClient{
		baseURL: baseURL,
		secret:  strings.TrimSpace(secret),
		client:  client,
		timeout: 60 * time.Second,
	}, nil
}

func (c *zhihuAPIClient) requireSecret() error {
	if c == nil || strings.TrimSpace(c.secret) == "" {
		return errors.New("Zhihu Access Secret is not configured; set tools.web.zhihu_search.access_secret in .security.yml")
	}
	return nil
}

func (c *zhihuAPIClient) doJSON(
	ctx context.Context,
	op, method, path string,
	query url.Values,
	body any,
	out any,
) error {
	return c.doJSONWithHeaders(ctx, op, method, path, query, body, nil, out)
}

func (c *zhihuAPIClient) doJSONWithHeaders(
	ctx context.Context,
	op, method, path string,
	query url.Values,
	body any,
	headers map[string]string,
	out any,
) error {
	if err := c.requireSecret(); err != nil {
		return err
	}
	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("zhihu %s: encode request: %w", op, err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return fmt.Errorf("zhihu %s: create request: %w", op, err)
	}
	c.setAuthHeaders(req)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	return c.execute(op, req, out)
}

func (c *zhihuAPIClient) doMultipart(
	ctx context.Context,
	op, path string,
	fields map[string]string,
	fileField, filePath string,
	out any,
) error {
	if err := c.requireSecret(); err != nil {
		return err
	}
	file, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("zhihu %s: open file: %w", op, err)
	}
	defer file.Close()

	pr, pw := io.Pipe()
	writer := multipart.NewWriter(pw)
	contentType := writer.FormDataContentType()
	go func() {
		defer pw.Close()
		for key, value := range fields {
			if strings.TrimSpace(value) == "" {
				continue
			}
			_ = writer.WriteField(key, value)
		}
		part, err := writer.CreateFormFile(fileField, filepath.Base(filePath))
		if err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		if _, err := io.Copy(part, file); err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		_ = writer.Close()
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, pr)
	if err != nil {
		_ = pr.Close()
		return fmt.Errorf("zhihu %s: create request: %w", op, err)
	}
	c.setAuthHeaders(req)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	return c.execute(op, req, out)
}

func (c *zhihuAPIClient) execute(op string, req *http.Request, out any) error {
	client := c.client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("zhihu %s: request failed: %w", op, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return fmt.Errorf("zhihu %s: read response: %w", op, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("zhihu %s: HTTP %d: %s", op, resp.StatusCode, truncateRunes(string(body), 400))
	}
	var env zhihuEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return fmt.Errorf("zhihu %s: decode response: %w", op, err)
	}
	if env.Code != 0 {
		return fmt.Errorf("zhihu %s failed: %s (code %d)", op, strings.TrimSpace(env.Message), env.Code)
	}
	if out != nil && len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("zhihu %s: decode data: %w", op, err)
		}
	}
	return nil
}

// doOpenAIJSON calls OpenAI-shaped Zhihu endpoints (Zhida). These do not use
// the Code/Message/Data envelope; failures carry an OpenAI-style error object.
func (c *zhihuAPIClient) doOpenAIJSON(
	ctx context.Context,
	op, path string,
	body any,
	out any,
) error {
	if err := c.requireSecret(); err != nil {
		return err
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("zhihu %s: encode request: %w", op, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("zhihu %s: create request: %w", op, err)
	}
	c.setAuthHeaders(req)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	client := c.client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("zhihu %s: request failed: %w", op, err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("zhihu %s: read response: %w", op, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var apiErr struct {
			Error struct {
				Message string `json:"message"`
				Type    string `json:"type"`
				Code    string `json:"code"`
			} `json:"error"`
		}
		if json.Unmarshal(payload, &apiErr) == nil && strings.TrimSpace(apiErr.Error.Message) != "" {
			return fmt.Errorf("zhihu %s failed: %s (%s/%s)", op,
				apiErr.Error.Message, apiErr.Error.Type, apiErr.Error.Code)
		}
		return fmt.Errorf("zhihu %s: HTTP %d: %s", op, resp.StatusCode, truncateRunes(string(payload), 400))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(payload, out); err != nil {
		return fmt.Errorf("zhihu %s: decode response: %w", op, err)
	}
	return nil
}

func (c *zhihuAPIClient) setAuthHeaders(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+c.secret)
	req.Header.Set(zhihuTimestampHeader, fmt.Sprintf("%d", time.Now().Unix()))
	req.Header.Set("User-Agent", "PicoClaw-Zhihu/1.0")
}

func (c *zhihuAPIClient) download(
	ctx context.Context,
	rawURL, dir, prefix string,
	maxBytes int64,
) (string, error) {
	if maxBytes <= 0 {
		maxBytes = zhihuMaxUploadBytes
	}
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("zhihu download: invalid URL")
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && isLoopbackHost(parsed.Hostname())) {
		return "", fmt.Errorf("zhihu download: only HTTPS URLs are allowed")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("zhihu download: create media dir: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return "", fmt.Errorf("zhihu download: create request: %w", err)
	}
	req.Header.Set("User-Agent", "PicoClaw-Zhihu/1.0")
	client := c.client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("zhihu download: request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("zhihu download: HTTP %d", resp.StatusCode)
	}

	tmp, err := os.CreateTemp(dir, prefix+"-*.part")
	if err != nil {
		return "", fmt.Errorf("zhihu download: create temp: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	written, err := io.Copy(tmp, io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		cleanup()
		return "", fmt.Errorf("zhihu download: copy body: %w", err)
	}
	if written > maxBytes {
		cleanup()
		return "", fmt.Errorf("zhihu download: file exceeds %d bytes", maxBytes)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return "", fmt.Errorf("zhihu download: close temp: %w", err)
	}
	finalPath := filepath.Join(dir, fmt.Sprintf("%s-%d%s", prefix, time.Now().UnixNano(), filepath.Ext(parsed.Path)))
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("zhihu download: rename temp: %w", err)
	}
	_ = os.Chmod(finalPath, 0o600)
	return finalPath, nil
}

func resolveZhihuWorkspaceFile(workspace, raw string, maxBytes int64) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("file_path is required")
	}
	if strings.ContainsRune(raw, 0) || filepath.IsAbs(raw) || strings.HasPrefix(raw, "~") {
		return "", errors.New("file_path must be a workspace-relative path")
	}
	clean := filepath.Clean(raw)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("file_path escapes the workspace")
	}
	root, err := filepath.Abs(workspace)
	if err != nil {
		return "", fmt.Errorf("resolve workspace: %w", err)
	}
	if resolvedRoot, err := filepath.EvalSymlinks(root); err == nil {
		root = resolvedRoot
	}
	joined := filepath.Join(root, clean)
	resolved, err := filepath.EvalSymlinks(joined)
	if err != nil {
		return "", fmt.Errorf("resolve file: %w", err)
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("file_path escapes the workspace")
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("stat file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("file_path must point to a regular file")
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		return "", fmt.Errorf("file exceeds %d bytes", maxBytes)
	}
	return resolved, nil
}

func zhihuRequirePrivate(ctx context.Context) error {
	return requirePrivateChat(ctx)
}

func zhihuIdempotency(prefix string, payload any) string {
	raw, _ := json.Marshal(payload)
	sum := sha256.Sum256(append([]byte(prefix+":"), raw...))
	return prefix + "-" + hex.EncodeToString(sum[:])[:32]
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if max > 0 && len(runes) > max {
		return string(runes[:max]) + "…"
	}
	return s
}
