package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMediaToolDefaults(t *testing.T) {
	cfg := DefaultConfig()

	if cfg.Tools.IsToolEnabled("generate_image") {
		t.Fatal("generate_image must be disabled by default")
	}
	if cfg.Tools.IsToolEnabled("transcribe_audio") {
		t.Fatal("transcribe_audio must be disabled by default")
	}
	private, group, locked := cfg.Tools.ChatScopeForTool("generate_image")
	if !private || group || locked {
		t.Fatalf("generate_image scope = private:%v group:%v locked:%v, want true/false/false", private, group, locked)
	}
	private, group, locked = cfg.Tools.ChatScopeForTool("transcribe_audio")
	if !private || group || locked {
		t.Fatalf(
			"transcribe_audio scope = private:%v group:%v locked:%v, want true/false/false",
			private,
			group,
			locked,
		)
	}

	img := cfg.Tools.GenerateImage
	if img.ActiveProvider != ImageProviderTeleAI {
		t.Fatalf("generate_image active_provider = %q", img.ActiveProvider)
	}
	imgProfile, ok := img.Providers[ImageProviderTeleAI]
	if !ok {
		t.Fatal("default TeleAI image provider missing")
	}
	if imgProfile.BaseURL != "https://api-maas.teleai.com.cn" ||
		imgProfile.SubmitPath != "/aipaas/mllm/v1/aiGeneratedImage/multimodal" ||
		imgProfile.QueryPath != "/aipaas/lm/v1/asyncResult/query" ||
		imgProfile.FileBaseURL != "https://api-maas.teleai.com.cn/aipaas-file/lm" ||
		imgProfile.TaskID != 10001 {
		t.Fatalf("default TeleAI image profile mismatch: %+v", imgProfile)
	}
	if img.EffectiveTimeoutSeconds() != 600 {
		t.Fatalf("image timeout = %d, want 600", img.EffectiveTimeoutSeconds())
	}
	if img.EffectivePollIntervalSeconds() != 3 {
		t.Fatalf("image poll interval = %d, want 3", img.EffectivePollIntervalSeconds())
	}
	if img.EffectiveDownloadTimeoutSeconds() != 120 {
		t.Fatalf("image download timeout = %d, want 120", img.EffectiveDownloadTimeoutSeconds())
	}
	agnesProfile, ok := img.Providers[ImageProviderAgnes]
	if !ok {
		t.Fatal("default Agnes image provider missing")
	}
	if agnesProfile.BaseURL != "https://apihub.agnes-ai.cn" ||
		agnesProfile.SubmitPath != "/v1/images/generations" ||
		agnesProfile.Model != "agnes-image-2.5-flash" ||
		agnesProfile.Size != "2K" {
		t.Fatalf("default Agnes image profile mismatch: %+v", agnesProfile)
	}

	asr := cfg.Tools.TranscribeAudio
	if asr.ActiveProvider != ASRProviderTeleAI {
		t.Fatalf("transcribe_audio active_provider = %q", asr.ActiveProvider)
	}
	if !asr.AutoTranscribeInbound {
		t.Fatal("auto_transcribe_inbound should default to true")
	}
	asrProfile, ok := asr.Providers[ASRProviderTeleAI]
	if !ok {
		t.Fatal("default TeleAI ASR provider missing")
	}
	if asrProfile.ShortPath != "/aipaas/voice/v1/asr/short" ||
		asrProfile.Model != "短语音识别(2202011)" {
		t.Fatalf("default TeleAI ASR profile mismatch: %+v", asrProfile)
	}
	if asr.EffectiveTimeoutSeconds() != 600 {
		t.Fatalf("asr timeout = %d, want 600", asr.EffectiveTimeoutSeconds())
	}
	if asr.EffectivePollIntervalSeconds() != 2 {
		t.Fatalf("asr poll interval = %d, want 2", asr.EffectivePollIntervalSeconds())
	}
}

func TestMediaToolScopeUpdate(t *testing.T) {
	cfg := DefaultConfig()
	if err := cfg.Tools.SetToolChatScope("generate_image", false, true); err != nil {
		t.Fatalf("SetToolChatScope(generate_image): %v", err)
	}
	if !cfg.Tools.IsToolEnabled("generate_image") {
		t.Fatal("generate_image should be enabled after group scope enabled")
	}
	private, group, _ := cfg.Tools.ChatScopeForTool("generate_image")
	if private || !group {
		t.Fatalf("generate_image scope = private:%v group:%v", private, group)
	}
	if err := cfg.Tools.SetToolChatScope("transcribe_audio", true, false); err != nil {
		t.Fatalf("SetToolChatScope(transcribe_audio): %v", err)
	}
	if !cfg.Tools.ToolAllowsChat("transcribe_audio", "private") {
		t.Fatal("transcribe_audio should allow private chat")
	}
	if cfg.Tools.ToolAllowsChat("transcribe_audio", "group") {
		t.Fatal("transcribe_audio should deny group chat when only private enabled")
	}
}

func TestMediaToolLegacyConfigLoads(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	legacy := `{"version":3,"tools":{"web":{"enabled":true}}}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig(): %v", err)
	}
	if cfg.Tools.IsToolEnabled("generate_image") || cfg.Tools.IsToolEnabled("transcribe_audio") {
		t.Fatal("legacy config must keep media tools disabled")
	}
	if cfg.Tools.GenerateImage.ActiveProvider != ImageProviderTeleAI {
		t.Fatalf("missing default image provider for legacy config: %q", cfg.Tools.GenerateImage.ActiveProvider)
	}
	if cfg.Tools.GenerateImage.Providers[ImageProviderTeleAI].BaseURL == "" {
		t.Fatal("legacy config must inherit default TeleAI image provider profile")
	}
}

func TestMediaToolCredentialsGoToSecurityFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	const (
		imageKey = "sk-image-security-test"
		asrKey   = "sk-asr-security-test"
		appID    = "app-id-test"
	)

	cfg := DefaultConfig()
	cfg.Tools.GenerateImage.Providers[ImageProviderTeleAI] = GenerateImageProviderConfig{
		BaseURL:                "https://api.example.test",
		SubmitPath:             "/submit",
		QueryPath:              "/query",
		FileBaseURL:            "https://files.example.test",
		Model:                  "Xing-Image2.0",
		TaskID:                 10001,
		TimeoutSeconds:         600,
		PollIntervalSeconds:    3,
		DownloadTimeoutSeconds: 120,
		APIKey:                 *NewSecureString(imageKey),
		AppID:                  *NewSecureString(appID),
	}
	cfg.Tools.TranscribeAudio.Providers[ASRProviderTeleAI] = TranscribeAudioProviderConfig{
		BaseURL:        "https://api.example.test",
		ShortPath:      "/short",
		Model:          "短语音识别(2202011)",
		TimeoutSeconds: 600,
		APIKey:         *NewSecureString(asrKey),
	}
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatalf("SaveConfig(): %v", err)
	}

	configData, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(config): %v", err)
	}
	for _, secret := range []string{imageKey, asrKey, appID} {
		if strings.Contains(string(configData), secret) {
			t.Fatalf("config.json must not contain secret %q", secret)
		}
	}

	securityPath := filepath.Join(dir, SecurityConfigFile)
	securityData, err := os.ReadFile(securityPath)
	if err != nil {
		t.Fatalf("ReadFile(security): %v", err)
	}
	for _, secret := range []string{imageKey, asrKey, appID} {
		if !strings.Contains(string(securityData), secret) {
			t.Fatalf("security file missing secret %q:\n%s", secret, securityData)
		}
	}
	info, err := os.Stat(securityPath)
	if err != nil {
		t.Fatalf("Stat(security): %v", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("security file permissions = %o, want no group/other access", info.Mode().Perm())
	}

	loaded, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig(): %v", err)
	}
	imgProfile := loaded.Tools.GenerateImage.Providers[ImageProviderTeleAI]
	if imgProfile.APIKey.String() != imageKey {
		t.Fatalf("loaded image API key mismatch: got %q", imgProfile.APIKey.String())
	}
	if imgProfile.AppID.String() != appID {
		t.Fatalf("loaded image app_id mismatch: got %q", imgProfile.AppID.String())
	}
	if imgProfile.BaseURL != "https://api.example.test" ||
		imgProfile.SubmitPath != "/submit" ||
		imgProfile.QueryPath != "/query" ||
		imgProfile.FileBaseURL != "https://files.example.test" ||
		imgProfile.TaskID != 10001 {
		t.Fatalf("non-sensitive image settings were lost: %+v", imgProfile)
	}
	asrProfile := loaded.Tools.TranscribeAudio.Providers[ASRProviderTeleAI]
	if asrProfile.APIKey.String() != asrKey {
		t.Fatalf("loaded ASR API key mismatch: got %q", asrProfile.APIKey.String())
	}
	if asrProfile.BaseURL != "https://api.example.test" ||
		asrProfile.ShortPath != "/short" {
		t.Fatalf("non-sensitive ASR settings were lost: %+v", asrProfile)
	}
}

func TestTranscribeAudioLegacyFileLinkConfigLoads(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	legacy := `{"version":3,"tools":{"transcribe_audio":{"enabled":true,"active_provider":"teleai","providers":{"teleai":{"base_url":"https://api.example.test","file_path":"/aipaas/voice/v1/xingAsrNostreaming/llm-filetrans","query_path":"/aipaas/lm/v1/asyncResult/query","stream_path":"/aipaas/voice/v1/xingAsrStreaming/llm-asr","public_base_url":"https://bot.example.test","timeout_seconds":600,"poll_interval_seconds":2}}}}}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig(): %v", err)
	}
	profile := cfg.Tools.TranscribeAudio.Providers[ASRProviderTeleAI]
	if profile.FilePath == "" || profile.QueryPath == "" || profile.PublicBaseURL == "" {
		t.Fatalf("legacy 1.2.6 fields must remain loadable: %+v", profile)
	}
}
