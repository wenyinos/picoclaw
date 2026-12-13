package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLegacySilkVoiceFieldsStillLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	raw := `{
		"version": 3,
		"channel_list": {
			"qq": {
				"enabled": false,
				"type": "qq",
				"settings": {
					"app_id": "app",
					"app_secret": "secret",
					"voice_silk_enabled": true,
					"voice_max_seconds": 15
				}
			},
			"weixin": {
				"enabled": false,
				"type": "weixin",
				"settings": {
					"token": "token",
					"voice_silk_enabled": true,
					"voice_max_seconds": 30
				}
			}
		}
	}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("legacy SILK config must still load: %v", err)
	}
	for _, channelType := range []string{ChannelQQ, ChannelWeixin} {
		bc := cfg.Channels.GetByType(channelType)
		if bc == nil {
			t.Fatalf("%s channel missing", channelType)
		}
		if _, err := bc.GetDecoded(); err != nil {
			t.Fatalf("%s settings decode: %v", channelType, err)
		}
	}
}
