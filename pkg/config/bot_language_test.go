package config

import "testing"

func TestDefaultBotLanguageChinese(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Agents.Defaults.BotLanguage != "zh" {
		t.Fatalf("BotLanguage = %q, want zh", cfg.Agents.Defaults.BotLanguage)
	}
}

func TestQQVoiceLimits(t *testing.T) {
	cases := map[int]int{0: 60, 5: 5, 15: 15, 30: 30, 60: 60, 120: 60, -1: 60}
	for input, want := range cases {
		got := (&QQSettings{VoiceMaxSeconds: input}).EffectiveVoiceMaxSeconds()
		if got != want {
			t.Fatalf("QQ VoiceMaxSeconds(%d) = %d, want %d", input, got, want)
		}
		got = (&WeixinSettings{VoiceMaxSeconds: input}).EffectiveVoiceMaxSeconds()
		if got != want {
			t.Fatalf("Weixin VoiceMaxSeconds(%d) = %d, want %d", input, got, want)
		}
	}
}
