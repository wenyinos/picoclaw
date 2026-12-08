package config

import "testing"

func TestDefaultExecSecurityPolicy(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Tools.Exec.AllowRemote != true {
		t.Fatalf("AllowRemote = %v, want true", cfg.Tools.Exec.AllowRemote)
	}
	if len(cfg.Tools.Exec.AllowedChatKinds) != 1 || cfg.Tools.Exec.AllowedChatKinds[0] != "private" {
		t.Fatalf("AllowedChatKinds = %v, want [private]", cfg.Tools.Exec.AllowedChatKinds)
	}
	if cfg.Tools.Exec.Isolation != "preferred" {
		t.Fatalf("Isolation = %q, want preferred", cfg.Tools.Exec.Isolation)
	}
	if !cfg.Tools.Exec.AllowNetwork {
		t.Fatal("AllowNetwork = false, want true")
	}
}

func TestDefaultRunProgramSecurityPolicy(t *testing.T) {
	cfg := DefaultConfig()
	if !cfg.Tools.RunProgram.Enabled {
		t.Fatal("RunProgram.Enabled = false, want true")
	}
	if len(cfg.Tools.RunProgram.AllowedChatKinds) != 1 || cfg.Tools.RunProgram.AllowedChatKinds[0] != "private" {
		t.Fatalf("RunProgram.AllowedChatKinds = %v, want [private]", cfg.Tools.RunProgram.AllowedChatKinds)
	}
	private, group := cfg.Tools.RunProgram.EffectiveChatScope()
	if !private || group {
		t.Fatalf("RunProgram scope = private:%t group:%t, want private only", private, group)
	}
	if cfg.Tools.RunProgram.Isolation != "preferred" {
		t.Fatalf("RunProgram.Isolation = %q, want preferred", cfg.Tools.RunProgram.Isolation)
	}
}

func TestValidateExecSecurityRejectsGroupAndPublic(t *testing.T) {
	for _, kind := range []string{"group", "public"} {
		cfg := DefaultConfig()
		cfg.Tools.Exec.AllowedChatKinds = FlexibleStringSlice{kind}
		if err := cfg.ValidateExecSecurity(); err == nil {
			t.Fatalf("ValidateExecSecurity() accepted %q", kind)
		}
	}
}

func TestValidateExecSecurityDefaultsLegacyConfigToPrivate(t *testing.T) {
	cfg, err := loadConfig([]byte(`{"version":3,"tools":{"exec":{"enabled":true}}}`))
	if err != nil {
		t.Fatalf("loadConfig() error = %v", err)
	}
	if err := cfg.ValidateExecSecurity(); err != nil {
		t.Fatalf("ValidateExecSecurity() error = %v", err)
	}
	if len(cfg.Tools.Exec.AllowedChatKinds) != 1 || cfg.Tools.Exec.AllowedChatKinds[0] != "private" {
		t.Fatalf("legacy AllowedChatKinds = %v, want [private]", cfg.Tools.Exec.AllowedChatKinds)
	}
}

func TestValidateExecSecurityMaintenancePaths(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Tools.Exec.MaintenancePaths = []string{"relative/path"}
	if err := cfg.ValidateExecSecurity(); err == nil {
		t.Fatal("relative maintenance path accepted")
	}
	cfg.Tools.Exec.MaintenancePaths = []string{"/"}
	if err := cfg.ValidateExecSecurity(); err == nil {
		t.Fatal("root maintenance path accepted")
	}
}
