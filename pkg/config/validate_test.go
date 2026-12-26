package config

import (
	"strings"
	"testing"
)

func TestValidate_ValidDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	if err := Validate(cfg); err != nil {
		t.Fatalf("expected default config to be valid, got: %v", err)
	}
	if errs := ValidateAll(cfg); len(errs) != 0 {
		t.Fatalf("expected no validation errors, got: %v", errs)
	}
}

func TestValidate_NilConfig(t *testing.T) {
	err := Validate(nil)
	if err == nil {
		t.Fatal("expected error for nil config")
	}
	if !strings.Contains(err.Error(), "config is nil") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidate_InvalidFields(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Gateway.Port = 70000
	cfg.Agents.Defaults.BotLanguage = "xx"
	cfg.Session.DmScope = "invalid-scope"
	cfg.Agents.Defaults.MaxParallelTurns = 9
	cfg.Tools.Exec.Enabled = true
	cfg.Tools.Exec.EnableDenyPatterns = true
	cfg.Tools.Exec.CustomDenyPatterns = []string{"[invalid"}
	cfg.Tools.Exec.CustomAllowPatterns = []string{"(unclosed"}

	errs := ValidateAll(cfg)
	joined := strings.Join(errs, "\n")

	wantSubstrings := []string{
		"gateway.port",
		"bot_language",
		"session.dm_scope",
		"max_parallel_turns",
		"custom_deny_patterns[0]",
		"custom_allow_patterns[0]",
	}
	for _, want := range wantSubstrings {
		if !strings.Contains(joined, want) {
			t.Errorf("expected error containing %q, got:\n%s", want, joined)
		}
	}
}

func TestValidate_ChannelChecks(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Channels["tg-main"] = &Channel{
		Type:        ChannelTelegram,
		Enabled:     true,
		AgentID:     "nonexistent",
		DisplayName: strings.Repeat("a", 65),
		DMPolicy:    "invalid",
		Settings:    RawNode(`{"streaming":{"throttle_seconds":-1,"min_growth_chars":-2}}`),
	}
	cfg.Channels["ding"] = &Channel{
		Type:     ChannelDingTalk,
		Enabled:  false,
		Settings: RawNode(`{"reply_format":"xml"}`),
	}
	cfg.Channels["wecom-main"] = &Channel{
		Type:     ChannelWeCom,
		Enabled:  true,
		Settings: RawNode(`{}`),
	}

	errs := ValidateAll(cfg)
	joined := strings.Join(errs, "\n")

	wantSubstrings := []string{
		"agent_id",
		"alias must be 64 characters or fewer",
		"dm_policy",
		"streaming.throttle_seconds",
		"streaming.min_growth_chars",
		"reply_format",
		"channels.telegram.token",
		"channels.wecom.bot_id",
		"channels.wecom.secret",
	}
	for _, want := range wantSubstrings {
		if !strings.Contains(joined, want) {
			t.Errorf("expected error containing %q, got:\n%s", want, joined)
		}
	}
}

func TestValidate_ExecSecurityRejectsGroup(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Tools.Exec.AllowedChatKinds = FlexibleStringSlice{"group"}

	err := Validate(cfg)
	if err == nil {
		t.Fatal("expected error for group allowed_chat_kinds")
	}
	if !strings.Contains(err.Error(), "tools.exec.allowed_chat_kinds") {
		t.Fatalf("unexpected error: %v", err)
	}
}
