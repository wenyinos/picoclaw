package api

import (
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
)

func zhihuToolItem(t *testing.T, cfg *config.Config, name string) toolSupportItem {
	t.Helper()
	for _, item := range buildToolSupport(cfg) {
		if item.Name == name {
			return item
		}
	}
	t.Fatalf("tool %q missing from catalog", name)
	return toolSupportItem{}
}

var zhihuToolNames = []string{
	"zhihu_knowledge", "zhihu_tools", "zhihu_site_search", "zhihu_hotlist", "zhihu_zhida",
}

func enableZhihuTools(cfg *config.Config) {
	cfg.Tools.ZhihuKnowledge.Enabled = true
	cfg.Tools.ZhihuTools.Enabled = true
	cfg.Tools.ZhihuSiteSearch.Enabled = true
	cfg.Tools.ZhihuHotlist.Enabled = true
	cfg.Tools.ZhihuZhida.Enabled = true
}

func TestZhihuToolsCatalogDefaultScopes(t *testing.T) {
	cfg := config.DefaultConfig()
	for name, wantGroup := range map[string]bool{
		"zhihu_knowledge":   false,
		"zhihu_tools":       false,
		"zhihu_site_search": true,
		"zhihu_hotlist":     true,
		"zhihu_zhida":       true,
	} {
		item := zhihuToolItem(t, cfg, name)
		if item.Status != "blocked" || item.ReasonCode != "requires_access_secret" {
			t.Fatalf("%s = %#v, want blocked without a secret", name, item)
		}
		if !item.PrivateEnabled || item.GroupEnabled != wantGroup {
			t.Fatalf("%s scope = %+v, want private:true group:%t", name, item, wantGroup)
		}
		if !wantGroup && !item.GroupLocked {
			t.Fatalf("%s group switch must be locked off", name)
		}
	}
}

func TestZhihuToolsBlockedWithoutAccessSecret(t *testing.T) {
	cfg := config.DefaultConfig()
	enableZhihuTools(cfg)
	for _, name := range zhihuToolNames {
		item := zhihuToolItem(t, cfg, name)
		if item.Status != "blocked" || item.ReasonCode != "requires_access_secret" {
			t.Fatalf("%s = %#v, want blocked/requires_access_secret", name, item)
		}
	}
}

func TestZhihuToolsEnabledWithSharedSecret(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Tools.Web.ZhihuSearch.AccessSecret = *config.NewSecureString("shared-secret")
	enableZhihuTools(cfg)
	for _, name := range zhihuToolNames {
		item := zhihuToolItem(t, cfg, name)
		if item.Status != "enabled" {
			t.Fatalf("%s = %#v, want enabled", name, item)
		}
	}
}

func TestApplyZhihuToolState(t *testing.T) {
	cfg := config.DefaultConfig()
	for _, name := range zhihuToolNames {
		if err := applyToolState(cfg, name, true); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if !cfg.Tools.ZhihuKnowledge.Enabled || !cfg.Tools.ZhihuTools.Enabled ||
		!cfg.Tools.ZhihuSiteSearch.Enabled || !cfg.Tools.ZhihuHotlist.Enabled ||
		!cfg.Tools.ZhihuZhida.Enabled {
		t.Fatal("applyToolState did not enable all Zhihu tools")
	}
}

func TestZhihuConfigSignatureTracksSwitchAndBaseURL(t *testing.T) {
	cfg := config.DefaultConfig()
	base := computeConfigSignature(cfg)
	if err := cfg.Tools.SetToolChatScope("zhihu_site_search", true, false); err != nil {
		t.Fatal(err)
	}
	changed := computeConfigSignature(cfg)
	if base == changed {
		t.Fatal("changing zhihu_site_search group scope did not change the config signature")
	}
	cfg.Tools.ZhihuAPI.BaseURL = "https://example.invalid"
	moved := computeConfigSignature(cfg)
	if moved == changed {
		t.Fatal("changing the Zhihu base URL did not change the config signature")
	}
}
