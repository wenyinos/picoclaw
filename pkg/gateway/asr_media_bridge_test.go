package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
)

func TestASRMediaBridgeRegisterAndServe(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "voice.wav")
	if err := os.WriteFile(path, []byte("RIFFtest"), 0o600); err != nil {
		t.Fatal(err)
	}
	bridge := newASRMediaBridge("https://bot.example.test/")
	if bridge == nil {
		t.Fatal("bridge should be created")
	}
	signed, err := bridge.Register(path)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if !strings.HasPrefix(signed, "https://bot.example.test/api/asr-media/") {
		t.Fatalf("signed url = %q", signed)
	}
	token := strings.TrimPrefix(signed, "https://bot.example.test/api/asr-media/")
	handler := http.HandlerFunc(bridge.serveHTTP)

	req := httptest.NewRequest(http.MethodGet, "/api/asr-media/"+token, nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "audio") && !strings.Contains(ct, "octet-stream") {
		t.Fatalf("Content-Type = %q", ct)
	}
	if rec.Body.String() != "RIFFtest" {
		t.Fatalf("body = %q", rec.Body.String())
	}

	// HEAD must also work.
	req = httptest.NewRequest(http.MethodHead, "/api/asr-media/"+token, nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("HEAD status = %d", rec.Code)
	}

	// Unknown token is 404.
	req = httptest.NewRequest(http.MethodGet, "/api/asr-media/unknown", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown token status = %d, want 404", rec.Code)
	}
}

func TestASRMediaBridgeExpiry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "voice.wav")
	if err := os.WriteFile(path, []byte("RIFFtest"), 0o600); err != nil {
		t.Fatal(err)
	}
	bridge := newASRMediaBridge("https://bot.example.test")
	now := time.Now()
	bridge.now = func() time.Time { return now }
	signed, err := bridge.Register(path)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	token := strings.LastIndex(signed, "/") + 1
	if _, ok := bridge.resolve(signed[token:]); !ok {
		t.Fatal("token should resolve before expiry")
	}
	now = now.Add(asrMediaTTL + time.Minute)
	if _, ok := bridge.resolve(signed[token:]); ok {
		t.Fatal("token should expire after TTL")
	}
}

func TestASRMediaBridgeRejectsMissingAndNonRegular(t *testing.T) {
	bridge := newASRMediaBridge("https://bot.example.test")
	if _, err := bridge.Register(filepath.Join(t.TempDir(), "missing.wav")); err == nil {
		t.Fatal("missing file must be rejected")
	}
	if _, err := bridge.Register(t.TempDir()); err == nil {
		t.Fatal("directory must be rejected")
	}
}

func TestNewASRMediaBridgeValidation(t *testing.T) {
	if newASRMediaBridge("") != nil {
		t.Fatal("empty public base must disable the bridge")
	}
	if newASRMediaBridge("ftp://example.test") != nil {
		t.Fatal("non-http public base must disable the bridge")
	}
}

func TestRegisterASRMediaBridgeRequiresEnabledConfig(t *testing.T) {
	cfg := config.DefaultConfig()
	registered := false
	bridge := registerASRMediaBridge(cfg, func(string, http.Handler) { registered = true })
	if bridge != nil || registered {
		t.Fatal("disabled transcribe_audio must not register the bridge")
	}

	cfg.Tools.TranscribeAudio.Enabled = true
	cfg.Tools.TranscribeAudio.Providers[config.ASRProviderTeleAI] = config.TranscribeAudioProviderConfig{
		BaseURL:       "https://api.example.test",
		PublicBaseURL: "https://bot.example.test",
		APIKey:        *config.NewSecureString("k"),
	}
	bridge = registerASRMediaBridge(cfg, func(pattern string, h http.Handler) {
		registered = true
		if pattern != "/api/asr-media/" {
			t.Fatalf("pattern = %q", pattern)
		}
	})
	if bridge == nil || !registered {
		t.Fatal("enabled transcribe_audio with public_base_url must register the bridge")
	}
	if bridge.FileLinkResolver() == nil {
		t.Fatal("resolver must be available")
	}
}

func TestBuildGatewayTranscriberUsesBridgeResolver(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Tools.TranscribeAudio.Enabled = true
	cfg.Tools.TranscribeAudio.Providers[config.ASRProviderTeleAI] = config.TranscribeAudioProviderConfig{
		BaseURL:             "https://api.example.test",
		FilePath:            "/asr",
		QueryPath:           "/query",
		PublicBaseURL:       "https://bot.example.test",
		TimeoutSeconds:      60,
		PollIntervalSeconds: 1,
		APIKey:              *config.NewSecureString("k"),
	}
	bridge := newASRMediaBridge("https://bot.example.test")
	tr := buildGatewayTranscriber(cfg, bridge)
	if tr == nil {
		t.Fatal("transcriber should be built")
	}
	if tr.Name() != "teleai-asr" {
		t.Fatalf("name = %q", tr.Name())
	}
	// With nil resolver the transcriber reports a clear error rather than
	// trying to call the provider.
	trNoResolver := buildGatewayTranscriber(cfg, nil)
	if trNoResolver == nil {
		t.Fatal("nil bridge should still return a transcriber")
	}
	_, err := trNoResolver.Transcribe(context.Background(), "/tmp/a.wav")
	if err == nil || !strings.Contains(err.Error(), "resolver") {
		t.Fatalf("err = %v, want resolver error", err)
	}
}
