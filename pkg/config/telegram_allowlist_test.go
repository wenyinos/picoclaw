package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTelegramAllowlistSettingsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	raw := `{
		"version": 3,
		"channel_list": {
			"telegram": {
				"enabled": false,
				"type": "telegram",
				"allow_from": ["100"],
				"settings": {
					"token": "123456:test",
					"dm_allow_from": ["101", 102],
					"group_allow_from": ["-100200", "-100201"],
					"command_allow_from": ["telegram:103"]
				}
			}
		}
	}`
	if err := os.WriteFile(configPath, []byte(raw), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	cfg, err := LoadConfig(configPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	bc := cfg.Channels.GetByType(ChannelTelegram)
	if bc == nil {
		t.Fatal("telegram channel missing")
	}
	decoded, err := bc.GetDecoded()
	if err != nil {
		t.Fatalf("GetDecoded: %v", err)
	}
	tg, ok := decoded.(*TelegramSettings)
	if !ok {
		t.Fatalf("decoded type = %T", decoded)
	}

	if got := []string(tg.DMAllowFrom); len(got) != 2 || got[0] != "101" || got[1] != "102" {
		t.Fatalf("DMAllowFrom = %#v", tg.DMAllowFrom)
	}
	if got := []string(tg.GroupAllowFrom); len(got) != 2 || got[0] != "-100200" || got[1] != "-100201" {
		t.Fatalf("GroupAllowFrom = %#v", tg.GroupAllowFrom)
	}
	if got := []string(tg.CommandAllowFrom); len(got) != 1 || got[0] != "telegram:103" {
		t.Fatalf("CommandAllowFrom = %#v", tg.CommandAllowFrom)
	}
}

func TestTelegramAllowlistLegacyConfigStillLoads(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	raw := `{
		"version": 3,
		"channel_list": {
			"telegram": {
				"enabled": false,
				"type": "telegram",
				"allow_from": ["200"],
				"settings": {
					"token": "123456:test"
				}
			}
		}
	}`
	if err := os.WriteFile(configPath, []byte(raw), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	cfg, err := LoadConfig(configPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	bc := cfg.Channels.GetByType(ChannelTelegram)
	if bc == nil {
		t.Fatal("telegram channel missing")
	}
	decoded, err := bc.GetDecoded()
	if err != nil {
		t.Fatalf("GetDecoded: %v", err)
	}
	tg, ok := decoded.(*TelegramSettings)
	if !ok {
		t.Fatalf("decoded type = %T", decoded)
	}
	if len(tg.DMAllowFrom) != 0 || len(tg.GroupAllowFrom) != 0 || len(tg.CommandAllowFrom) != 0 {
		t.Fatalf("legacy config gained scoped allowlists: %#v %#v %#v",
			tg.DMAllowFrom, tg.GroupAllowFrom, tg.CommandAllowFrom)
	}
	if len(bc.AllowFrom) != 1 || bc.AllowFrom[0] != "200" {
		t.Fatalf("AllowFrom = %#v", bc.AllowFrom)
	}
}
