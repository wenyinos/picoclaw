package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestZhihuToolsEnabledByDefault(t *testing.T) {
	cfg := DefaultConfig()
	for name, enabled := range map[string]bool{
		"knowledge": cfg.Tools.ZhihuKnowledge.Enabled,
		"tools":     cfg.Tools.ZhihuTools.Enabled,
		"search":    cfg.Tools.ZhihuSiteSearch.Enabled,
		"hotlist":   cfg.Tools.ZhihuHotlist.Enabled,
		"zhida":     cfg.Tools.ZhihuZhida.Enabled,
	} {
		if !enabled {
			t.Fatalf("Zhihu %s must be enabled by default", name)
		}
	}
	for name, wantGroup := range map[string]bool{
		"zhihu_knowledge":   false,
		"zhihu_tools":       false,
		"zhihu_site_search": true,
		"zhihu_hotlist":     true,
		"zhihu_zhida":       true,
	} {
		private, group, locked := cfg.Tools.ChatScopeForTool(name)
		if !private || group != wantGroup {
			t.Fatalf("%s scope = private:%t group:%t, want private:true group:%t", name, private, group, wantGroup)
		}
		if !wantGroup && !locked {
			t.Fatalf("%s group switch must be locked off", name)
		}
	}
	if got := cfg.Tools.ZhihuAPI.EffectiveBaseURL(); got != "https://developer.zhihu.com" {
		t.Fatalf("Zhihu API base URL = %q", got)
	}
	if cfg.ZhihuAccessSecret() != "" {
		t.Fatal("default Zhihu Access Secret must be empty")
	}
}

func TestZhihuAPIConfigNormalizesToOrigin(t *testing.T) {
	cases := map[string]string{
		"":                             "https://developer.zhihu.com",
		"https://developer.zhihu.com/": "https://developer.zhihu.com",
		"https://developer.zhihu.com/api/v1/content/global_search": "https://developer.zhihu.com",
		"http://127.0.0.1:8080/proxy/zhihu":                        "http://127.0.0.1:8080",
	}
	for in, want := range cases {
		cfg := ZhihuAPIConfig{BaseURL: in}
		if got := cfg.EffectiveBaseURL(); got != want {
			t.Fatalf("EffectiveBaseURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestZhihuAccessSecretReusesSearchCredential(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Tools.Web.ZhihuSearch.AccessSecret = *NewSecureString("shared-secret")
	if got := cfg.ZhihuAccessSecret(); got != "shared-secret" {
		t.Fatalf("ZhihuAccessSecret() = %q", got)
	}
}

func TestZhihuToolsConfigIsSet(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Tools.ZhihuKnowledge.Enabled = true
	cfg.Tools.ZhihuTools.Enabled = true
	cfg.Tools.ZhihuSiteSearch.Enabled = true
	cfg.Tools.ZhihuHotlist.Enabled = true
	cfg.Tools.ZhihuZhida.Enabled = true
	for _, name := range []string{
		"zhihu_knowledge", "zhihu_tools", "zhihu_site_search", "zhihu_hotlist", "zhihu_zhida",
	} {
		if !cfg.Tools.IsToolEnabled(name) {
			t.Fatalf("%s switch not reflected in IsToolEnabled", name)
		}
	}
}

func TestLoadConfig_LegacyWithoutZhihuToolsUsesEnabledDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	raw := `{"version":3,"memory":{"enabled":true,"db_path":"memory/memory.db","budget_tokens":1200,"auto_extract":true,"inject_fictional":false,"review_required":true}}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !cfg.Tools.ZhihuKnowledge.Enabled || !cfg.Tools.ZhihuTools.Enabled ||
		!cfg.Tools.ZhihuSiteSearch.Enabled || !cfg.Tools.ZhihuHotlist.Enabled || !cfg.Tools.ZhihuZhida.Enabled {
		t.Fatal("legacy config must receive the enabled Zhihu defaults")
	}
	if _, group, locked := cfg.Tools.ChatScopeForTool("zhihu_knowledge"); group || !locked {
		t.Fatal("zhihu_knowledge must stay private-only for legacy configs")
	}
	if got := cfg.Tools.ZhihuAPI.EffectiveBaseURL(); got != "https://developer.zhihu.com" {
		t.Fatalf("legacy config base URL = %q", got)
	}
}
