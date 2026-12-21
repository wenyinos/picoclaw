package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/memstore"
)

func TestQueryEmbeddingCache_PutGetEvict(t *testing.T) {
	c := newQueryEmbeddingCache()
	c.put("k1", []float32{1, 2}, "text-embedding-3-small")
	if v, model, ok := c.get("k1"); !ok || len(v) != 2 || model != "text-embedding-3-small" {
		t.Fatalf("cache miss after put: %v %q %v", v, model, ok)
	}
	for i := 0; i < embeddingCacheLimit+5; i++ {
		c.put(fmt.Sprintf("k%d", i), []float32{float32(i)}, "text-embedding-3-small")
	}
	if _, _, ok := c.get("k1"); ok {
		t.Fatal("oldest keys must be evicted")
	}
}

func TestQueryEmbeddingVector_Disabled(t *testing.T) {
	cfg := &config.Config{}
	if _, _, ok := queryEmbeddingVector(context.Background(), cfg, newQueryEmbeddingCache(), "q"); ok {
		t.Fatal("disabled semantic retrieval must not resolve a vector")
	}
}

func TestQueryEmbeddingVector_WithProviderCaches(t *testing.T) {
	var calls atomic.Int64
	var gotModel atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" {
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotModel.Store(body.Model)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"index": 0, "embedding": []float32{0.5, -0.25, 0.75}},
			},
		})
	}))
	defer server.Close()

	cfg := &config.Config{
		Agents: config.AgentsConfig{Defaults: config.AgentDefaults{Workspace: t.TempDir()}},
		Memory: config.MemoryConfig{
			Enabled: true, SemanticRetrievalEnabled: true, EmbeddingModel: "embed-test",
		},
		ModelList: []*config.ModelConfig{{
			ModelName: "embed-test", Provider: "openai", Model: "text-embedding-3-small",
			APIBase: server.URL, APIKeys: config.SimpleSecureStrings("test-key"),
		}},
	}
	cache := newQueryEmbeddingCache()
	vector, model, ok := queryEmbeddingVector(context.Background(), cfg, cache, "我害怕黑暗")
	if !ok {
		t.Fatal("expected a query vector")
	}
	if model != "text-embedding-3-small" || len(vector) != 3 {
		t.Fatalf("vector/model = %v/%q", vector, model)
	}
	if got, _ := gotModel.Load().(string); got != "text-embedding-3-small" {
		t.Fatalf("request model = %q, want resolved model ID", got)
	}
	if _, _, ok := queryEmbeddingVector(context.Background(), cfg, cache, "我害怕黑暗"); !ok {
		t.Fatal("second call must hit the cache")
	}
	if calls.Load() != 1 {
		t.Fatalf("provider calls = %d, want 1 (cache hit)", calls.Load())
	}
}

func TestQueryEmbeddingVector_ModelNotFound(t *testing.T) {
	cfg := &config.Config{
		Agents: config.AgentsConfig{Defaults: config.AgentDefaults{Workspace: t.TempDir()}},
		Memory: config.MemoryConfig{
			Enabled: true, SemanticRetrievalEnabled: true, EmbeddingModel: "missing-model",
		},
	}
	if _, _, ok := queryEmbeddingVector(context.Background(), cfg, newQueryEmbeddingCache(), "q"); ok {
		t.Fatal("missing model must degrade to lexical retrieval")
	}
}

func TestQueryEmbeddingCache_TTL(t *testing.T) {
	c := newQueryEmbeddingCache()
	c.put("k", []float32{1}, "m")
	c.mu.Lock()
	entry := c.entries["k"]
	entry.expires = time.Now().Add(-time.Second)
	c.entries["k"] = entry
	c.mu.Unlock()
	if _, _, ok := c.get("k"); ok {
		t.Fatal("expired entries must miss")
	}
}

func TestMemoryEmbeddingCacheReturnsEffectiveModel(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" {
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"index": 0, "embedding": []float32{0.2, 0.4, 0.6}},
			},
		})
	}))
	defer server.Close()

	cfg := &config.Config{
		Agents: config.AgentsConfig{Defaults: config.AgentDefaults{Workspace: t.TempDir()}},
		Memory: config.MemoryConfig{
			Enabled:                  true,
			SemanticRetrievalEnabled: true,
			EmbeddingModel:           "embed-alias",
		},
		ModelList: []*config.ModelConfig{{
			ModelName: "embed-alias",
			Provider:  "openai",
			Model:     "text-embedding-3-small",
			APIBase:   server.URL,
			APIKeys:   config.SimpleSecureStrings("test-key"),
		}},
	}
	cache := newQueryEmbeddingCache()

	_, model1, ok := queryEmbeddingVector(context.Background(), cfg, cache, "缓存命中模型ID")
	if !ok || model1 != "text-embedding-3-small" {
		t.Fatalf("first call = (%q, %v), want (text-embedding-3-small, true)", model1, ok)
	}
	_, model2, ok := queryEmbeddingVector(context.Background(), cfg, cache, "缓存命中模型ID")
	if !ok || model2 != "text-embedding-3-small" {
		t.Fatalf("cached call = (%q, %v), want (text-embedding-3-small, true)", model2, ok)
	}
	if calls.Load() != 1 {
		t.Fatalf("provider calls = %d, want 1", calls.Load())
	}

	// Egress policy changes must also block cached vectors.
	cfg.Memory.AllowedChatRecipients = []string{"openai/other-model"}
	if _, _, ok := queryEmbeddingVector(context.Background(), cfg, cache, "缓存命中模型ID"); ok {
		t.Fatal("cached vector must be blocked when egress policy denies the resolved model")
	}
}

func TestBackfillEmbeddingVectors_UsesResolvedModelAndIndexesAll(t *testing.T) {
	var requests atomic.Int64
	var mu sync.Mutex
	var requestModels []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" {
			http.NotFound(w, r)
			return
		}
		requests.Add(1)
		var body struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		requestModels = append(requestModels, body.Model)
		mu.Unlock()
		data := make([]map[string]any, len(body.Input))
		for i := range body.Input {
			data[i] = map[string]any{"index": i, "embedding": []float32{1, 0, 0}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer server.Close()

	workspace := t.TempDir()
	cfg := &config.Config{
		Agents: config.AgentsConfig{Defaults: config.AgentDefaults{Workspace: workspace}},
		Memory: config.MemoryConfig{
			Enabled: true, SemanticRetrievalEnabled: true, EmbeddingModel: "embed-alias",
		},
		ModelList: []*config.ModelConfig{{
			ModelName: "embed-alias", Provider: "openai", Model: "Qwen/Qwen3-Embedding-8B",
			APIBase: server.URL, APIKeys: config.SimpleSecureStrings("test-key"),
		}},
	}
	store, err := memstore.OpenForWorkspace(workspace, memstoreConfigFrom(cfg.Memory))
	if err != nil {
		t.Fatalf("OpenForWorkspace: %v", err)
	}
	texts := []string{
		"用户喜欢冰美式",
		"用户对花生过敏",
		"用户计划去日本旅行",
		"用户养了一只猫",
		"用户喜欢听爵士乐",
	}
	for _, text := range texts {
		if _, err := store.Add(context.Background(), memstore.AddInput{
			Text: text, Layer: memstore.LayerEpisodic,
		}); err != nil {
			t.Fatalf("Add: %v", err)
		}
	}

	report, err := BackfillEmbeddingVectors(context.Background(), cfg, 0)
	if err != nil {
		t.Fatalf("BackfillEmbeddingVectors: %v", err)
	}
	if report.Model != "Qwen/Qwen3-Embedding-8B" {
		t.Fatalf("report model = %q", report.Model)
	}
	if report.Processed != 5 || report.Remaining != 0 {
		t.Fatalf("report = %+v, want processed 5, remaining 0", report)
	}
	if !store.HasEmbeddingChunkTable(context.Background()) {
		t.Fatal("fresh database must create entry_embedding_chunks")
	}
	if report.ChunksProcessed < report.Processed {
		t.Fatalf("report = %+v, chunks_processed must cover every entry", report)
	}
	remainingChunks, err := store.CountPendingEmbeddingChunks(
		context.Background(), "Qwen/Qwen3-Embedding-8B")
	if err != nil {
		t.Fatalf("CountPendingEmbeddingChunks: %v", err)
	}
	if remainingChunks != 0 {
		t.Fatalf("pending chunks after backfill = %d, want 0", remainingChunks)
	}
	if requests.Load() != 2 {
		t.Fatalf("embedding requests = %d, want 2 chunk batches", requests.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	for _, model := range requestModels {
		if model != "Qwen/Qwen3-Embedding-8B" {
			t.Fatalf("request model = %q, want resolved model ID", model)
		}
	}
}

func TestBackfillEmbeddingVectors_TableMissingDoesNotRun(t *testing.T) {
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
	}))
	defer server.Close()

	workspace := t.TempDir()
	dbPath := filepath.Join(workspace, "memory", "memory.db")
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

	cfg := &config.Config{
		Agents: config.AgentsConfig{Defaults: config.AgentDefaults{Workspace: workspace}},
		Memory: config.MemoryConfig{Enabled: true, EmbeddingModel: "embed-test"},
		ModelList: []*config.ModelConfig{{
			ModelName: "embed-test", Provider: "openai", Model: "text-embedding-3-small",
			APIBase: server.URL, APIKeys: config.SimpleSecureStrings("test-key"),
		}},
	}
	_, err = BackfillEmbeddingVectors(context.Background(), cfg, 0)
	if !errors.Is(err, ErrEmbeddingTableMissing) {
		t.Fatalf("error = %v, want ErrEmbeddingTableMissing", err)
	}
	if requests.Load() != 0 {
		t.Fatalf("embedding API called %d times, want 0 when table is missing", requests.Load())
	}
}

func TestBackfillEmbeddingChunks_LongEntryProducesSegments(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		data := make([]map[string]any, len(body.Input))
		for i := range body.Input {
			data[i] = map[string]any{"index": i, "embedding": []float32{1, 0, 0}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer server.Close()

	workspace := t.TempDir()
	cfg := &config.Config{
		Agents: config.AgentsConfig{Defaults: config.AgentDefaults{Workspace: workspace}},
		Memory: config.MemoryConfig{
			Enabled: true, SemanticRetrievalEnabled: true, EmbeddingModel: "embed-test",
		},
		ModelList: []*config.ModelConfig{{
			ModelName: "embed-test", Provider: "openai", Model: "text-embedding-3-small",
			APIBase: server.URL, APIKeys: config.SimpleSecureStrings("test-key"),
		}},
	}
	store, err := memstore.OpenForWorkspace(workspace, memstoreConfigFrom(cfg.Memory))
	if err != nil {
		t.Fatalf("OpenForWorkspace: %v", err)
	}
	longText := "【长条目标题】\n" + strings.Repeat("开头内容。", 300) +
		"\n\n一、中段\n" + strings.Repeat("中段内容。", 300) + "避孕药只出现一次。" +
		"\n\n二、结尾\n" + strings.Repeat("结尾内容。", 300)
	if _, err := store.Add(context.Background(), memstore.AddInput{
		Text: longText, Layer: memstore.LayerEpisodic,
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	report, err := BackfillEmbeddingVectors(context.Background(), cfg, 0)
	if err != nil {
		t.Fatalf("BackfillEmbeddingVectors: %v", err)
	}
	if report.Processed != 1 || report.ChunksProcessed < 2 {
		t.Fatalf("report = %+v, want one entry and multiple chunks", report)
	}
	if report.Remaining != 0 || report.ChunksRemaining != 0 {
		t.Fatalf("report = %+v, want no pending chunks", report)
	}
}

func TestQueryEmbeddingVector_EgressDenied(t *testing.T) {
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"index": 0, "embedding": []float32{1, 0, 0}}},
		})
	}))
	defer server.Close()

	cfg := &config.Config{
		Agents: config.AgentsConfig{Defaults: config.AgentDefaults{Workspace: t.TempDir()}},
		Memory: config.MemoryConfig{
			Enabled:                  true,
			SemanticRetrievalEnabled: true,
			EmbeddingModel:           "embed-test",
			AllowedChatRecipients:    []string{"openai/allowed-embed"},
		},
		ModelList: []*config.ModelConfig{{
			ModelName: "embed-test", Provider: "openai", Model: "text-embedding-3-small",
			APIBase: server.URL, APIKeys: config.SimpleSecureStrings("test-key"),
		}},
	}
	if _, _, ok := queryEmbeddingVector(context.Background(), cfg, newQueryEmbeddingCache(), "secret query"); ok {
		t.Fatal("unauthorized embedding query must degrade to lexical retrieval")
	}
	if requests.Load() != 0 {
		t.Fatalf("embedding requests = %d, want 0", requests.Load())
	}
}

func TestBackfillEmbeddingVectors_EgressDenied(t *testing.T) {
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
	}))
	defer server.Close()

	workspace := t.TempDir()
	cfg := &config.Config{
		Agents: config.AgentsConfig{Defaults: config.AgentDefaults{Workspace: workspace}},
		Memory: config.MemoryConfig{
			Enabled:                  true,
			SemanticRetrievalEnabled: true,
			EmbeddingModel:           "embed-test",
			AllowedChatRecipients:    []string{"openai/allowed-embed"},
		},
		ModelList: []*config.ModelConfig{{
			ModelName: "embed-test", Provider: "openai", Model: "text-embedding-3-small",
			APIBase: server.URL, APIKeys: config.SimpleSecureStrings("test-key"),
		}},
	}
	store, err := memstore.OpenForWorkspace(workspace, memstoreConfigFrom(cfg.Memory))
	if err != nil {
		t.Fatalf("OpenForWorkspace: %v", err)
	}
	if _, err := store.Add(context.Background(), memstore.AddInput{
		Text: "用户秘密记忆", Layer: memstore.LayerEpisodic,
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	_, err = BackfillEmbeddingVectors(context.Background(), cfg, 0)
	if !errors.Is(err, ErrMemoryEgressDenied) {
		t.Fatalf("error = %v, want ErrMemoryEgressDenied", err)
	}
	if requests.Load() != 0 {
		t.Fatalf("embedding requests = %d, want 0", requests.Load())
	}
}
