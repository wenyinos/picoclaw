package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
)

func mediaToolItem(t *testing.T, cfg *config.Config, name string) toolSupportItem {
	t.Helper()
	for _, item := range buildToolSupport(cfg) {
		if item.Name == name {
			return item
		}
	}
	t.Fatalf("tool %q missing from catalog", name)
	return toolSupportItem{}
}

func TestMediaToolsCatalogDefaults(t *testing.T) {
	cfg := config.DefaultConfig()
	for _, name := range []string{"generate_image", "transcribe_audio"} {
		item := mediaToolItem(t, cfg, name)
		if item.Status != "disabled" {
			t.Fatalf("%s default status = %q, want disabled", name, item.Status)
		}
		if !item.PrivateEnabled || item.GroupEnabled || item.GroupLocked {
			t.Fatalf("%s default scope = %+v, want private-only disabled", name, item)
		}
	}
}

func TestMediaToolsBlockedWithoutProviderCredentials(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Tools.GenerateImage.Enabled = true
	cfg.Tools.TranscribeAudio.Enabled = true
	if got := mediaToolItem(
		t,
		cfg,
		"generate_image",
	); got.Status != "blocked" ||
		got.ReasonCode != "requires_image_provider" {
		t.Fatalf("generate_image without key = %#v", got)
	}
	if got := mediaToolItem(
		t,
		cfg,
		"transcribe_audio",
	); got.Status != "blocked" ||
		got.ReasonCode != "requires_asr_provider" {
		t.Fatalf("transcribe_audio without key = %#v", got)
	}

	imgProfile := cfg.Tools.GenerateImage.Providers[config.ImageProviderTeleAI]
	imgProfile.APIKey = *config.NewSecureString("img-key")
	cfg.Tools.GenerateImage.Providers[config.ImageProviderTeleAI] = imgProfile
	if got := mediaToolItem(t, cfg, "generate_image"); got.Status != "enabled" {
		t.Fatalf("generate_image with key = %#v", got)
	}

	asrProfile := cfg.Tools.TranscribeAudio.Providers[config.ASRProviderTeleAI]
	asrProfile.APIKey = *config.NewSecureString("asr-key")
	cfg.Tools.TranscribeAudio.Providers[config.ASRProviderTeleAI] = asrProfile
	if got := mediaToolItem(t, cfg, "transcribe_audio"); got.Status != "enabled" {
		t.Fatalf("transcribe_audio with key = %#v", got)
	}
}

func TestHandleGetMediaConfigRedactsSecrets(t *testing.T) {
	configPath, cleanup := setupOAuthTestEnv(t)
	defer cleanup()

	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	imgProfile := cfg.Tools.GenerateImage.Providers[config.ImageProviderTeleAI]
	imgProfile.APIKey = *config.NewSecureString("super-secret-image-key")
	imgProfile.AppID = *config.NewSecureString("secret-app-id")
	cfg.Tools.GenerateImage.Providers[config.ImageProviderTeleAI] = imgProfile
	asrProfile := cfg.Tools.TranscribeAudio.Providers[config.ASRProviderTeleAI]
	asrProfile.APIKey = *config.NewSecureString("super-secret-asr-key")
	cfg.Tools.TranscribeAudio.Providers[config.ASRProviderTeleAI] = asrProfile
	if err := config.SaveConfig(configPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	h := NewHandler(configPath)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/tools/media-config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, secret := range []string{"super-secret-image-key", "super-secret-asr-key", "secret-app-id"} {
		if strings.Contains(body, secret) {
			t.Fatalf("response leaked secret %q: %s", secret, body)
		}
	}
	var resp mediaConfigResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !resp.GenerateImage.Providers[config.ImageProviderTeleAI].APIKeySet {
		t.Fatal("generate_image api_key_set should be true")
	}
	if !resp.GenerateImage.Providers[config.ImageProviderTeleAI].AppIDSet {
		t.Fatal("generate_image app_id_set should be true")
	}
	if !resp.TranscribeAudio.Providers[config.ASRProviderTeleAI].APIKeySet {
		t.Fatal("transcribe_audio api_key_set should be true")
	}
	if resp.GenerateImage.ActiveProvider != config.ImageProviderTeleAI {
		t.Fatalf("active_provider = %q", resp.GenerateImage.ActiveProvider)
	}
	if !resp.TranscribeAudio.AutoTranscribeInbound {
		t.Fatal("auto_transcribe_inbound should default to true")
	}
}

func TestHandleUpdateMediaConfigAndClearSecret(t *testing.T) {
	configPath, cleanup := setupOAuthTestEnv(t)
	defer cleanup()

	h := NewHandler(configPath)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	apiKey := "new-image-key"
	appID := "new-app-id"
	update := mediaConfigUpdate{
		GenerateImage: &mediaImageUpdate{
			ActiveProvider: config.ImageProviderTeleAI,
			Providers: map[string]mediaProviderUpdate{
				config.ImageProviderTeleAI: {
					BaseURL:                "https://api.example.test",
					SubmitPath:             "/submit",
					QueryPath:              "/query",
					FileBaseURL:            "https://files.example.test",
					Model:                  "Xing-Image2.0",
					TaskID:                 10001,
					TimeoutSeconds:         900,
					PollIntervalSeconds:    5,
					DownloadTimeoutSeconds: 90,
					APIKey:                 &apiKey,
					AppID:                  &appID,
				},
			},
		},
		TranscribeAudio: &mediaASRUpdate{
			AutoTranscribeInbound: false,
			ActiveProvider:        config.ASRProviderTeleAI,
			Providers: map[string]mediaProviderUpdate{
				config.ASRProviderTeleAI: {
					BaseURL:             "https://api.example.test",
					FilePath:            "/asr",
					QueryPath:           "/query",
					Model:               "Xing-Audio4.0-ASR",
					PublicBaseURL:       "https://bot.example.test",
					TimeoutSeconds:      900,
					PollIntervalSeconds: 4,
				},
			},
		},
	}
	body, _ := json.Marshal(update)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/tools/media-config", strings.NewReader(string(body)))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d: %s", rec.Code, rec.Body.String())
	}

	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	img := cfg.Tools.GenerateImage.Providers[config.ImageProviderTeleAI]
	if img.APIKey.String() != apiKey || img.AppID.String() != appID {
		t.Fatalf("image credentials not saved: %+v", img)
	}
	if img.BaseURL != "https://api.example.test" || img.TimeoutSeconds != 900 || img.PollIntervalSeconds != 5 {
		t.Fatalf("image settings not saved: %+v", img)
	}
	asr := cfg.Tools.TranscribeAudio.Providers[config.ASRProviderTeleAI]
	if asr.PublicBaseURL != "https://bot.example.test" || asr.TimeoutSeconds != 900 {
		t.Fatalf("asr settings not saved: %+v", asr)
	}
	if cfg.Tools.TranscribeAudio.AutoTranscribeInbound {
		t.Fatal("auto_transcribe_inbound should be saved as false")
	}

	// Clear the image API key and app id explicitly.
	clearKey := true
	clearApp := true
	clearUpdate := mediaConfigUpdate{
		GenerateImage: &mediaImageUpdate{
			ActiveProvider: config.ImageProviderTeleAI,
			Providers: map[string]mediaProviderUpdate{
				config.ImageProviderTeleAI: {
					ClearAPIKey: clearKey,
					ClearAppID:  clearApp,
				},
			},
		},
	}
	body, _ = json.Marshal(clearUpdate)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/tools/media-config", strings.NewReader(string(body)))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear PUT status = %d: %s", rec.Code, rec.Body.String())
	}
	cfg, err = config.LoadConfig(configPath)
	if err != nil {
		t.Fatalf("LoadConfig after clear: %v", err)
	}
	img = cfg.Tools.GenerateImage.Providers[config.ImageProviderTeleAI]
	if img.APIKey.String() != "" || img.AppID.String() != "" {
		t.Fatalf("credentials should be cleared: %+v", img)
	}
	if img.BaseURL != "https://api.example.test" {
		t.Fatalf("non-secret fields must be preserved after clearing: %+v", img)
	}
}

func TestHandleUpdateMediaConfigValidation(t *testing.T) {
	configPath, cleanup := setupOAuthTestEnv(t)
	defer cleanup()

	h := NewHandler(configPath)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	cases := []struct {
		name string
		body mediaConfigUpdate
		want int
	}{
		{
			name: "missing active provider",
			body: mediaConfigUpdate{GenerateImage: &mediaImageUpdate{
				ActiveProvider: "",
				Providers:      map[string]mediaProviderUpdate{},
			}},
			want: http.StatusBadRequest,
		},
		{
			name: "bad base url",
			body: mediaConfigUpdate{GenerateImage: &mediaImageUpdate{
				ActiveProvider: config.ImageProviderTeleAI,
				Providers: map[string]mediaProviderUpdate{
					config.ImageProviderTeleAI: {BaseURL: "ftp://example.test"},
				},
			}},
			want: http.StatusBadRequest,
		},
		{
			name: "bad path",
			body: mediaConfigUpdate{TranscribeAudio: &mediaASRUpdate{
				ActiveProvider: config.ASRProviderTeleAI,
				Providers: map[string]mediaProviderUpdate{
					config.ASRProviderTeleAI: {FilePath: "no-leading-slash"},
				},
			}},
			want: http.StatusBadRequest,
		},
		{
			name: "timeout out of range",
			body: mediaConfigUpdate{GenerateImage: &mediaImageUpdate{
				ActiveProvider: config.ImageProviderTeleAI,
				Providers: map[string]mediaProviderUpdate{
					config.ImageProviderTeleAI: {TimeoutSeconds: 30},
				},
			}},
			want: http.StatusBadRequest,
		},
	}
	for _, tc := range cases {
		body, _ := json.Marshal(tc.body)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/api/tools/media-config", strings.NewReader(string(body)))
		mux.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("%s: status = %d, want %d: %s", tc.name, rec.Code, tc.want, rec.Body.String())
		}
	}
}

func TestMediaToolStateToggleAndSignature(t *testing.T) {
	cfg := config.DefaultConfig()
	before := computeConfigSignature(cfg)
	if err := applyToolState(cfg, "generate_image", true); err != nil {
		t.Fatalf("applyToolState(generate_image): %v", err)
	}
	after := computeConfigSignature(cfg)
	if after == before {
		t.Fatal("enabling generate_image must change config signature")
	}
	if err := applyToolState(cfg, "transcribe_audio", true); err != nil {
		t.Fatalf("applyToolState(transcribe_audio): %v", err)
	}
	if computeConfigSignature(cfg) == after {
		t.Fatal("enabling transcribe_audio must change config signature")
	}
	if err := cfg.Tools.SetToolChatScope("transcribe_audio", false, true); err != nil {
		t.Fatalf("SetToolChatScope: %v", err)
	}
	if computeConfigSignature(cfg) == after {
		t.Fatal("changing transcribe_audio chat scope must change config signature")
	}
}

func TestHandleCleanImageCacheRemovesOldGeneratedFiles(t *testing.T) {
	configPath, cleanup := setupOAuthTestEnv(t)
	defer cleanup()

	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	mediaDir := media.WorkspaceMediaDir(cfg.WorkspacePath())
	if err := os.MkdirAll(mediaDir, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	oldTime := time.Now().Add(-2 * time.Minute)
	oldPath := filepath.Join(mediaDir, "generate-image-old.png")
	sendPath := filepath.Join(mediaDir, "send-image-old.png")
	for _, path := range []string{oldPath, sendPath} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if err := os.Chtimes(path, oldTime, oldTime); err != nil {
			t.Fatalf("Chtimes: %v", err)
		}
	}

	h := NewHandler(configPath)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/tools/image-cache/clean", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		RemovedFiles int   `json:"removed_files"`
		FreedBytes   int64 `json:"freed_bytes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if resp.RemovedFiles != 1 {
		t.Fatalf("removed_files = %d, want 1", resp.RemovedFiles)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("old generated image should be removed: %v", err)
	}
	if _, err := os.Stat(sendPath); err != nil {
		t.Fatalf("send_image cache must remain: %v", err)
	}
}
