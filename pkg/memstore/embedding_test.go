package memstore

import (
	"context"
	"testing"
)

func TestEntryEmbeddings_SchemaSemanticSearchAndForget(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if !s.HasEmbeddingTable(ctx) {
		t.Fatal("fresh database must create entry_embeddings")
	}

	added, err := s.Add(ctx, AddInput{
		Text: "去年冬天那次聊到凌晨三点，用户说怕黑", Layer: LayerEpisodic, Audience: "private",
	})
	if err != nil || added.Entry == nil {
		t.Fatalf("add: %+v, %v", added, err)
	}
	entry := added.Entry
	vector := []float32{0.12, -0.4, 0.9, 0.33}
	if err := s.UpsertEntryEmbeddings(ctx, "test-embed", []EntryEmbedding{{
		EntryID: entry.ID, Vector: vector, ContentHash: entry.ContentHash,
	}}); err != nil {
		t.Fatalf("upsert: %v", err)
	}

	pending, err := s.PendingEmbeddingEntries(ctx, "test-embed", 10)
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(pending) != 0 {
		t.Fatalf("pending after upsert = %d, want 0", len(pending))
	}

	// The lexical query shares no keywords with the entry; only the semantic
	// channel links "afraid of the dark" to the late-night memory.
	got, err := s.Search(ctx, SearchOptions{
		Query: "我害怕黑暗", Channel: "pico", DomainID: DomainLegacyUnassigned,
		QueryVector: vector, EmbeddingModel: "test-embed", Limit: 10,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	found := false
	for _, e := range got {
		if e.ID == entry.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("semantic channel missed entry, results = %d", len(got))
	}

	// Without a channel identity private rows stay invisible, even when the
	// vector matches: the permission predicate is part of the semantic SQL.
	anon, err := s.Search(ctx, SearchOptions{
		Query: "我害怕黑暗", DomainID: DomainLegacyUnassigned,
		QueryVector: vector, EmbeddingModel: "test-embed", Limit: 10,
	})
	if err != nil {
		t.Fatalf("anon search: %v", err)
	}
	for _, e := range anon {
		if e.ID == entry.ID {
			t.Fatal("anonymous search must not read private rows")
		}
	}

	// Forget must remove the vector in the same transaction via the trigger.
	if _, err := s.Forget(ctx, entry.ID, false); err != nil {
		t.Fatalf("forget: %v", err)
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM entry_embeddings`).Scan(&count); err != nil {
		t.Fatalf("count vectors: %v", err)
	}
	if count != 0 {
		t.Fatalf("vectors after forget = %d, want 0", count)
	}
}

func TestEntryEmbeddings_StaleVectorIgnored(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	added, err := s.Add(ctx, AddInput{Text: "用户喜欢乌龙茶", Layer: LayerProfile})
	if err != nil || added.Entry == nil {
		t.Fatalf("add: %+v, %v", added, err)
	}
	entry := added.Entry
	vector := []float32{1, 2, 3}
	// Store a vector for a stale hash: retrieval must ignore it.
	if err := s.UpsertEntryEmbeddings(ctx, "test-embed", []EntryEmbedding{{
		EntryID: entry.ID, Vector: vector, ContentHash: "stale-hash",
	}}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	pending, err := s.PendingEmbeddingEntries(ctx, "test-embed", 10)
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(pending) != 1 || pending[0].EntryID != entry.ID {
		t.Fatalf("pending = %+v, want the stale entry", pending)
	}
	got, err := s.Search(ctx, SearchOptions{
		Query: "完全无关的查询词", Channel: "pico", DomainID: DomainLegacyUnassigned,
		QueryVector: vector, EmbeddingModel: "test-embed", Limit: 10,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	for _, e := range got {
		if e.ID == entry.ID {
			t.Fatal("stale vector must not participate in retrieval")
		}
	}
}

func TestEntryEmbeddings_ModelIsolation(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	added, err := s.Add(ctx, AddInput{Text: "用户喜欢徒步", Layer: LayerEpisodic})
	if err != nil || added.Entry == nil {
		t.Fatalf("add: %+v, %v", added, err)
	}
	entry := added.Entry
	if err := s.UpsertEntryEmbeddings(ctx, "model-a", []EntryEmbedding{{
		EntryID: entry.ID, Vector: []float32{1, 0}, ContentHash: entry.ContentHash,
	}}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	// A different model has no vectors yet.
	pending, err := s.PendingEmbeddingEntries(ctx, "model-b", 10)
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(pending) != 1 {
		t.Fatalf("pending for model-b = %d, want 1", len(pending))
	}
	// Old model vectors stay isolated and still work for their own model.
	got, err := s.Search(ctx, SearchOptions{
		Query: "无关词", Channel: "pico", DomainID: DomainLegacyUnassigned,
		QueryVector: []float32{1, 0}, EmbeddingModel: "model-a", Limit: 10,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	found := false
	for _, e := range got {
		if e.ID == entry.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("model-a vector must remain usable")
	}
}

func TestApplyMigration_CreatesEmbeddingTableIdempotently(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if _, err := s.ApplyMigration(ctx); err != nil {
		t.Fatalf("first ApplyMigration: %v", err)
	}
	if _, err := s.ApplyMigration(ctx); err != nil {
		t.Fatalf("second ApplyMigration: %v", err)
	}
	if !s.HasEmbeddingTable(ctx) {
		t.Fatal("entry_embeddings missing after migration")
	}
}