package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/media"
)

func newVoiceTestHandler(t *testing.T) (*Handler, *http.ServeMux) {
	t.Helper()
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(configPath, []byte(`{"version":3}`), 0o600); err != nil {
		t.Fatalf("WriteFile(): %v", err)
	}
	handler := NewHandler(configPath)
	mux := http.NewServeMux()
	handler.registerVoiceRoutes(mux)
	return handler, mux
}

func performVoiceRequest(t *testing.T, mux *http.ServeMux, method, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api/voice/config", strings.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestVoiceConfigAPI_DefaultsAndSaveWithoutKeyExposure(t *testing.T) {
	handler, mux := newVoiceTestHandler(t)

	rec := performVoiceRequest(t, mux, http.MethodGet, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d: %s", rec.Code, rec.Body.String())
	}
	var initial voiceConfigResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &initial); err != nil {
		t.Fatalf("decode GET: %v", err)
	}
	if !initial.Enabled || initial.Ready || len(initial.Presets) != 4 {
		t.Fatalf("unexpected initial response: %+v", initial)
	}
	if initial.Providers["mimo"].APIKeySet || initial.Providers["qwen-audio-tts"].APIKeySet ||
		initial.Providers["voice-studio"].APIKeySet || initial.Providers["openai"].APIKeySet {
		t.Fatal("new config must not report API keys")
	}
	if len(initial.Providers["voice-studio"].SupportedModes) != 2 {
		t.Fatalf("voice-studio modes = %v", initial.Providers["voice-studio"].SupportedModes)
	}

	const key = "sk-voice-api-test"
	update := map[string]any{
		"enabled":         true,
		"active_provider": "mimo",
		"providers": map[string]any{
			"mimo": map[string]any{
				"base_url":      "https://api.xiaomimimo.com/v1",
				"model":         "mimo-v2.5-tts",
				"design_model":  "mimo-v2.5-tts-voicedesign",
				"default_mode":  "preset",
				"default_voice": "mimo_default",
				"api_key":       key,
			},
		},
		"media_cleanup": map[string]any{
			"enabled":          true,
			"max_age_minutes":  30,
			"interval_minutes": 5,
		},
	}
	body, _ := json.Marshal(update)
	rec = performVoiceRequest(t, mux, http.MethodPut, string(body))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), key) {
		t.Fatal("PUT response exposed the API key")
	}

	rec = performVoiceRequest(t, mux, http.MethodGet, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET after save status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), key) {
		t.Fatal("GET response exposed the API key")
	}
	var saved voiceConfigResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatalf("decode GET after save: %v", err)
	}
	if !saved.Enabled || !saved.Ready || !saved.Providers["mimo"].APIKeySet {
		t.Fatalf("saved response = %+v", saved)
	}

	cfg, err := config.LoadConfig(handler.configPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	profile := cfg.Voice.TTS.Providers["mimo"]
	if got := profile.APIKey.String(); got != key {
		t.Fatalf("stored API key mismatch: %q", got)
	}
	configData, err := os.ReadFile(handler.configPath)
	if err != nil {
		t.Fatalf("ReadFile config: %v", err)
	}
	if strings.Contains(string(configData), key) {
		t.Fatal("config.json contains the API key")
	}
}

func TestVoiceConfigAPI_RejectsInvalidProviderURLs(t *testing.T) {
	_, mux := newVoiceTestHandler(t)
	update := map[string]any{
		"enabled":         true,
		"active_provider": "qwen-audio-tts",
		"providers": map[string]any{
			"qwen-audio-tts": map[string]any{
				"base_url":      "https://dashscope.aliyuncs.com/api/v1",
				"model":         "qwen-audio-3.1-tts-flash",
				"default_mode":  "preset",
				"default_voice": "longanhuan_v3.1",
				"api_key":       "key",
			},
		},
		"media_cleanup": map[string]any{
			"enabled":          true,
			"max_age_minutes":  30,
			"interval_minutes": 5,
		},
	}
	body, _ := json.Marshal(update)
	rec := performVoiceRequest(t, mux, http.MethodPut, string(body))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "/compatible-mode/v1") {
		t.Fatalf("error does not explain Qwen base URL: %s", rec.Body.String())
	}
}

func TestVoiceConfigAPI_DesignModeValidation(t *testing.T) {
	handler, mux := newVoiceTestHandler(t)
	update := map[string]any{
		"enabled":         true,
		"active_provider": "mimo",
		"providers": map[string]any{
			"mimo": map[string]any{
				"base_url":          "https://api.xiaomimimo.com/v1",
				"model":             "mimo-v2.5-tts",
				"design_model":      "mimo-v2.5-tts-voicedesign",
				"default_mode":      "design",
				"default_voice":     "mimo_default",
				"voice_design":      "",
				"voice_design_mode": "custom",
				"api_key":           "key",
			},
		},
		"media_cleanup": map[string]any{
			"enabled":          true,
			"max_age_minutes":  30,
			"interval_minutes": 5,
		},
	}
	body, _ := json.Marshal(update)
	rec := performVoiceRequest(t, mux, http.MethodPut, string(body))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("custom empty status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "voice design description") {
		t.Fatalf("error does not explain the missing preset: %s", rec.Body.String())
	}

	update["enabled"] = false
	body, _ = json.Marshal(update)
	rec = performVoiceRequest(t, mux, http.MethodPut, string(body))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("disabled custom empty status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	update["enabled"] = true

	update["providers"].(map[string]any)["mimo"].(map[string]any)["voice_design_mode"] = "auto"
	body, _ = json.Marshal(update)
	rec = performVoiceRequest(t, mux, http.MethodPut, string(body))
	if rec.Code != http.StatusOK {
		t.Fatalf("auto status = %d: %s", rec.Code, rec.Body.String())
	}
	loaded, err := config.LoadConfig(handler.configPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if got := loaded.Voice.TTS.Providers["mimo"].VoiceDesignMode; got != "auto" {
		t.Fatalf("voice_design_mode = %q", got)
	}
}

func TestVoiceConfigAPI_StyleInstructionModeValidation(t *testing.T) {
	handler, mux := newVoiceTestHandler(t)
	update := map[string]any{
		"enabled":         true,
		"active_provider": "qwen-audio-tts",
		"providers": map[string]any{
			"qwen-audio-tts": map[string]any{
				"base_url":            "https://dashscope.aliyuncs.com/compatible-mode/v1",
				"model":               "qwen-audio-3.1-tts-flash",
				"default_mode":        "style",
				"default_voice":       "longanhuan_v3.1",
				"default_instruction": "",
				"instruction_mode":    "custom",
				"api_key":             "key",
			},
		},
		"media_cleanup": map[string]any{
			"enabled":          true,
			"max_age_minutes":  30,
			"interval_minutes": 5,
		},
	}
	body, _ := json.Marshal(update)
	rec := performVoiceRequest(t, mux, http.MethodPut, string(body))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("custom empty status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "default instruction") {
		t.Fatalf("error does not explain the missing preset: %s", rec.Body.String())
	}

	update["enabled"] = false
	body, _ = json.Marshal(update)
	rec = performVoiceRequest(t, mux, http.MethodPut, string(body))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("disabled custom empty status = %d, want 400: %s", rec.Code, rec.Body.String())
	}

	update["enabled"] = true
	update["providers"].(map[string]any)["qwen-audio-tts"].(map[string]any)["instruction_mode"] = "auto"
	body, _ = json.Marshal(update)
	rec = performVoiceRequest(t, mux, http.MethodPut, string(body))
	if rec.Code != http.StatusOK {
		t.Fatalf("auto status = %d: %s", rec.Code, rec.Body.String())
	}
	loaded, err := config.LoadConfig(handler.configPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if got := loaded.Voice.TTS.Providers["qwen-audio-tts"].InstructionMode; got != "auto" {
		t.Fatalf("instruction_mode = %q", got)
	}
}

func TestVoiceConfigAPI_ClearKeyPreservesOtherSettings(t *testing.T) {
	handler, mux := newVoiceTestHandler(t)
	cfg, err := config.LoadConfig(handler.configPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	cfg.Voice.TTS.ActiveProvider = "mimo"
	cfg.Voice.TTS.Providers = map[string]config.VoiceTTSProviderConfig{
		"mimo": {
			BaseURL:      "https://api.xiaomimimo.com/v1",
			Model:        "mimo-v2.5-tts",
			DefaultMode:  "preset",
			DefaultVoice: "mimo_default",
			APIKey:       *config.NewSecureString("old-key"),
		},
	}
	if err := config.SaveConfig(handler.configPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	update := map[string]any{
		"enabled":         false,
		"active_provider": "mimo",
		"providers": map[string]any{
			"mimo": map[string]any{
				"base_url":      "https://api.xiaomimimo.com/v1",
				"model":         "mimo-v2.5-tts",
				"default_mode":  "preset",
				"default_voice": "mimo_default",
				"clear_api_key": true,
			},
		},
		"media_cleanup": map[string]any{
			"enabled":          true,
			"max_age_minutes":  30,
			"interval_minutes": 5,
		},
	}
	body, _ := json.Marshal(update)
	rec := performVoiceRequest(t, mux, http.MethodPut, string(body))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d: %s", rec.Code, rec.Body.String())
	}
	loaded, err := config.LoadConfig(handler.configPath)
	if err != nil {
		t.Fatalf("LoadConfig after clear: %v", err)
	}
	profile := loaded.Voice.TTS.Providers["mimo"]
	if got := profile.APIKey.String(); got != "" {
		t.Fatalf("API key was not cleared: %q", got)
	}
}

func TestVoiceConfigAPI_CleansTTSCache(t *testing.T) {
	handler, mux := newVoiceTestHandler(t)
	cfg, err := config.LoadConfig(handler.configPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	workspace := t.TempDir()
	cfg.Agents.Defaults.Workspace = workspace
	if err := config.SaveConfig(handler.configPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	dir := media.WorkspaceMediaDir(workspace)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	oldPath := filepath.Join(dir, "tts-old.mp3")
	if err := os.WriteFile(oldPath, []byte("old-audio"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	oldTime := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(oldPath, oldTime, oldTime); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}
	recentPath := filepath.Join(dir, "tts-recent.mp3")
	if err := os.WriteFile(recentPath, []byte("recent-audio"), 0o600); err != nil {
		t.Fatalf("WriteFile recent: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/voice/cache/clean", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var response struct {
		RemovedFiles int   `json:"removed_files"`
		FreedBytes   int64 `json:"freed_bytes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if response.RemovedFiles != 1 || response.FreedBytes != int64(len("old-audio")) {
		t.Fatalf("response = %+v", response)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("old cache still exists: %v", err)
	}
	if _, err := os.Stat(recentPath); err != nil {
		t.Fatalf("recent cache removed: %v", err)
	}
}

func TestChannelConfigResponseIncludesVoiceDefaults(t *testing.T) {
	item := channelCatalogItem{Name: "qq", ConfigKey: "qq", VoiceCapable: true}
	cfg := config.DefaultConfig()
	response := buildChannelConfigResponse(cfg, item)
	settings, ok := response.Config.(map[string]any)
	if !ok {
		t.Fatalf("config type = %T", response.Config)
	}
	if settings["voice_enabled"] != false {
		t.Fatalf("voice_enabled = %#v", settings["voice_enabled"])
	}
	if !item.VoiceCapable {
		t.Fatal("QQ must be voice capable")
	}
}

func TestChannelCatalogMarksUnsupportedChannels(t *testing.T) {
	irc, ok := findChannelCatalogItem("irc")
	if !ok {
		t.Fatal("irc missing")
	}
	if irc.VoiceCapable {
		t.Fatal("IRC must not be voice capable")
	}
	qq, _ := findChannelCatalogItem("qq")
	if !qq.VoiceCapable {
		t.Fatal("QQ must be voice capable")
	}
}

func TestPatchConfigPersistsChannelVoiceFlag(t *testing.T) {
	handler, _ := newVoiceTestHandler(t)
	mux := http.NewServeMux()
	handler.registerConfigRoutes(mux)
	body := `{
		"channel_list": {
			"qq": {
				"enabled": false,
				"type": "qq",
				"voice_enabled": true,
				"settings": {
					"app_id": "test-app",
					"app_secret": "test-secret"
				}
			}
		}
	}`
	req := httptest.NewRequest(http.MethodPatch, "/api/config", strings.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH status = %d: %s", rec.Code, rec.Body.String())
	}
	cfg, err := config.LoadConfig(handler.configPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !cfg.Channels["qq"].VoiceEnabled {
		t.Fatal("channel voice_enabled was not persisted")
	}
}

func TestVoiceConfigAPI_TestSynthesisWithoutSaving(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("api-key") != "test-key" {
			http.Error(w, "missing key", http.StatusUnauthorized)
			return
		}
		audio := testValidMP3Bytes()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"message": map[string]any{
					"audio": map[string]any{
						"data": base64.StdEncoding.EncodeToString(audio),
					},
				},
			}},
		})
	}))
	defer server.Close()

	handler, mux := newVoiceTestHandler(t)
	body, _ := json.Marshal(map[string]any{
		"provider": "mimo",
		"profile": map[string]any{
			"base_url":      server.URL + "/v1",
			"model":         "mimo-v2.5-tts",
			"default_mode":  "preset",
			"default_voice": "mimo_default",
			"api_key":       "test-key",
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/voice/test", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var response voiceTestResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !response.OK || response.AudioBytes != int64(len(testValidMP3Bytes())) {
		t.Fatalf("response = %+v", response)
	}
	if strings.Contains(rec.Body.String(), "test-key") {
		t.Fatal("test response exposed the API key")
	}

	cfg, err := config.LoadConfig(handler.configPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Voice.TTS.ActiveProvider != "" || len(cfg.Voice.TTS.Providers) != 0 {
		t.Fatalf("test endpoint must not save settings: %+v", cfg.Voice.TTS)
	}
}

func TestVoiceConfigAPI_VoiceStudioOriginAndVoiceID(t *testing.T) {
	handler, mux := newVoiceTestHandler(t)
	const clonedVoice = "c0a1f5d2-1111-4bbb-9ccc-0123456789ab"
	update := map[string]any{
		"enabled":         true,
		"active_provider": "voice-studio",
		"providers": map[string]any{
			"voice-studio": map[string]any{
				"base_url":      "https://convai-platform.aliyuncs.com",
				"model":         "cosyvoice-v3-flash",
				"default_mode":  "style",
				"default_voice": clonedVoice,
				"api_key":       "key",
			},
		},
		"media_cleanup": map[string]any{
			"enabled":          true,
			"max_age_minutes":  30,
			"interval_minutes": 5,
		},
	}
	body, _ := json.Marshal(update)
	rec := performVoiceRequest(t, mux, http.MethodPut, string(body))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("custom instruction status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Voice Studio default instruction") {
		t.Fatalf("error does not explain the missing instruction: %s", rec.Body.String())
	}

	update["providers"].(map[string]any)["voice-studio"].(map[string]any)["instruction_mode"] = "auto"
	body, _ = json.Marshal(update)
	rec = performVoiceRequest(t, mux, http.MethodPut, string(body))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	loaded, err := config.LoadConfig(handler.configPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	profile := loaded.Voice.TTS.Providers["voice-studio"]
	if profile.DefaultVoice != clonedVoice {
		t.Fatalf("default_voice = %q", profile.DefaultVoice)
	}
	if profile.SampleRate != 24000 {
		t.Fatalf("sample_rate = %d, want 24000", profile.SampleRate)
	}

	update["providers"].(map[string]any)["voice-studio"].(map[string]any)["base_url"] = "https://convai-platform.aliyuncs.com/v1/tts/synthesize"
	body, _ = json.Marshal(update)
	rec = performVoiceRequest(t, mux, http.MethodPut, string(body))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("path base URL status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "must be an origin") {
		t.Fatalf("error does not explain the origin contract: %s", rec.Body.String())
	}
}

func TestVoiceConfigAPI_MediaCleanupValidation(t *testing.T) {
	_, mux := newVoiceTestHandler(t)
	update := map[string]any{
		"enabled":         false,
		"active_provider": "",
		"providers":       map[string]any{},
		"media_cleanup": map[string]any{
			"enabled":          true,
			"max_age_minutes":  0,
			"interval_minutes": 5,
		},
	}
	body, _ := json.Marshal(update)
	rec := performVoiceRequest(t, mux, http.MethodPut, string(body))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

func testValidMP3Bytes() []byte {
	frameLen := 144 * 128 * 1000 / 48000
	frame := func() []byte {
		f := make([]byte, frameLen)
		f[0] = 0xFF
		f[1] = 0xFB
		f[2] = 9<<4 | 0x04
		f[3] = 0xC0
		return f
	}()
	out := make([]byte, 0, frameLen*2)
	out = append(out, frame...)
	out = append(out, frame...)
	return out
}

func TestVoiceTestAPI_MapsUpstreamStatusAndNeverEchoesBody(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "api-voice.log")
	if err := logger.EnableFileLogging(logPath); err != nil {
		t.Fatalf("EnableFileLogging: %v", err)
	}
	defer logger.DisableFileLogging()

	const secret = "SECRET_TTS_UPSTREAM_RESPONSE_BODY"
	cases := []struct {
		upstream   int
		wantStatus int
		wantCat    string
	}{
		{upstream: http.StatusUnauthorized, wantStatus: http.StatusUnauthorized, wantCat: "auth"},
		{upstream: http.StatusForbidden, wantStatus: http.StatusForbidden, wantCat: "auth"},
		{upstream: http.StatusTooManyRequests, wantStatus: http.StatusTooManyRequests, wantCat: "rate_limit"},
		{upstream: http.StatusInternalServerError, wantStatus: http.StatusBadGateway, wantCat: "transient"},
	}
	for _, tc := range cases {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Request-Id", "req-api-"+http.StatusText(tc.upstream))
			w.WriteHeader(tc.upstream)
			_, _ = w.Write([]byte(`{"error":"` + secret + `"}`))
		}))
		handler, mux := newVoiceTestHandler(t)
		_ = handler
		body, _ := json.Marshal(map[string]any{
			"provider": "mimo",
			"profile": map[string]any{
				"base_url":      server.URL + "/v1",
				"model":         "mimo-v2.5-tts",
				"default_mode":  "preset",
				"default_voice": "mimo_default",
				"api_key":       "test-key",
			},
		})
		req := httptest.NewRequest(http.MethodPost, "/api/voice/test", bytes.NewReader(body))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		server.Close()

		if rec.Code != tc.wantStatus {
			t.Fatalf(
				"upstream %d: status = %d, want %d, body=%s",
				tc.upstream,
				rec.Code,
				tc.wantStatus,
				rec.Body.String(),
			)
		}
		if strings.Contains(rec.Body.String(), secret) {
			t.Fatalf("upstream %d: API response leaked body: %s", tc.upstream, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), tc.wantCat) {
			t.Fatalf("upstream %d: response lacks category %q: %s", tc.upstream, tc.wantCat, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "req-api-") {
			t.Fatalf("upstream %d: response lacks request id: %s", tc.upstream, rec.Body.String())
		}
	}

	logged, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("ReadFile(log): %v", err)
	}
	if strings.Contains(string(logged), secret) {
		t.Fatalf("captured logs leaked upstream body: %s", logged)
	}
}
