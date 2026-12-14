package tts

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"

	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	TTSHTTPCategoryAuth      = "auth"
	TTSHTTPCategoryRateLimit = "rate_limit"
	TTSHTTPCategoryTransient = "transient"
	TTSHTTPCategoryRequest   = "request"
)

// TTSHTTPError is a sanitized provider HTTP failure. It never carries the
// upstream response body, only the provider, status, category and an optional
// correlatable request ID.
type TTSHTTPError struct {
	Provider   string
	StatusCode int
	Category   string
	RequestID  string
}

func classifyTTSHTTPStatus(statusCode int) string {
	switch statusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return TTSHTTPCategoryAuth
	case http.StatusTooManyRequests:
		return TTSHTTPCategoryRateLimit
	case http.StatusRequestTimeout:
		return TTSHTTPCategoryTransient
	default:
		if statusCode >= 500 {
			return TTSHTTPCategoryTransient
		}
		return TTSHTTPCategoryRequest
	}
}

func newTTSHTTPError(provider string, statusCode int, requestID string) *TTSHTTPError {
	return &TTSHTTPError{
		Provider:   provider,
		StatusCode: statusCode,
		Category:   classifyTTSHTTPStatus(statusCode),
		RequestID:  sanitizeRequestID(requestID),
	}
}

func (e *TTSHTTPError) Error() string {
	if e == nil {
		return ""
	}
	provider := strings.TrimSpace(e.Provider)
	if provider == "" {
		provider = "TTS"
	}
	category := e.Category
	if category == "" {
		category = classifyTTSHTTPStatus(e.StatusCode)
	}
	message := fmt.Sprintf("%s API error (status %d, category %s)", provider, e.StatusCode, category)
	if e.RequestID != "" {
		message += fmt.Sprintf(" (request_id %s)", e.RequestID)
	}
	return message
}

func extractTTSRequestID(header http.Header) string {
	if header == nil {
		return ""
	}
	for _, name := range []string{
		"X-Request-Id",
		"X-Request-ID",
		"Request-Id",
		"X-Aliyun-Request-Id",
		"X-DashScope-Request-Id",
	} {
		if value := sanitizeRequestID(header.Get(name)); value != "" {
			return value
		}
	}
	return ""
}

func sanitizeRequestID(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 128 {
		return ""
	}
	for _, r := range value {
		if r < 0x20 || r > 0x7E {
			return ""
		}
	}
	return value
}

func diagnosticBodyDigest(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:8])
}

func newTTSHTTPErrorFromResponse(provider string, resp *http.Response, body []byte) *TTSHTTPError {
	requestID := ""
	statusCode := 0
	if resp != nil {
		requestID = extractTTSRequestID(resp.Header)
		statusCode = resp.StatusCode
	}
	err := newTTSHTTPError(provider, statusCode, requestID)
	logger.WarnCF("voice-tts", "TTS provider returned non-200 response", map[string]any{
		"provider":    err.Provider,
		"status":      err.StatusCode,
		"category":    err.Category,
		"request_id":  err.RequestID,
		"body_len":    len(body),
		"body_sha256": diagnosticBodyDigest(body),
	})
	return err
}
