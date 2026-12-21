package api

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/memstore"
)

func newMemoryTestHandler(t *testing.T) (*Handler, string) {
	t.Helper()
	tmp := t.TempDir()
	workspace := filepath.Join(tmp, "workspace")
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := map[string]any{
		"version": 3,
		"agents": map[string]any{
			"defaults": map[string]any{"workspace": workspace},
		},
		"memory": map[string]any{
			"enabled":                    true,
			"db_path":                    "memory/memory.db",
			"budget_tokens":              1200,
			"auto_extract":               false,
			"review_required":            true,
			"private_channel_exclusions": []string{},
			"inject_fictional":           true,
		},
	}
	data, _ := json.Marshal(cfg)
	if err := os.WriteFile(cfgPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return NewHandler(cfgPath), cfgPath
}

func doJSON(t *testing.T, mux *http.ServeMux, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestMemoryAPI_EntryLifecycle(t *testing.T) {
	h, _ := newMemoryTestHandler(t)
	mux := http.NewServeMux()
	h.registerMemoryRoutes(mux)

	rec := doJSON(t, mux, http.MethodPost, "/api/memory/entries", map[string]any{
		"text": "用户对花生过敏", "layer": "profile", "importance": 0.95,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("add status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var added struct {
		Action string `json:"action"`
		Entry  struct {
			ID string `json:"id"`
		} `json:"entry"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &added)
	if added.Action != "added" || added.Entry.ID == "" {
		t.Fatalf("unexpected add response: %s", rec.Body.String())
	}

	rec = doJSON(t, mux, http.MethodGet, "/api/memory/entries?limit=10", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	var list struct {
		Entries []struct {
			Text string `json:"text"`
		} `json:"entries"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Entries) != 1 || list.Entries[0].Text != "用户对花生过敏" {
		t.Fatalf("unexpected list: %s", rec.Body.String())
	}

	rec = doJSON(t, mux, http.MethodPost, "/api/memory/entries/"+added.Entry.ID+"/archive", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("archive status = %d", rec.Code)
	}
}

func TestMemoryAPI_RejectsInternalFieldsAndGuardsForget(t *testing.T) {
	h, _ := newMemoryTestHandler(t)
	mux := http.NewServeMux()
	h.registerMemoryRoutes(mux)

	for _, body := range []map[string]any{
		{"text": "内部绕过字段", "BypassForgetTombstone": true},
		{"text": "强制字段", "Force": true},
		{"text": "伪造来源", "EvidenceRoot": "{}", "OriginEventID": "forged"},
	} {
		rec := doJSON(t, mux, http.MethodPost, "/api/memory/entries", body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("internal field status = %d, want 400: %s", rec.Code, rec.Body.String())
		}
	}

	rec := doJSON(t, mux, http.MethodPost, "/api/memory/entries", map[string]any{
		"text": "需要确认后删除的记忆", "layer": "profile",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("add = %d: %s", rec.Code, rec.Body.String())
	}
	var added struct {
		Entry struct {
			ID          string `json:"id"`
			RowRevision int64  `json:"row_revision"`
		} `json:"entry"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &added)
	if added.Entry.ID == "" || added.Entry.RowRevision <= 0 {
		t.Fatalf("missing entry revision: %s", rec.Body.String())
	}

	// No body defaults to preview, not destructive forget.
	rec = doJSON(t, mux, http.MethodPost, "/api/memory/entries/"+added.Entry.ID+"/forget", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview status = %d: %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, mux, http.MethodPost, "/api/memory/entries/"+added.Entry.ID+"/forget",
		map[string]any{"dry_run": false})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unconfirmed forget status = %d, want 400", rec.Code)
	}
	rec = doJSON(t, mux, http.MethodPost, "/api/memory/entries/"+added.Entry.ID+"/forget",
		map[string]any{"confirm": true, "expected_revision": added.Entry.RowRevision + 1})
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale revision status = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, mux, http.MethodPost, "/api/memory/entries/"+added.Entry.ID+"/forget",
		map[string]any{"confirm": true, "expected_revision": added.Entry.RowRevision})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("confirmed forget status = %d, want 202: %s", rec.Code, rec.Body.String())
	}
}

func TestMemoryAPI_RelationshipPersonaSettings(t *testing.T) {
	h, cfgPath := newMemoryTestHandler(t)
	mux := http.NewServeMux()
	h.registerMemoryRoutes(mux)

	rec := doJSON(t, mux, http.MethodPut, "/api/memory/relationship",
		map[string]any{"key": "ai_name", "value": "小P", "confidence": 0.9})
	if rec.Code != http.StatusOK {
		t.Fatalf("relationship status = %d, body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, mux, http.MethodGet, "/api/memory/relationship", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("小P")) {
		t.Fatalf("relationship get: %s", rec.Body.String())
	}

	rec = doJSON(t, mux, http.MethodPut, "/api/memory/persona",
		map[string]any{
			"id": "default", "name": "Pico", "content": "冷静、简洁",
			"activate": true, "realm": "fictional", "audience": "private", "scope": "user",
		})
	if rec.Code != http.StatusOK {
		t.Fatalf("persona status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte(`"realm":"fictional"`)) {
		t.Fatalf("persona scope missing: %s", rec.Body.String())
	}

	rec = doJSON(t, mux, http.MethodGet, "/api/memory/persona?channel=pico", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"realm":"fictional"`)) {
		t.Fatalf("private persona missing for pico: %s", rec.Body.String())
	}
	// 0.7.3: every channel is private unless excluded. Exclude the "public"
	// channel via settings, then it must not see the private persona; an
	// unexcluded channel keeps it.
	rec = doJSON(t, mux, http.MethodPut, "/api/memory/settings", map[string]any{
		"enabled": true, "db_path": "memory/memory.db", "budget_tokens": 1200,
		"auto_extract": false, "review_required": true, "inject_fictional": true,
		"private_channel_exclusions": []string{"public"},
		"allowed_chat_recipients":    []string{"openai/gpt-4"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("settings (exclusions) status = %d, body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, mux, http.MethodGet, "/api/memory/persona?channel=public", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("public persona status = %d", rec.Code)
	}
	var publicPersona struct {
		Active *struct {
			ID string `json:"id"`
		} `json:"active"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &publicPersona)
	if publicPersona.Active != nil {
		t.Fatalf("private persona leaked into excluded channel: %s", rec.Body.String())
	}
	rec = doJSON(t, mux, http.MethodGet, "/api/memory/persona?channel=wechat", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"realm":"fictional"`)) {
		t.Fatalf("unexcluded channel lost private persona: %s", rec.Body.String())
	}

	rec = doJSON(t, mux, http.MethodPut, "/api/memory/settings", map[string]any{
		"enabled": true, "db_path": "memory/memory.db", "budget_tokens": 900,
		"auto_extract": true, "review_required": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("settings status = %d, body=%s", rec.Code, rec.Body.String())
	}
	data, _ := os.ReadFile(cfgPath)
	if !bytes.Contains(data, []byte(`"budget_tokens": 900`)) {
		t.Fatalf("settings not persisted: %s", data)
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Memory.AllowedChatRecipients) != 1 || cfg.Memory.AllowedChatRecipients[0] != "openai/gpt-4" {
		t.Fatalf("partial settings update cleared recipients: %+v", cfg.Memory.AllowedChatRecipients)
	}
	if !cfg.Memory.InjectFictional || cfg.Memory.ReviewRequired != true {
		t.Fatalf("partial settings update cleared unrelated fields: %+v", cfg.Memory)
	}

	// Dashboards used to post the whole GET response back; available_channels
	// is server-computed and must be ignored, not rejected as an unknown field.
	// Round-trip the exact GET payload to keep that contract honest.
	rec = doJSON(t, mux, http.MethodGet, "/api/memory/settings", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings get = %d, body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, mux, http.MethodPut, "/api/memory/settings", json.RawMessage(rec.Body.Bytes()))
	if rec.Code != http.StatusOK {
		t.Fatalf("settings round-trip = %d, body=%s", rec.Code, rec.Body.String())
	}
	data, _ = os.ReadFile(cfgPath)
	if !bytes.Contains(data, []byte(`"budget_tokens": 900`)) {
		t.Fatalf("settings round-trip changed budget: %s", data)
	}

	rec = doJSON(t, mux, http.MethodGet, "/api/memory/overview", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("overview status = %d", rec.Code)
	}
}

func TestMemoryAPI_MigrationStatusAndApply(t *testing.T) {
	h, _ := newMemoryTestHandler(t)
	mux := http.NewServeMux()
	h.registerMemoryRoutes(mux)

	rec := doJSON(t, mux, http.MethodGet, "/api/memory/migration/status", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var status struct {
		SchemaVersion int `json:"schema_version"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &status)
	if status.SchemaVersion != memstore.CurrentSchemaVersion {
		t.Fatalf(
			"schema = %d, want %d: %s",
			status.SchemaVersion,
			memstore.CurrentSchemaVersion,
			rec.Body.String(),
		)
	}

	rec = doJSON(t, mux, http.MethodPost, "/api/memory/migration/apply", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("apply without confirm = %d, want 400, body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, mux, http.MethodPost, "/api/memory/migration/apply", map[string]any{"confirm": false})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("apply with confirm=false = %d, want 400, body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, mux, http.MethodPost, "/api/memory/migration/apply", map[string]any{"confirm": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("apply = %d, body=%s", rec.Code, rec.Body.String())
	}
	var report struct {
		SchemaVersion int    `json:"schema_version"`
		Backup        string `json:"backup"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &report)
	if report.SchemaVersion != memstore.CurrentSchemaVersion || report.Backup == "" {
		t.Fatalf("unexpected report: %s", rec.Body.String())
	}
	if _, err := os.Stat(report.Backup); err != nil {
		t.Fatalf("backup missing: %v", err)
	}
}

func TestMemoryAPI_RepairReclassify(t *testing.T) {
	h, _ := newMemoryTestHandler(t)
	mux := http.NewServeMux()
	h.registerMemoryRoutes(mux)

	for _, text := range []string{"姐姐的角色设定：蓝色海豚", "token 的不同含义"} {
		rec := doJSON(t, mux, http.MethodPost, "/api/memory/entries", map[string]any{
			"text": text, "realm": "work", "layer": "procedural", "importance": 0.6,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("add status = %d, body=%s", rec.Code, rec.Body.String())
		}
	}

	filter := map[string]any{"realm": "work", "layer": "procedural", "query": "蓝色海豚"}
	rec := doJSON(t, mux, http.MethodPost, "/api/memory/repair/preview", filter)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var preview struct {
		Count             int    `json:"count"`
		FilterFingerprint string `json:"filter_fingerprint"`
		Revision          int64  `json:"revision"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &preview)
	if preview.Count != 1 || preview.FilterFingerprint == "" || preview.Revision == 0 {
		t.Fatalf("preview = %s", rec.Body.String())
	}

	// Stale preview guard is rejected before any backup or update.
	rec = doJSON(t, mux, http.MethodPost, "/api/memory/repair/apply", map[string]any{
		"filter":             filter,
		"target":             map[string]any{"realm": "fictional", "layer": "procedural", "audience": "private"},
		"filter_fingerprint": preview.FilterFingerprint,
		"expected_count":     99,
		"expected_revision":  preview.Revision,
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale apply status = %d, want 409, body=%s", rec.Code, rec.Body.String())
	}

	rec = doJSON(t, mux, http.MethodPost, "/api/memory/repair/apply", map[string]any{
		"filter":             filter,
		"target":             map[string]any{"realm": "fictional", "layer": "procedural", "audience": "private"},
		"filter_fingerprint": preview.FilterFingerprint,
		"expected_count":     preview.Count,
		"expected_revision":  preview.Revision,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("apply status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var applied struct {
		Updated int    `json:"updated"`
		Backup  string `json:"backup"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &applied)
	if applied.Updated != 1 || applied.Backup == "" {
		t.Fatalf("unexpected apply response: %s", rec.Body.String())
	}
	if _, err := os.Stat(applied.Backup); err != nil {
		t.Fatalf("backup missing: %v", err)
	}

	rec = doJSON(t, mux, http.MethodGet, "/api/memory/entries?realm=fictional&limit=10", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("蓝色海豚")) {
		t.Fatalf("reclassified entry missing: %s", rec.Body.String())
	}

	rec = doJSON(t, mux, http.MethodPost, "/api/memory/repair/apply", map[string]any{
		"filter": map[string]any{},
		"target": map[string]any{"realm": "fictional", "layer": "procedural"},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty filter status = %d, want 400", rec.Code)
	}
}

func TestMemoryAPI_CreateDomain(t *testing.T) {
	h, _ := newMemoryTestHandler(t)
	mux := http.NewServeMux()
	h.registerMemoryRoutes(mux)

	rec := doJSON(t, mux, http.MethodPost, "/api/memory/domains", map[string]any{
		"domain_id": "dom_lover", "scope_key": "lover",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create domain status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var created struct {
		DomainID string `json:"domain_id"`
		Status   string `json:"status"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.DomainID != "dom_lover" || created.Status == "" {
		t.Fatalf("unexpected domain: %s", rec.Body.String())
	}

	rec = doJSON(t, mux, http.MethodGet, "/api/memory/domains", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list domains status = %d", rec.Code)
	}
	var list struct {
		Domains []struct {
			DomainID string `json:"domain_id"`
		} `json:"domains"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	found := false
	for _, d := range list.Domains {
		if d.DomainID == "dom_lover" {
			found = true
		}
	}
	if !found {
		t.Fatalf("created domain missing from list: %s", rec.Body.String())
	}

	// Empty domain id is rejected.
	rec = doJSON(t, mux, http.MethodPost, "/api/memory/domains", map[string]any{})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty domain status = %d, want 400", rec.Code)
	}
}

func TestMemoryAPI_PersonaDomain(t *testing.T) {
	h, _ := newMemoryTestHandler(t)
	mux := http.NewServeMux()
	h.registerMemoryRoutes(mux)

	rec := doJSON(t, mux, http.MethodPut, "/api/memory/persona", map[string]any{
		"id": "default", "name": "恋人", "content": "温柔语气", "activate": true,
		"realm": "real", "audience": "private", "scope": "user", "domain_id": "dom_lover",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("put persona status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var created struct {
		DomainID string `json:"domain_id"`
		Version  int    `json:"version"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.DomainID != "dom_lover" || created.Version == 0 {
		t.Fatalf("unexpected persona: %s", rec.Body.String())
	}

	rec = doJSON(t, mux, http.MethodGet, "/api/memory/persona", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get persona status = %d", rec.Code)
	}
	var list struct {
		Personas []struct {
			DomainID string `json:"domain_id"`
		} `json:"personas"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	found := false
	for _, p := range list.Personas {
		if p.DomainID == "dom_lover" {
			found = true
		}
	}
	if !found {
		t.Fatalf("persona domain missing from list: %s", rec.Body.String())
	}
}

func TestMemoryEmbeddingBackfill_TableMissingDoesNotRun(t *testing.T) {
	h, cfgPath := newMemoryTestHandler(t)
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	dbPath := filepath.Join(cfg.Agents.Defaults.Workspace, "memory", "memory.db")
	store, err := memstore.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	store.Close()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	if _, err := db.Exec(`DROP TRIGGER IF EXISTS entry_embeddings_ad`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}
	if _, err := db.Exec(`DROP TABLE IF EXISTS entry_embeddings`); err != nil {
		t.Fatalf("drop table: %v", err)
	}
	db.Close()

	mux := http.NewServeMux()
	h.registerMemoryRoutes(mux)
	rec := doJSON(t, mux, http.MethodPost, "/api/memory/embeddings/backfill", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d, body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "entry_embeddings") {
		t.Fatalf("error does not mention missing table: %s", rec.Body.String())
	}
}

func TestMemoryEmbeddingBackfill_ChunkTableMissingDoesNotRun(t *testing.T) {
	h, cfgPath := newMemoryTestHandler(t)
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	dbPath := filepath.Join(cfg.Agents.Defaults.Workspace, "memory", "memory.db")
	store, err := memstore.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	store.Close()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	if _, err := db.Exec(`DROP TRIGGER IF EXISTS entry_embedding_chunks_ad`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}
	if _, err := db.Exec(`DROP TABLE IF EXISTS entry_embedding_chunks`); err != nil {
		t.Fatalf("drop table: %v", err)
	}
	db.Close()

	mux := http.NewServeMux()
	h.registerMemoryRoutes(mux)
	rec := doJSON(t, mux, http.MethodPost, "/api/memory/embeddings/backfill", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d, body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "entry_embedding_chunks") {
		t.Fatalf("error does not mention missing chunk table: %s", rec.Body.String())
	}
}

func TestMemoryAPI_BackupAndRestoreQueue(t *testing.T) {
	t.Setenv("PICOCLAW_HOME", t.TempDir())
	h, _ := newMemoryTestHandler(t)
	mux := http.NewServeMux()
	h.registerMemoryRoutes(mux)

	rec := doJSON(t, mux, http.MethodPost, "/api/memory/entries", map[string]any{
		"text": "备份测试事实", "layer": "profile", "importance": 0.8,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("add status = %d, body=%s", rec.Code, rec.Body.String())
	}

	rec = doJSON(t, mux, http.MethodGet, "/api/memory/backups", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list backups status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Backups []struct {
			Name string `json:"name"`
		} `json:"backups"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &listed)
	if len(listed.Backups) != 0 {
		t.Fatalf("expected no initial backups, got %s", rec.Body.String())
	}

	rec = doJSON(t, mux, http.MethodPost, "/api/memory/backups", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("create backup status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var created struct {
		Backup struct {
			Name string `json:"name"`
		} `json:"backup"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.Backup.Name == "" {
		t.Fatalf("missing backup name: %s", rec.Body.String())
	}

	rec = doJSON(t, mux, http.MethodPost, "/api/memory/backups/restore", map[string]any{
		"name": created.Backup.Name, "confirm": false,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("restore without confirm = %d, want 400", rec.Code)
	}

	rec = doJSON(t, mux, http.MethodPost, "/api/memory/backups/restore", map[string]any{
		"name": created.Backup.Name, "confirm": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("queue restore status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var status memstore.RestoreStatus
	_ = json.Unmarshal(rec.Body.Bytes(), &status)
	if !status.Pending || !status.RestartRequired {
		t.Fatalf("unexpected restore status: %s", rec.Body.String())
	}

	rec = doJSON(t, mux, http.MethodGet, "/api/memory/backups", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("reload backups status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var reloaded struct {
		Restore memstore.RestoreStatus `json:"restore"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &reloaded)
	if !reloaded.Restore.Pending || reloaded.Restore.ArchiveName != created.Backup.Name {
		t.Fatalf("restore intent not reported: %s", rec.Body.String())
	}
}

func TestApplyPendingMemoryRestoreClosesLauncherStore(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	h, _ := newMemoryTestHandler(t)
	mux := http.NewServeMux()
	h.registerMemoryRoutes(mux)

	if rec := doJSON(t, mux, http.MethodPost, "/api/memory/entries", map[string]any{
		"text": "还原前事实", "layer": "profile", "importance": 0.8,
	}); rec.Code != http.StatusOK {
		t.Fatalf("add before status = %d, body=%s", rec.Code, rec.Body.String())
	}
	rec := doJSON(t, mux, http.MethodPost, "/api/memory/backups", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("create backup status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var created struct {
		Backup struct {
			Name string `json:"name"`
		} `json:"backup"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if rec := doJSON(t, mux, http.MethodPost, "/api/memory/entries", map[string]any{
		"text": "还原后应消失", "layer": "profile", "importance": 0.8,
	}); rec.Code != http.StatusOK {
		t.Fatalf("add after status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, mux, http.MethodPost, "/api/memory/backups/restore", map[string]any{
		"name": created.Backup.Name, "confirm": true,
	}); rec.Code != http.StatusOK {
		t.Fatalf("queue restore status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if err := h.applyPendingMemoryRestore(); err != nil {
		t.Fatalf("applyPendingMemoryRestore: %v", err)
	}

	rec = doJSON(t, mux, http.MethodGet, "/api/memory/entries?limit=50", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list entries status = %d, body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "还原前事实") {
		t.Fatalf("restored entry missing: %s", body)
	}
	if strings.Contains(body, "还原后应消失") {
		t.Fatalf("entry added after backup survived restore: %s", body)
	}
}

func TestMemoryAPI_FullBackupQueueAndCancel(t *testing.T) {
	home := t.TempDir()
	t.Setenv(config.EnvHome, home)
	h, _ := newMemoryTestHandler(t)
	mux := http.NewServeMux()
	h.registerMemoryRoutes(mux)

	if rec := doJSON(t, mux, http.MethodPost, "/api/memory/entries", map[string]any{
		"text": "full api token", "layer": "profile", "importance": 0.8,
	}); rec.Code != http.StatusOK {
		t.Fatalf("add status = %d, body=%s", rec.Code, rec.Body.String())
	}
	rec := doJSON(t, mux, http.MethodPost, "/api/memory/backups", map[string]any{"scope": "full"})
	if rec.Code != http.StatusOK {
		t.Fatalf("full backup status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var created struct {
		FullBackup struct {
			Name string `json:"name"`
		} `json:"full_backup"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.FullBackup.Name == "" {
		t.Fatalf("missing full backup name: %s", rec.Body.String())
	}
	rec = doJSON(t, mux, http.MethodGet, "/api/memory/backups", nil)
	var listed struct {
		FullBackups []struct {
			Name string `json:"name"`
		} `json:"full_backups"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &listed)
	if len(listed.FullBackups) != 1 || listed.FullBackups[0].Name != created.FullBackup.Name {
		t.Fatalf("full backup list = %s", rec.Body.String())
	}

	rec = doJSON(t, mux, http.MethodPost, "/api/memory/backups/restore", map[string]any{
		"name": created.FullBackup.Name, "scope": "full", "confirm": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("queue full restore status = %d, body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, mux, http.MethodDelete, "/api/memory/backups/restore?scope=full", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel full restore status = %d, body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, mux, http.MethodGet, "/api/memory/backups", nil)
	var after struct {
		FullRestore struct {
			Pending bool `json:"pending"`
		} `json:"full_restore"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &after)
	if after.FullRestore.Pending {
		t.Fatalf("full restore still pending: %s", rec.Body.String())
	}
}

func TestMemoryAPI_ClusterAndCompactThroughService(t *testing.T) {
	h, _ := newMemoryTestHandler(t)
	mux := http.NewServeMux()
	h.registerMemoryRoutes(mux)

	rec := doJSON(t, mux, http.MethodPost, "/api/memory/clusters", map[string]any{
		"domain_id": memstore.DomainLegacyUnassigned,
		"realm":     memstore.RealmReal,
		"title":     "service-audited-cluster",
		"topic":     "audit",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create cluster status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var created memstore.Cluster
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode cluster: %v", err)
	}
	if created.ID == "" {
		t.Fatalf("missing cluster id: %s", rec.Body.String())
	}

	rec = doJSON(t, mux, http.MethodPost, "/api/memory/compact", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("compact status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var compacted struct {
		Archived int `json:"archived"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &compacted); err != nil {
		t.Fatalf("decode compact: %v", err)
	}

	rec = doJSON(t, mux, http.MethodGet, "/api/memory/ops?limit=20", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("ops status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var opsResp struct {
		Operations []memstore.OperationLog `json:"operations"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &opsResp); err != nil {
		t.Fatalf("decode ops: %v", err)
	}
	if len(opsResp.Operations) == 0 {
		t.Fatalf("expected service audit operations after cluster/compact, got none: %s", rec.Body.String())
	}
}

func TestHandleMemoryBackups_CorruptLastRestoreReturns500(t *testing.T) {
	h, cfgPath := newMemoryTestHandler(t)
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	memDir := filepath.Dir(memstore.ResolveDBPath(cfg.Agents.Defaults.Workspace, cfg.Memory.DBPath))
	if err := os.MkdirAll(memDir, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	reportPath := filepath.Join(memDir, "last-restore.json")
	if err := os.WriteFile(reportPath, []byte("{corrupt-json"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	rec := doJSON(t, mux, http.MethodGet, "/api/memory/backups", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500, body=%s", rec.Code, rec.Body.String())
	}
}
