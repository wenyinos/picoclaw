package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfig_VoiceDefaultsDisabledAndLegacyCompatible(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	raw := `{
		"version": 3,
		"channel_list": {
			"qq": {
				"enabled": true,
				"type": "qq",
				"settings": {
					"app_id": "legacy-app",
					"app_secret": "legacy-secret"
				}
			}
		},
		"tools": {
			"send_tts": {
				"enabled": false
			}
		}
	}`
	if err := os.WriteFile(configPath, []byte(raw), 0o600); err != nil {
		t.Fatalf("WriteFile(): %v", err)
	}
	cfg, err := LoadConfig(configPath)
	if err != nil {
		t.Fatalf("LoadConfig(): %v", err)
	}
	if cfg.Voice.TTS.ActiveProvider != "" || len(cfg.Voice.TTS.Providers) != 0 {
		t.Fatalf("legacy config must not activate direct voice providers: %+v", cfg.Voice.TTS)
	}
	if cfg.Channels["qq"].VoiceEnabled {
		t.Fatal("legacy channel voice_enabled must default to false")
	}
	if cfg.Tools.IsToolEnabled("send_tts") {
		t.Fatal("explicit send_tts=false must be respected")
	}
}

func TestConfigExample_VoiceSettingsLoad(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "config", "config.example.json"))
	if err != nil {
		t.Fatalf("ReadFile(config.example.json): %v", err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("Unmarshal(config.example.json): %v", err)
	}
	if cfg.Voice.TTS.ActiveProvider != "mimo" {
		t.Fatalf("active_provider = %q", cfg.Voice.TTS.ActiveProvider)
	}
	if got := cfg.Voice.TTS.Providers["qwen-audio-tts"].BaseURL; got != "https://dashscope.aliyuncs.com/compatible-mode/v1" {
		t.Fatalf("Qwen base_url = %q", got)
	}
	if cfg.Channels["qq"].VoiceEnabled {
		t.Fatal("example QQ voice_enabled must remain false")
	}
}

func TestSaveConfig_VoiceAPIKeysGoToSecurityFile(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	const secret = "sk-voice-security-test"

	cfg := DefaultConfig()
	cfg.Voice.TTS = VoiceTTSConfig{
		ActiveProvider: "mimo",
		Providers: map[string]VoiceTTSProviderConfig{
			"mimo": {
				BaseURL:      "https://api.xiaomimimo.com/v1",
				Model:        "mimo-v2.5-tts",
				DefaultMode:  "preset",
				DefaultVoice: "mimo_default",
				APIKey:       *NewSecureString(secret),
			},
		},
	}
	if err := SaveConfig(configPath, cfg); err != nil {
		t.Fatalf("SaveConfig(): %v", err)
	}

	configData, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("ReadFile(config): %v", err)
	}
	if strings.Contains(string(configData), secret) {
		t.Fatal("config.json must not contain the voice API key")
	}

	securityPath := filepath.Join(dir, SecurityConfigFile)
	securityData, err := os.ReadFile(securityPath)
	if err != nil {
		t.Fatalf("ReadFile(security): %v", err)
	}
	if !strings.Contains(string(securityData), secret) {
		t.Fatalf("security file does not contain the voice API key:\n%s", securityData)
	}
	info, err := os.Stat(securityPath)
	if err != nil {
		t.Fatalf("Stat(security): %v", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("security file permissions = %o, want no group/other access", info.Mode().Perm())
	}

	loaded, err := LoadConfig(configPath)
	if err != nil {
		t.Fatalf("LoadConfig(): %v", err)
	}
	profile := loaded.Voice.TTS.Providers["mimo"]
	if got := profile.APIKey.String(); got != secret {
		t.Fatalf("loaded API key mismatch: got %q", got)
	}
	if profile.BaseURL != "https://api.xiaomimimo.com/v1" || profile.Model != "mimo-v2.5-tts" {
		t.Fatalf("non-sensitive voice fields were lost: %+v", profile)
	}
	if loaded.Channels == nil {
		t.Fatal("channel list must remain initialized")
	}
}

func TestVoiceProviderPrivateHostOptionsLoadAndLegacyDefault(t *testing.T) {
	dir := t.TempDir()
	legacyPath := filepath.Join(dir, "legacy.json")
	legacy := `{"version":3,"voice":{"tts":{"active_provider":"qwen-audio-tts","providers":{"qwen-audio-tts":{"base_url":"https://dashscope.aliyuncs.com/compatible-mode/v1","model":"qwen-audio-3.1-tts-flash","default_voice":"longanhuan_v3.1"}}}}}`
	if err := os.WriteFile(legacyPath, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(legacyPath)
	if err != nil {
		t.Fatalf("legacy LoadConfig: %v", err)
	}
	profile := cfg.Voice.TTS.Providers["qwen-audio-tts"]
	if profile.AllowPrivateHosts || len(profile.PrivateHostWhitelist) != 0 {
		t.Fatalf("legacy profile must default to no private download access: %+v", profile)
	}

	newPath := filepath.Join(dir, "new.json")
	raw := `{"version":3,"voice":{"tts":{"active_provider":"qwen-audio-tts","providers":{"qwen-audio-tts":{"base_url":"https://dashscope.aliyuncs.com/compatible-mode/v1","model":"qwen-audio-3.1-tts-flash","default_voice":"longanhuan_v3.1","private_host_whitelist":["127.0.0.1","10.0.0.0/8"]}}}}}`
	if err := os.WriteFile(newPath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadConfig(newPath)
	if err != nil {
		t.Fatalf("new LoadConfig: %v", err)
	}
	profile = cfg.Voice.TTS.Providers["qwen-audio-tts"]
	if len(profile.PrivateHostWhitelist) != 2 || profile.PrivateHostWhitelist[0] != "127.0.0.1" {
		t.Fatalf("private_host_whitelist = %#v", profile.PrivateHostWhitelist)
	}
}
