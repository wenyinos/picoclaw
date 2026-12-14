package tts

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
)

func TestTTSHTTPErrorSanitizesUpstreamBodiesAcrossProviders(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "tts.log")
	if err := logger.EnableFileLogging(logPath); err != nil {
		t.Fatalf("EnableFileLogging: %v", err)
	}
	defer logger.DisableFileLogging()

	const secret = "SECRET_UPSTREAM_BODY_VALUE_42"
	statuses := []struct {
		status   int
		category string
	}{
		{status: http.StatusUnauthorized, category: TTSHTTPCategoryAuth},
		{status: http.StatusForbidden, category: TTSHTTPCategoryAuth},
		{status: http.StatusTooManyRequests, category: TTSHTTPCategoryRateLimit},
		{status: http.StatusInternalServerError, category: TTSHTTPCategoryTransient},
	}

	for _, kind := range []string{"mimo", "qwen", "voice-studio"} {
		for _, tc := range statuses {
			t.Run(kind+"-"+http.StatusText(tc.status), func(t *testing.T) {
				requestID := "req-" + kind + "-" + http.StatusText(tc.status)
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("X-Request-Id", requestID)
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(`{"error":"` + secret + `"}`))
				}))
				defer server.Close()

				var profile config.VoiceTTSProviderConfig
				switch kind {
				case "mimo":
					profile = newVoiceProfile(server.URL+"/v1", "mimo-v2.5-tts", "mimo_default", "key")
				case "qwen":
					profile = newVoiceProfile(server.URL+"/compatible-mode/v1", "qwen-audio-3.1-tts-flash", "longanhuan_v3.1", "key")
					profile.SampleRate = 24000
				case "voice-studio":
					profile = newVoiceProfile(server.URL, "cosyvoice-v3-flash", "55150124-5f83-4587-8090-ee33e0f0545d", "key")
				}
				providerID := kind
				if kind == "qwen" {
					providerID = ProviderQwenAudio
				}
				provider, err := NewProviderFromProfile(providerID, profile)
				if err != nil {
					t.Fatalf("provider: %v", err)
				}
				var synthErr error
				switch p := provider.(type) {
				case RequestTTSProvider:
					_, synthErr = p.SynthesizeWithRequest(context.Background(), SynthesisRequest{Text: "hello"})
				default:
					_, synthErr = p.Synthesize(context.Background(), "hello")
				}
				if synthErr == nil {
					t.Fatal("expected error")
				}
				if strings.Contains(synthErr.Error(), secret) {
					t.Fatalf("error leaked upstream body: %v", synthErr)
				}
				var httpErr *TTSHTTPError
				if !errors.As(synthErr, &httpErr) {
					t.Fatalf("error type = %T, want *TTSHTTPError: %v", synthErr, synthErr)
				}
				if httpErr.StatusCode != tc.status || httpErr.Category != tc.category {
					t.Fatalf("TTSHTTPError = %+v, want status=%d category=%s", httpErr, tc.status, tc.category)
				}
				if httpErr.RequestID != requestID {
					t.Fatalf("RequestID = %q, want %q", httpErr.RequestID, requestID)
				}
				if !strings.Contains(httpErr.Error(), tc.category) || !strings.Contains(httpErr.Error(), requestID) {
					t.Fatalf("error text lacks category/request id: %v", httpErr)
				}
			})
		}
	}

	logged, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("ReadFile(log): %v", err)
	}
	if strings.Contains(string(logged), secret) {
		t.Fatalf("captured logs leaked upstream body: %s", logged)
	}
	for _, want := range []string{"category", "request_id", "body_len", "body_sha256"} {
		if !strings.Contains(string(logged), want) {
			t.Fatalf("captured logs missing %q: %s", want, logged)
		}
	}
}
