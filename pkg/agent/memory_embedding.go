// PicoClaw - Ultra-lightweight personal AI agent

package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/memstore"
	"github.com/sipeed/picoclaw/pkg/providers"
)

const (
	// embeddingBatchSize bounds one backfill pass; the 5-minute cleanup tick
	// keeps provider cost naturally rate-limited.
	embeddingBatchSize = 16
	// embeddingCacheLimit and embeddingCacheTTL keep repeated queries cheap on
	// the main chat path without growing unbounded.
	embeddingCacheLimit = 128
	embeddingCacheTTL   = 10 * time.Minute
	// embeddingQueryTimeout bounds one synchronous query embedding call.
	embeddingQueryTimeout = 5 * time.Second
	// embeddingBackfillTimeout bounds one backfill batch.
	embeddingBackfillTimeout = 60 * time.Second
)

var (
	// ErrEmbeddingTableMissing is returned when semantic indexing is requested
	// before the optional entry_embeddings table has been created.
	ErrEmbeddingTableMissing = errors.New(
		"entry_embeddings table is missing; run `picoclaw memory migrate` first")
	ErrEmbeddingModelNotConfigured  = errors.New("memory.embedding_model is not configured")
	ErrEmbeddingProviderUnavailable = errors.New(
		"embedding provider is unavailable; check that memory.embedding_model points to an OpenAI-compatible model in model_list")
	ErrMemoryDisabled = errors.New("memory is disabled")
)

type embeddingCacheEntry struct {
	vector  []float32
	expires time.Time
}

// queryEmbeddingCache is a small FIFO cache keyed by model+query. Semantic
// retrieval must not pay an API round-trip for every follow-up turn.
type queryEmbeddingCache struct {
	mu      sync.Mutex
	entries map[string]embeddingCacheEntry
	order   []string
}

func newQueryEmbeddingCache() *queryEmbeddingCache {
	return &queryEmbeddingCache{entries: map[string]embeddingCacheEntry{}}
}

func (c *queryEmbeddingCache) get(key string) ([]float32, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	if time.Now().After(entry.expires) {
		delete(c.entries, key)
		return nil, false
	}
	return entry.vector, true
}

func (c *queryEmbeddingCache) put(key string, vector []float32) {
	if c == nil || len(vector) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[key]; !exists {
		if len(c.order) >= embeddingCacheLimit {
			oldest := c.order[0]
			c.order = c.order[1:]
			delete(c.entries, oldest)
		}
		c.order = append(c.order, key)
	}
	c.entries[key] = embeddingCacheEntry{vector: vector, expires: time.Now().Add(embeddingCacheTTL)}
}

// queryEmbeddingVector resolves the query vector for the semantic channel. It
// is opt-in via memory.semantic_retrieval_enabled and memory.embedding_model;
// any failure returns ok=false so retrieval falls back to the lexical channels.
func queryEmbeddingVector(ctx context.Context, cfg *config.Config, cache *queryEmbeddingCache, query string) ([]float32, string, bool) {
	if cfg == nil || !cfg.Memory.Enabled || !cfg.Memory.SemanticRetrievalEnabled {
		return nil, "", false
	}
	model := strings.TrimSpace(cfg.Memory.EmbeddingModel)
	if model == "" || strings.TrimSpace(query) == "" {
		return nil, "", false
	}
	cacheKey := model + "\x00" + query
	if vector, ok := cache.get(cacheKey); ok {
		return vector, model, true
	}
	provider, effectiveModel, ok := embeddingProviderForConfig(cfg, model)
	if !ok {
		return nil, "", false
	}
	callCtx, cancel := context.WithTimeout(ctx, embeddingQueryTimeout)
	defer cancel()
	vectors, err := provider.Embed(callCtx, []string{query}, effectiveModel)
	if err != nil || len(vectors) != 1 || len(vectors[0]) == 0 {
		if err != nil {
			logger.DebugCF("memory", "query embedding failed; lexical fallback", map[string]any{
				"model": effectiveModel, "error": err.Error(),
			})
		}
		return nil, "", false
	}
	cache.put(cacheKey, vectors[0])
	return vectors[0], effectiveModel, true
}

// embeddingProviderForConfig resolves a model_list entry into a provider that
// supports the OpenAI-compatible /embeddings endpoint. Non-compatible
// protocols fail the type assertion and disable the channel gracefully. The
// returned model ID is the value that must be sent to /embeddings (aliases in
// memory.embedding_model are resolved through model_list first).
func embeddingProviderForConfig(cfg *config.Config, model string) (providers.EmbeddingProvider, string, bool) {
	workspace := strings.TrimSpace(cfg.Agents.Defaults.Workspace)
	if workspace == "" {
		return nil, "", false
	}
	resolved := resolveModelCandidates(cfg, cfg.Agents.Defaults.Provider, model, nil)
	if len(resolved) == 0 {
		logger.DebugCF("memory", "embedding model not found in model_list", map[string]any{"model": model})
		return nil, "", false
	}
	modelCfg, err := resolvedCandidateModelConfig(cfg, resolved[0], workspace)
	if err != nil {
		return nil, "", false
	}
	provider, modelID, err := providers.CreateProviderFromConfig(modelCfg)
	if err != nil {
		return nil, "", false
	}
	embedder, ok := provider.(providers.EmbeddingProvider)
	if !ok {
		logger.DebugCF("memory", "provider does not support embeddings", map[string]any{"model": model})
		return nil, "", false
	}
	return embedder, modelID, true
}

// runEmbeddingJobs backfills and refreshes vectors in small batches. It is
// opt-in, never blocks the chat path, and only stores vectors for active
// entries whose content hash still matches.
func (al *AgentLoop) runEmbeddingJobs(parent context.Context) {
	if al == nil || al.cfg == nil || !al.embeddingRunning.CompareAndSwap(false, true) {
		return
	}
	defer al.embeddingRunning.Store(false)
	cfg := al.GetConfig()
	if cfg == nil || !cfg.Memory.Enabled || !cfg.Memory.SemanticRetrievalEnabled {
		return
	}
	ctx, cancel := context.WithTimeout(parent, embeddingBackfillTimeout)
	defer cancel()
	report, err := BackfillEmbeddingVectors(ctx, cfg, 1)
	if err != nil {
		if !errors.Is(err, ErrEmbeddingTableMissing) {
			logger.DebugCF("memory", "embedding backfill failed", map[string]any{
				"error": err.Error(),
			})
		}
		return
	}
	if report.Processed > 0 {
		logger.DebugCF("memory", "embedding backfill stored", map[string]any{
			"model": report.Model, "count": report.Processed,
		})
	}
}

// EmbeddingBackfillReport summarizes one manual backfill invocation.
type EmbeddingBackfillReport struct {
	Model     string `json:"model"`
	Processed int    `json:"processed"`
	Remaining int    `json:"remaining"`
}

// BackfillEmbeddingVectors indexes pending memories for the configured
// embedding model. maxBatches <= 0 drains all pending entries; one batch is
// embeddingBatchSize entries. It refuses to run when the optional
// entry_embeddings table is missing.
func BackfillEmbeddingVectors(ctx context.Context, cfg *config.Config, maxBatches int) (EmbeddingBackfillReport, error) {
	var report EmbeddingBackfillReport
	if cfg == nil || !cfg.Memory.Enabled {
		return report, ErrMemoryDisabled
	}
	workspace := strings.TrimSpace(cfg.Agents.Defaults.Workspace)
	if workspace == "" {
		return report, ErrEmbeddingProviderUnavailable
	}
	store, err := memstore.OpenForWorkspace(workspace, memstoreConfigFrom(cfg.Memory))
	if err != nil {
		return report, err
	}
	if !store.HasEmbeddingTable(ctx) {
		return report, ErrEmbeddingTableMissing
	}
	configuredModel := strings.TrimSpace(cfg.Memory.EmbeddingModel)
	if configuredModel == "" {
		return report, ErrEmbeddingModelNotConfigured
	}
	provider, model, ok := embeddingProviderForConfig(cfg, configuredModel)
	if !ok {
		return report, ErrEmbeddingProviderUnavailable
	}
	report.Model = model
	for batch := 0; maxBatches <= 0 || batch < maxBatches; batch++ {
		pending, err := store.PendingEmbeddingEntries(ctx, model, embeddingBatchSize)
		if err != nil {
			return report, err
		}
		if len(pending) == 0 {
			break
		}
		texts := make([]string, 0, len(pending))
		for _, p := range pending {
			texts = append(texts, p.Text)
		}
		vectors, err := provider.Embed(ctx, texts, model)
		if err != nil {
			return report, err
		}
		if len(vectors) != len(pending) {
			return report, fmt.Errorf(
				"embedding endpoint returned %d vectors for %d inputs", len(vectors), len(pending))
		}
		rows := make([]memstore.EntryEmbedding, 0, len(pending))
		for i, p := range pending {
			rows = append(rows, memstore.EntryEmbedding{
				EntryID: p.EntryID, Vector: vectors[i], ContentHash: p.ContentHash,
			})
		}
		if err := store.UpsertEntryEmbeddings(ctx, model, rows); err != nil {
			return report, err
		}
		report.Processed += len(rows)
	}
	remaining, err := store.CountPendingEmbeddingEntries(ctx, model)
	if err != nil {
		return report, err
	}
	report.Remaining = remaining
	return report, nil
}
