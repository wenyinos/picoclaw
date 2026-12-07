package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
)

func TestQueryEmbeddingCache_PutGetEvict(t *testing.T) {
	c := newQueryEmbeddingCache()
	c.put("k1", []float32{1, 2})
	if v, ok := c.get("k1"); !ok || len(v) != 2 {
		t.Fatalf("cache miss after put: %v %v", v, ok)
	}
	for i := 0; i < embeddingCacheLimit+5; i++ {
		c.put(fmt.Sprintf("k%d", i), []float32{float32(i)})
	}
	if _, ok := c.get("k1"); ok {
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
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" {
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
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
	if model != "embed-test" || len(vector) != 3 {
		t.Fatalf("vector/model = %v/%q", vector, model)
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
	c.put("k", []float32{1})
	c.mu.Lock()
	entry := c.entries["k"]
	entry.expires = time.Now().Add(-time.Second)
	c.entries["k"] = entry
	c.mu.Unlock()
	if _, ok := c.get("k"); ok {
		t.Fatal("expired entries must miss")
	}
}
