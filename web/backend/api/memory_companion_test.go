package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/memstore"
)

func newCompanionAPIHarness(t *testing.T) (*Handler, *httptest.Server) {
	t.Helper()
	workspace := t.TempDir()
	configPath := filepath.Join(t.TempDir(), "config.json")
	cfg := map[string]any{
		"version": 3,
		"agents": map[string]any{
			"defaults": map[string]any{"workspace": workspace},
		},
		"memory": map[string]any{
			"enabled":                    true,
			"db_path":                    "memory/memory.db",
			"budget_tokens":              1200,
			"auto_extract":               true,
			"inject_fictional":           false,
			"review_required":            true,
			"relationship_stage_enabled": true,
		},
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	if err := os.WriteFile(configPath, raw, 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	h := NewHandler(configPath)
	mux := http.NewServeMux()
	h.registerMemoryRoutes(mux)
	return h, httptest.NewServer(mux)
}

func TestMemoryRelationshipStageAPI(t *testing.T) {
	h, server := newCompanionAPIHarness(t)
	defer server.Close()
	store, _, err := h.memoryStore()
	if err != nil {
		t.Fatalf("memoryStore: %v", err)
	}
	ctx := context.Background()
	now := time.Now()
	if err := store.SaveRelationshipStageCandidate(ctx, memstore.DomainLegacyUnassigned,
		memstore.RelationshipStageCandidate{Stage: memstore.StageFamiliar, Score: 40}, now); err != nil {
		t.Fatalf("save candidate: %v", err)
	}
	cand, err := store.GetRelationshipStageCandidate(ctx, memstore.DomainLegacyUnassigned)
	if err != nil || cand == nil {
		t.Fatalf("candidate = %+v, %v", cand, err)
	}

	postStage := func(body map[string]any) *http.Response {
		t.Helper()
		raw, _ := json.Marshal(body)
		resp, err := http.Post(server.URL+"/api/memory/relationship/stage", "application/json", bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("POST stage: %v", err)
		}
		return resp
	}

	// A stale expected timestamp must return 409 instead of overwriting.
	resp := postStage(map[string]any{
		"action": "confirm", "expected_evaluated_at": cand.EvaluatedAt - 1,
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale confirm status = %d, want 409", resp.StatusCode)
	}
	resp.Body.Close()

	resp = postStage(map[string]any{
		"action": "confirm", "expected_evaluated_at": cand.EvaluatedAt,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("confirm status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	st, err := store.GetRelationshipStage(ctx, memstore.DomainLegacyUnassigned)
	if err != nil || st.Stage != memstore.StageFamiliar {
		t.Fatalf("stage = %+v, %v", st, err)
	}

	// Evaluate within the stage cooldown returns no proposal, but succeeds.
	resp = postStage(map[string]any{"action": "evaluate"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("evaluate status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestMemoryRelationshipDeleteWhitelistAPI(t *testing.T) {
	_, server := newCompanionAPIHarness(t)
	defer server.Close()

	del := func(key string) *http.Response {
		t.Helper()
		raw, _ := json.Marshal(map[string]string{"key": key})
		req, _ := http.NewRequest(http.MethodDelete, server.URL+"/api/memory/relationship", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("DELETE relationship: %v", err)
		}
		return resp
	}

	resp := del("user_name")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("user_name delete status = %d, want 400", resp.StatusCode)
	}
	resp.Body.Close()
	resp = del(memstore.RelationshipKeyCompanionMood)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ai_mood delete status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestMemoryAddEntryManualMilestone(t *testing.T) {
	h, server := newCompanionAPIHarness(t)
	defer server.Close()

	body := `{"text":"第一次和好","layer":"episodic","facet":"关系里程碑","importance":0.9}`
	resp, err := http.Post(server.URL+"/api/memory/entries", "application/json", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatalf("POST entry: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("add milestone status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	store, _, err := h.memoryStore()
	if err != nil {
		t.Fatalf("memoryStore: %v", err)
	}
	entries, err := store.List(context.Background(), memstore.SearchOptions{
		Facet: memstore.FacetMilestone, Layer: memstore.LayerEpisodic, Limit: 5,
	})
	if err != nil || len(entries) != 1 {
		t.Fatalf("milestone entries = %d, %v", len(entries), err)
	}
	if entries[0].Attributes["milestone_kind"] != memstore.MilestoneKindManual {
		t.Fatalf("manual milestone kind = %+v", entries[0].Attributes)
	}
	if entries[0].Status != memstore.StatusActive {
		t.Fatalf("owner manual milestone status = %q, want active", entries[0].Status)
	}
}
