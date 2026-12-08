package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
)

func TestRunProgramToolCardAndState(t *testing.T) {
	configPath, cleanup := setupOAuthTestEnv(t)
	defer cleanup()

	h := NewHandler(configPath)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/tools", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var resp toolSupportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range resp.Tools {
		if item.Name == "run_program" {
			found = true
			if item.Status != "enabled" {
				t.Fatalf("run_program status = %q, want enabled", item.Status)
			}
			if !item.PrivateEnabled || item.GroupEnabled || !item.GroupLocked {
				t.Fatalf("run_program scope = %+v, want private-only locked", item)
			}
		}
	}
	if !found {
		t.Fatal("run_program tool card is missing")
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(
		http.MethodPut,
		"/api/tools/run_program/state",
		bytes.NewBufferString(`{"enabled":true}`),
	)
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("state status = %d, body=%s", rec.Code, rec.Body.String())
	}
	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Tools.RunProgram.Enabled {
		t.Fatal("run_program was not persisted as enabled")
	}
}
