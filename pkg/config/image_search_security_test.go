package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSecurityConfigPreservesImageSearchSettings(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Tools.Web.SerpAPI.Enabled = true
	cfg.Tools.Web.SerpAPI.BaseURL = "https://example.test/serp"
	cfg.Tools.Web.SerpAPI.MaxResults = 8

	securityPath := filepath.Join(t.TempDir(), SecurityConfigFile)
	security := `web:
  serpapi:
    api_key: "serp-secret"
`
	if err := os.WriteFile(securityPath, []byte(security), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := loadSecurityConfig(cfg, securityPath); err != nil {
		t.Fatalf("loadSecurityConfig: %v", err)
	}

	if cfg.Tools.Web.SerpAPI.APIKey.String() != "serp-secret" {
		t.Fatalf("SerpAPI key = %q", cfg.Tools.Web.SerpAPI.APIKey.String())
	}
	if !cfg.Tools.Web.SerpAPI.Enabled ||
		cfg.Tools.Web.SerpAPI.BaseURL != "https://example.test/serp" ||
		cfg.Tools.Web.SerpAPI.MaxResults != 8 {
		t.Fatalf("SerpAPI settings were overwritten: %#v", cfg.Tools.Web.SerpAPI)
	}
}
