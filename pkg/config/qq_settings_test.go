package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfig_LegacyQQSettingsStillLoads(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	raw := `{
		"version": 3,
		"channel_list": {
			"qq": {
				"enabled": false,
				"type": "qq",
				"settings": {
					"app_id": "legacy-app",
					"app_secret": "legacy-secret"
				}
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
	qq := cfg.Channels["qq"]
	decoded, err := qq.GetDecoded()
	if err != nil {
		t.Fatalf("GetDecoded(): %v", err)
	}
	settings, ok := decoded.(*QQSettings)
	if !ok {
		t.Fatalf("decoded type = %T", decoded)
	}
	if settings.ReceiveAllGroupMessages || settings.NotifyGroupEvents {
		t.Fatalf("new QQ switches must default to false: %+v", settings)
	}
	if settings.QQWebhookMode() {
		t.Fatal("legacy config must use websocket transport")
	}
	if got := settings.QQWebhookPath(); got != "/webhook/qq" {
		t.Fatalf("QQWebhookPath() = %q", got)
	}
}

func TestQQSettings_WebhookOptions(t *testing.T) {
	settings := &QQSettings{Transport: " WebHook ", WebhookPath: "qq/hook"}
	if !settings.QQWebhookMode() {
		t.Fatal("transport should be case-insensitive")
	}
	if got := settings.QQWebhookPath(); got != "/qq/hook" {
		t.Fatalf("QQWebhookPath() = %q, want /qq/hook", got)
	}
}
