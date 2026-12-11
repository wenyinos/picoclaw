package memstore

import (
	"context"
	"strings"
	"testing"
)

func TestSplitTextForEmbeddingLongEntry(t *testing.T) {
	var b strings.Builder
	b.WriteString("【长条目标题】\n")
	b.WriteString(strings.Repeat("开头段落内容。", 80))
	b.WriteString("\n\n一、中段主题\n")
	b.WriteString(strings.Repeat("中段内容。", 40))
	b.WriteString("这里提到避孕药只出现一次。")
	b.WriteString(strings.Repeat("中段后续内容。", 60))
	b.WriteString("\n\n二、结尾主题\n")
	b.WriteString(strings.Repeat("结尾内容。", 50))
	text := b.String()
	chunks := SplitTextForEmbedding(text)
	if len(chunks) < 2 {
		t.Fatalf("long entry split into %d chunks, want at least 2", len(chunks))
	}
	found := false
	for _, chunk := range chunks {
		if !strings.HasPrefix(chunk, "【长条目标题】") {
			t.Fatalf("chunk lost title prefix: %q", chunk[:minInt(len(chunk), 30)])
		}
		if strings.Contains(chunk, "避孕药只出现一次") {
			found = true
		}
	}
	if !found {
		t.Fatal("chunk containing the rare keyword was not produced")
	}
	if len(chunks) > embeddingChunkMaxPerEntry {
		t.Fatalf("chunks = %d, want <= %d", len(chunks), embeddingChunkMaxPerEntry)
	}
}

func TestEntryEmbeddingChunks_CreatedSearchAndDelete(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if !s.HasEmbeddingChunkTable(ctx) {
		t.Fatal("fresh database must create entry_embedding_chunks")
	}
	added, err := s.Add(ctx, AddInput{
		Text:  "【长条目】\n无关内容……\n真正主题在这段：火星殖民计划。",
		Layer: LayerEpisodic,
	})
	if err != nil || added.Entry == nil {
		t.Fatalf("add: %+v, %v", added, err)
	}
	entry := added.Entry
	query := []float32{1, 0, 0, 0}
	chunks := []EntryEmbeddingChunk{
		{EntryID: entry.ID, ChunkIndex: 0, ChunkHash: "a", ContentHash: entry.ContentHash, Vector: []float32{0, 1, 0, 0}},
		{EntryID: entry.ID, ChunkIndex: 1, ChunkHash: "b", ContentHash: entry.ContentHash, Vector: query},
	}
	if err := s.UpsertEmbeddingChunks(ctx, "test-embed", entry.ID, entry.ContentHash, chunks); err != nil {
		t.Fatalf("upsert chunks: %v", err)
	}
	pending, err := s.PendingEmbeddingChunks(ctx, "test-embed", 10)
	if err != nil {
		t.Fatalf("pending chunks: %v", err)
	}
	if len(pending) != 0 {
		t.Fatalf("pending after chunk upsert = %d, want 0", len(pending))
	}
	got, err := s.Search(ctx, SearchOptions{
		Query: "完全无关的查询词", Channel: "pico", DomainID: DomainLegacyUnassigned,
		QueryVector: query, EmbeddingModel: "test-embed", Limit: 10,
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
		t.Fatalf("best chunk did not recall the entry, results = %d", len(got))
	}
	if _, err := s.Forget(ctx, entry.ID, false); err != nil {
		t.Fatalf("forget: %v", err)
	}
	var count int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM entry_embedding_chunks`).Scan(&count); err != nil {
		t.Fatalf("count chunks: %v", err)
	}
	if count != 0 {
		t.Fatalf("chunks after forget = %d, want 0", count)
	}
}

func TestEntryEmbeddingChunks_StaleSetIgnored(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	added, err := s.Add(ctx, AddInput{Text: "用户喜欢乌龙茶", Layer: LayerEpisodic})
	if err != nil || added.Entry == nil {
		t.Fatalf("add: %+v, %v", added, err)
	}
	entry := added.Entry
	if err := s.UpsertEmbeddingChunks(ctx, "test-embed", entry.ID, "stale", []EntryEmbeddingChunk{{
		EntryID: entry.ID, ChunkIndex: 0, ChunkHash: "a",
		Vector: []float32{1, 0, 0},
	}}); err != nil {
		t.Fatalf("upsert chunks: %v", err)
	}
	// The stored content hash differs from the entry, so the chunk must not
	// participate and the entry must be reported as pending for that model.
	pending, err := s.PendingEmbeddingChunks(ctx, "test-embed", 10)
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(pending) != 1 || pending[0].EntryID != entry.ID {
		t.Fatalf("pending = %+v, want stale entry", pending)
	}
}

func TestChunkTableOptionalMigrationIdempotent(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if _, err := s.db.ExecContext(ctx, `DROP TRIGGER IF EXISTS entry_embedding_chunks_ad`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `DROP TABLE IF EXISTS entry_embedding_chunks`); err != nil {
		t.Fatal(err)
	}
	if s.HasEmbeddingChunkTable(ctx) {
		t.Fatal("chunk table should be missing for this test")
	}
	status, err := s.MigrationStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.NeedsSchemaMigration {
		t.Fatal("optional chunk table must not require a main schema migration")
	}
	found := false
	for _, item := range status.OptionalMigrations {
		if item == "entry_embedding_chunks" {
			found = true
		}
	}
	if !found {
		t.Fatalf("optional migration not reported: %+v", status.OptionalMigrations)
	}
	if _, err := s.ApplyMigration(ctx); err != nil {
		t.Fatalf("ApplyMigration: %v", err)
	}
	if !s.HasEmbeddingChunkTable(ctx) {
		t.Fatal("chunk table missing after explicit migrate")
	}
	if _, err := s.ApplyMigration(ctx); err != nil {
		t.Fatalf("second ApplyMigration: %v", err)
	}
	status, err = s.MigrationStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range status.OptionalMigrations {
		if item == "entry_embedding_chunks" {
			t.Fatal("chunk table still reported after migrate")
		}
	}
}
