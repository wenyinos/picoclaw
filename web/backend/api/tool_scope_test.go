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
