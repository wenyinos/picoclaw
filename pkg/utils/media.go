package utils

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/media"
)

var (
	telegramBotPathPattern  = regexp.MustCompile(`(?i)/bot[^/\s?#]+/`)
	telegramBotTokenPattern = regexp.MustCompile(`(?i)\bbot\d+:[^\s/?#&]+`)
	sensitiveQueryPattern   = regexp.MustCompile(`(?i)(corpsecret|appsecret|access_token|token|secret|api_key)=([^&\s"'` + "`" + `]*)`)
)

// SanitizeURLForLog strips credentials, query parameters, fragments, and
// Telegram bot token path segments before writing a URL to logs or errors.
func SanitizeURLForLog(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		sanitized := trimmed
		if idx := strings.IndexAny(sanitized, "?#"); idx >= 0 {
			sanitized = sanitized[:idx]
		}
		sanitized = telegramBotPathPattern.ReplaceAllString(sanitized, "/bot[REDACTED]/")
		sanitized = telegramBotTokenPattern.ReplaceAllString(sanitized, "bot[REDACTED]")
		return Truncate(sanitized, 128)
	}

	parsed.User = nil
	parsed.RawQuery = ""
	parsed.ForceQuery = false
	parsed.Fragment = ""
	parsed.RawFragment = ""

	sanitized := parsed.String()
	sanitized = telegramBotPathPattern.ReplaceAllString(sanitized, "/bot[REDACTED]/")
	sanitized = telegramBotTokenPattern.ReplaceAllString(sanitized, "bot[REDACTED]")
	return sanitized
}

// SanitizeErrorForLog redacts sensitive URLs, query parameters, and Telegram
// bot tokens from errors before logging or returning them across boundaries.
func SanitizeErrorForLog(err error) string {
	if err == nil {
		return ""
	}

	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return fmt.Sprintf(
			"%s %q: %s",
			urlErr.Op,
			SanitizeURLForLog(urlErr.URL),
			SanitizeErrorForLog(urlErr.Err),
		)
	}

	msg := err.Error()
	msg = telegramBotPathPattern.ReplaceAllString(msg, "/bot[REDACTED]/")
	msg = telegramBotTokenPattern.ReplaceAllString(msg, "bot[REDACTED]")
	msg = sensitiveQueryPattern.ReplaceAllString(msg, "$1=[REDACTED]")
	return msg
}

var audioExtensions = []string{".mp3", ".wav", ".ogg", ".m4a", ".flac", ".aac", ".wma"}

func AudioFormat(path string) (string, error) {
	ext := strings.ToLower(filepath.Ext(path))
	for _, supportedExt := range audioExtensions {
		if ext == supportedExt {
			return strings.TrimPrefix(ext, "."), nil
		}
	}

	return "", fmt.Errorf("unsupported audio format for %q", path)
}

// IsAudioFile checks if a file is an audio file based on its filename extension and content type.
func IsAudioFile(filename, contentType string) bool {
	audioTypes := []string{"audio/", "application/ogg", "application/x-ogg"}

	for _, ext := range audioExtensions {
		if strings.HasSuffix(strings.ToLower(filename), ext) {
			return true
		}
	}

	for _, audioType := range audioTypes {
		if strings.HasPrefix(strings.ToLower(contentType), audioType) {
			return true
		}
	}

	return false
}

// SanitizeFilename removes potentially dangerous characters from a filename
// and returns a safe version for local filesystem storage.
func SanitizeFilename(filename string) string {
	// Get the base filename without path
	base := filepath.Base(filename)

	// Remove any directory traversal attempts
	base = strings.ReplaceAll(base, "..", "")
	base = strings.ReplaceAll(base, "/", "_")
	base = strings.ReplaceAll(base, "\\", "_")

	return base
}

// DownloadOptions holds optional parameters for downloading files
type DownloadOptions struct {
	Timeout             time.Duration
	ExtraHeaders        map[string]string
	LoggerPrefix        string
	ProxyURL            string
	BlockPrivateTargets bool
}

// DownloadFile downloads a file from URL to a local temp directory.
// Returns the local file path or empty string on error.
func DownloadFile(urlStr, filename string, opts DownloadOptions) string {
	// Set defaults
	if opts.Timeout == 0 {
		opts.Timeout = 60 * time.Second
	}
	if opts.LoggerPrefix == "" {
		opts.LoggerPrefix = "utils"
	}

	mediaDir := media.TempDir()
	if err := os.MkdirAll(mediaDir, 0o700); err != nil {
		logger.ErrorCF(opts.LoggerPrefix, "Failed to create media directory", map[string]any{
			"error": err.Error(),
		})
		return ""
	}

	// Generate unique filename with UUID prefix to prevent conflicts
	safeName := SanitizeFilename(filename)
	localPath := filepath.Join(mediaDir, uuid.New().String()[:8]+"_"+safeName)

	var client *http.Client
	var err error
	if opts.BlockPrivateTargets {
		validateErr := ValidateSafeHTTPURL(urlStr, nil, nil)
		if validateErr != nil {
			logger.ErrorCF(opts.LoggerPrefix, "Blocked unsafe download URL", map[string]any{
				"error": validateErr.Error(),
				"url":   urlStr,
			})
			return ""
		}
		client, err = CreateSafeHTTPClient(SafeHTTPClientOptions{
			ProxyURL:     opts.ProxyURL,
			Timeout:      opts.Timeout,
			MaxRedirects: 10,
		})
		if err != nil {
			logger.ErrorCF(opts.LoggerPrefix, "Failed to create safe download client", map[string]any{
				"error": err.Error(),
			})
			return ""
		}
	} else {
		client = &http.Client{Timeout: opts.Timeout}
		if opts.ProxyURL != "" {
			proxyURL, parseErr := url.Parse(opts.ProxyURL)
			if parseErr != nil {
				logger.ErrorCF(opts.LoggerPrefix, "Invalid proxy URL for download", map[string]any{
					"error": parseErr.Error(),
					"proxy": opts.ProxyURL,
				})
				return ""
			}
			client.Transport = &http.Transport{
				Proxy: http.ProxyURL(proxyURL),
			}
		}
	}

	req, err := http.NewRequest(http.MethodGet, urlStr, nil)
	if err != nil {
		logger.ErrorCF(opts.LoggerPrefix, "Failed to create download request", map[string]any{
			"error": SanitizeErrorForLog(err),
		})
		return ""
	}

	// Add extra headers (e.g., Authorization for Slack)
	for key, value := range opts.ExtraHeaders {
		req.Header.Set(key, value)
	}
	if opts.BlockPrivateTargets {
		AllowConfiguredProxyFirstHop(req, client.Transport)
	}

	resp, err := client.Do(req)
	if err != nil {
		logger.ErrorCF(opts.LoggerPrefix, "Failed to download file", map[string]any{
			"error": SanitizeErrorForLog(err),
			"url":   SanitizeURLForLog(urlStr),
		})
		return ""
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		logger.ErrorCF(opts.LoggerPrefix, "File download returned non-200 status", map[string]any{
			"status": resp.StatusCode,
			"url":    SanitizeURLForLog(urlStr),
		})
		return ""
	}

	out, err := os.Create(localPath)
	if err != nil {
		logger.ErrorCF(opts.LoggerPrefix, "Failed to create local file", map[string]any{
			"error": err.Error(),
		})
		return ""
	}

	if _, err := io.Copy(out, resp.Body); err != nil {
		_ = out.Close()
		os.Remove(localPath)
		logger.ErrorCF(opts.LoggerPrefix, "Failed to write file", map[string]any{
			"error": err.Error(),
		})
		return ""
	}
	if err := out.Close(); err != nil {
		logger.ErrorCF(opts.LoggerPrefix, "Failed to close downloaded file", map[string]any{
			"error": err.Error(),
		})
		os.Remove(localPath)
		return ""
	}

	logger.DebugCF(opts.LoggerPrefix, "File downloaded successfully", map[string]any{
		"path": localPath,
	})

	return localPath
}

// DownloadFileSimple is a simplified version of DownloadFile without options
func DownloadFileSimple(url, filename string) string {
	return DownloadFile(url, filename, DownloadOptions{
		LoggerPrefix: "media",
	})
}
