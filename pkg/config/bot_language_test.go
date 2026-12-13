package config

import "testing"

func TestDefaultBotLanguageChinese(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Agents.Defaults.BotLanguage != "zh" {
		t.Fatalf("BotLanguage = %q, want zh", cfg.Agents.Defaults.BotLanguage)
	}
}
