package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBilibiliXiaohongshuDisabledByDefault(t *testing.T) {
	cfg := DefaultConfig()
	for _, name := range []string{"bilibili", "xiaohongshu"} {
		if cfg.Tools.IsToolEnabled(name) {
			t.Fatalf("%s must be disabled by default", name)
		}
		if err := cfg.Tools.SetToolChatScope(name, true, false); err != nil {
			t.Fatalf("%s SetToolChatScope: %v", name, err)
		}
		if !cfg.Tools.IsToolEnabled(name) {
			t.Fatalf("%s must be enabled after enabling private scope", name)
		}
		if err := cfg.Tools.SetToolChatScope(name, true, true); err != nil {
			t.Fatalf("%s SetToolChatScope group: %v", name, err)
		}
		private, group, locked := cfg.Tools.ChatScopeForTool(name)
		if !private || !group || locked {
			t.Fatalf("%s scope = private:%t group:%t locked:%t, want true/true/false", name, private, group, locked)
		}
	}
}

func TestLoadConfig_LegacyConfigKeepsBilibiliXiaohongshuDisabled(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	raw := `{"version":3,"memory":{"enabled":true,"db_path":"memory/memory.db","budget_tokens":1200}}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Tools.Bilibili.Enabled || cfg.Tools.Xiaohongshu.Enabled {
		t.Fatal("legacy config must keep bilibili/xiaohongshu disabled")
	}
}
