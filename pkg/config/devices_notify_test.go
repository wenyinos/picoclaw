package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfig_DevicesNotificationFieldsAndLegacyCompat(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "legacy.json")
	if err := os.WriteFile(legacy, []byte(`{"version":3,"devices":{"enabled":true,"monitor_usb":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(legacy)
	if err != nil {
		t.Fatalf("legacy devices config rejected: %v", err)
	}
	if cfg.Devices.NotifyChannel != "" || cfg.Devices.NotifyChatID != "" || cfg.Devices.RevealSerial {
		t.Fatalf("legacy defaults changed: %+v", cfg.Devices)
	}
	configured := filepath.Join(dir, "configured.json")
	raw := `{"version":3,"devices":{"enabled":true,"notes":"x","notify_channel":"telegram",` +
		`"notify_chat_id":"user-1","reveal_serial":false}}`
	// Unknown field "notes" must still be rejected.
	if err := os.WriteFile(configured, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(configured); err == nil {
		t.Fatal("unknown field must be rejected")
	}
	raw = `{"version":3,"devices":{"enabled":true,"notify_channel":"telegram",` +
		`"notify_chat_id":"user-1","reveal_serial":true}}`
	if err := os.WriteFile(configured, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadConfig(configured)
	if err != nil {
		t.Fatalf("new devices fields rejected: %v", err)
	}
	if cfg.Devices.NotifyChannel != "telegram" || cfg.Devices.NotifyChatID != "user-1" || !cfg.Devices.RevealSerial {
		t.Fatalf("devices config = %+v", cfg.Devices)
	}
}
