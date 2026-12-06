package memstore

import (
	"context"
	"testing"
	"time"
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
func TestDomainRoutedWritesStayIsolated(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	eventID := BuildOriginEventID("telegram", "domain-session", "m1", "user")
	if _, err := s.ExtractTurnWithSource(ctx, ExtractSource{
		EventID: eventID, SessionKey: "domain-session", MessageID: "m1",
		DomainID: "dom_lover",
	}, "以后叫我小满", "", time.Now(), false); err != nil {
		t.Fatalf("extract: %v", err)
	}
	// The routed domain sees the fact.
	inDomain, err := s.Search(ctx, SearchOptions{
		Query: "小满", Channel: "telegram", DomainID: "dom_lover", AllLayers: true, Limit: 10,
	})
	if err != nil {
		t.Fatalf("search routed: %v", err)
	}
	if len(inDomain) == 0 {
		t.Fatal("routed domain must see its own memory")
	}
	// The legacy partition must not see it.
	inLegacy, err := s.Search(ctx, SearchOptions{
		Query: "小满", Channel: "telegram", DomainID: DomainLegacyUnassigned, AllLayers: true, Limit: 10,
	})
	if err != nil {
		t.Fatalf("search legacy: %v", err)
	}
	for _, e := range inLegacy {
		if e.DomainID == "dom_lover" {
			t.Fatal("legacy search leaked a routed-domain entry")
		}
	}
}

func TestApplyMigration_CreatesOptionalEmbeddingTable(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	// Simulate a v4 database created before the semantic add-on existed.
	for _, stmt := range []string{
		`DROP TRIGGER IF EXISTS entry_embeddings_ad`,
		`DROP TABLE IF EXISTS entry_embeddings`,
	} {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("simulate legacy db: %v", err)
		}
	}
	if s.HasEmbeddingTable(ctx) {
		t.Fatal("table should be dropped for this test")
	}

	// The optional add-on must not fail closed: startup stays ready.
	if s.PendingMigration() {
		t.Fatal("missing optional entry_embeddings must not block startup")
	}
	status, err := s.MigrationStatus(ctx)
	if err != nil {
		t.Fatalf("migration status: %v", err)
	}
	if status.NeedsSchemaMigration {
		t.Fatal("optional add-on must not mark schema migration as required")
	}
	found := false
	for _, name := range status.OptionalMigrations {
		if name == "entry_embeddings" {
			found = true
		}
	}
	if !found {
		t.Fatalf("optional migration not reported: %+v", status.OptionalMigrations)
	}

	// An explicit migrate creates the table (and its delete trigger).
	if _, err := s.ApplyMigration(ctx); err != nil {
		t.Fatalf("ApplyMigration: %v", err)
	}
	if !s.HasEmbeddingTable(ctx) {
		t.Fatal("entry_embeddings missing after explicit migrate")
	}
	var triggerCount int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name='entry_embeddings_ad'`).
		Scan(&triggerCount); err != nil {
		t.Fatalf("count trigger: %v", err)
	}
	if triggerCount != 1 {
		t.Fatalf("delete trigger count = %d, want 1", triggerCount)
	}

	// Second run stays a no-op.
	if _, err := s.ApplyMigration(ctx); err != nil {
		t.Fatalf("second ApplyMigration: %v", err)
	}
	status, err = s.MigrationStatus(ctx)
	if err != nil {
		t.Fatalf("migration status after: %v", err)
	}
	if len(status.OptionalMigrations) != 0 {
		t.Fatalf("optional migrations still reported after migrate: %+v", status.OptionalMigrations)
	}
}
