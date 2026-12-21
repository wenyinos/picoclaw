package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
)

func TestHandleUpdateToolChatScope(t *testing.T) {
	configPath, cleanup := setupOAuthTestEnv(t)
	defer cleanup()
	h := NewHandler(configPath)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	put := func(tool string, body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/api/tools/"+tool+"/state", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		mux.ServeHTTP(rec, req)
		return rec
	}

	rec := put("write_file", map[string]any{"private_enabled": true, "group_enabled": false})
	if rec.Code != http.StatusOK {
		t.Fatalf("write_file scope status = %d: %s", rec.Code, rec.Body.String())
	}
	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Tools.WriteFile.Enabled {
		t.Fatal("private-only scope must keep write_file enabled")
	}
	private, group, _ := cfg.Tools.ChatScopeForTool("write_file")
	if !private || group {
		t.Fatalf("write_file scope = private:%t group:%t", private, group)
	}

	// A hard private-only tool rejects enabling its group switch.
	rec = put("exec", map[string]any{"private_enabled": true, "group_enabled": true})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("exec group scope status = %d, want 400", rec.Code)
	}

	// MCP discovery is private-only and persists through the MCP scope.
	rec = put("tool_search_tool_bm25", map[string]any{"private_enabled": true, "group_enabled": false})
	if rec.Code != http.StatusOK {
		t.Fatalf("mcp discovery scope status = %d: %s", rec.Code, rec.Body.String())
	}
	cfg, err = config.LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	_, group, locked := cfg.Tools.ChatScopeForTool("tool_search_tool_bm25")
	if group || !locked {
		t.Fatalf("mcp discovery scope group:%t locked:%t, want false/true", group, locked)
	}
}

func TestHandleUpdateToolStateLegacyEnabled(t *testing.T) {
	configPath, cleanup := setupOAuthTestEnv(t)
	defer cleanup()
	h := NewHandler(configPath)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/tools/read_file/state",
		bytes.NewReader([]byte(`{"enabled":false}`)))
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("legacy state status = %d: %s", rec.Code, rec.Body.String())
	}
	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tools.ReadFile.Enabled {
		t.Fatal("legacy enabled=false must disable read_file")
	}
}

func TestToolCatalogAndSignatureIncludeLoadImageAndToggles(t *testing.T) {
	configPath, cleanup := setupOAuthTestEnv(t)
	defer cleanup()
	h := NewHandler(configPath)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/tools", nil)
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/tools status = %d: %s", rec.Code, rec.Body.String())
	}
	var list toolSupportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	found := make(map[string]toolSupportItem, len(list.Tools))
	for _, item := range list.Tools {
		found[item.Name] = item
	}
	if _, ok := found["load_image"]; !ok {
		t.Fatal("GET /api/tools missing load_image card")
	}
	for _, name := range []string{"zhihu_site_search", "zhihu_hotlist", "zhihu_zhida"} {
		item, ok := found[name]
		if !ok {
			t.Fatalf("GET /api/tools missing %s card", name)
		}
		if bytes.Contains([]byte(item.Description), []byte("private chats only")) {
			t.Fatalf("%s description should not claim private chats only: %q", name, item.Description)
		}
	}

	beforeCfg, err := config.LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	beforeSig := computeConfigSignature(beforeCfg)

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/tools/load_image/state",
		bytes.NewReader([]byte(`{"enabled":false}`)))
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/tools/load_image/state status = %d: %s", rec.Code, rec.Body.String())
	}
	afterCfg, err := config.LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if afterCfg.Tools.LoadImage.Enabled {
		t.Fatal("load_image should be disabled after PUT")
	}
	if computeConfigSignature(afterCfg) == beforeSig {
		t.Fatal("toggling load_image must change computeConfigSignature")
	}

	toggles := []struct {
		name   string
		mutate func(*config.Config)
	}{
		{"load_image", func(c *config.Config) { c.Tools.LoadImage.Enabled = !c.Tools.LoadImage.Enabled }},
		{"send_tts", func(c *config.Config) { c.Tools.SendTTS.Enabled = !c.Tools.SendTTS.Enabled }},
		{"serial", func(c *config.Config) { c.Tools.Serial.Enabled = !c.Tools.Serial.Enabled }},
		{"skills", func(c *config.Config) { c.Tools.Skills.Enabled = !c.Tools.Skills.Enabled }},
		{"subagent", func(c *config.Config) { c.Tools.Subagent.Enabled = !c.Tools.Subagent.Enabled }},
	}
	for _, tc := range toggles {
		base := config.DefaultConfig()
		baseSig := computeConfigSignature(base)
		tc.mutate(base)
		if computeConfigSignature(base) == baseSig {
			t.Fatalf("changing %s enabled flag must change computeConfigSignature", tc.name)
		}
	}
}
