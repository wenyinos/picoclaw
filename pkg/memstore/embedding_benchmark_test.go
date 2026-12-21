package memstore

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"testing"
)

func TestCosineSimilarityBlobEquivalent(t *testing.T) {
	cases := []struct {
		name string
		a    []float32
		b    []float32
	}{
		{
			name: "identical",
			a:    []float32{1, 2, 3, 4},
			b:    []float32{1, 2, 3, 4},
		},
		{
			name: "orthogonal",
			a:    []float32{1, 0, -1, 0},
			b:    []float32{0, 1, 0, -1},
		},
		{
			name: "opposite",
			a:    []float32{0.5, -1.5, 2.5},
			b:    []float32{-0.5, 1.5, -2.5},
		},
		{
			name: "zero_candidate",
			a:    []float32{1, 2, 3},
			b:    []float32{0, 0, 0},
		},
		{
			name: "zero_query",
			a:    []float32{0, 0, 0},
			b:    []float32{1, 2, 3},
		},
		{
			name: "dimension_mismatch",
			a:    []float32{1, 2},
			b:    []float32{1, 2, 3},
		},
		{
			name: "empty",
			a:    nil,
			b:    nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			blob := encodeVector(tc.b)
			want := cosineSimilarity(tc.a, tc.b)
			got := cosineSimilarityBlob(tc.a, vectorNorm(tc.a), blob)
			if math.Abs(got-want) > 1e-12 {
				t.Fatalf("cosineSimilarityBlob() = %.15f, want %.15f", got, want)
			}
		})
	}

	query := []float32{0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8}
	blob := encodeVector(query)
	qNorm := vectorNorm(query)
	allocs := testing.AllocsPerRun(100, func() {
		_ = cosineSimilarityBlob(query, qNorm, blob)
	})
	if allocs != 0 {
		t.Fatalf("cosineSimilarityBlob allocated %.2f times per run, want 0", allocs)
	}
}

func BenchmarkSearchSemanticChunks(b *testing.B) {
	s, err := Open(filepath.Join(b.TempDir(), "memory.db"))
	if err != nil {
		b.Fatalf("Open: %v", err)
	}
	b.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	const (
		entriesCount = 200
		dim          = 64
		model        = "bench-model"
	)

	query := make([]float32, dim)
	query[0] = 1.0

	now := s.now()
	for i := 0; i < entriesCount; i++ {
		id := fmt.Sprintf("bench_entry_%03d", i)
		text := fmt.Sprintf("bench memory entry %03d topic %c %s", i, 'A'+(i%26), randomHex(8))
		norm := Normalize(text)
		hash := ContentHash(norm)
		_, err := s.db.ExecContext(ctx,
			`INSERT INTO entries(id, realm, layer, scope, audience, text, normalized, content_hash,
			   importance, confidence, status, created_at, updated_at, domain_id, row_revision)
			 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, RealmReal, LayerProfile, "user", "all", text, norm, hash,
			0.5, 0.9, StatusActive, now, now, DomainLegacyUnassigned, 1)
		if err != nil {
			b.Fatalf("insert entry(%d): %v", i, err)
		}
		vec := make([]float32, dim)
		vec[i%dim] = 1.0
		if i%20 == 0 {
			vec[0] = 0.9
			vec[1] = 0.1
		}
		err = s.UpsertEmbeddingChunks(ctx, model, id, hash, []EntryEmbeddingChunk{
			{
				EntryID:     id,
				ChunkIndex:  0,
				ChunkHash:   hash,
				ContentHash: hash,
				Vector:      vec,
			},
		})
		if err != nil {
			b.Fatalf("UpsertEmbeddingChunks(%d): %v", i, err)
		}
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		hits, hasTable, err := s.searchSemanticChunks(
			ctx, query, model, 20, 0.50,
			"e.status='active' AND e.domain_id=?", []any{DomainLegacyUnassigned},
		)
		if err != nil {
			b.Fatalf("searchSemanticChunks: %v", err)
		}
		if !hasTable || len(hits) == 0 {
			b.Fatalf("unexpected result: hasTable=%v len=%d", hasTable, len(hits))
		}
	}
}
