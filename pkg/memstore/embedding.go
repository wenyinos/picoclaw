package memstore

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"
)

// EntryEmbedding is one stored vector for an entry under one embedding model.
type EntryEmbedding struct {
	EntryID     string
	Vector      []float32
	ContentHash string
}

// EmbeddingPending describes an active entry that still needs a vector for the
// given model (missing row or stale content hash).
type EmbeddingPending struct {
	EntryID     string
	Text        string
	ContentHash string
}

// HasEmbeddingTable reports whether the optional entry_embeddings table exists.
// Older v4 databases created before the semantic add-on return false and the
// channel stays disabled until an explicit migrate.
func (s *Store) HasEmbeddingTable(ctx context.Context) bool {
	return s.embeddingTableExists(ctx)
}

func (s *Store) embeddingTableExists(ctx context.Context) bool {
	var one int
	err := s.db.QueryRowContext(ctx,
		`SELECT 1 FROM sqlite_master WHERE type='table' AND name='entry_embeddings'`).Scan(&one)
	return err == nil
}

// PendingEmbeddingEntries lists active entries whose stored vector for the
// model is missing or does not match the current content hash. Results are
// oldest-updated first so backfills rotate naturally.
func (s *Store) PendingEmbeddingEntries(ctx context.Context, model string, limit int) ([]EmbeddingPending, error) {
	model = strings.TrimSpace(model)
	if model == "" {
		return nil, nil
	}
	if !s.embeddingTableExists(ctx) {
		return nil, nil
	}
	if limit <= 0 || limit > 128 {
		limit = 32
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT e.id, e.text, e.content_hash
		 FROM entries e
		 LEFT JOIN entry_embeddings ee ON ee.entry_id=e.id AND ee.model=?
		 WHERE e.status='active'
		   AND (ee.entry_id IS NULL OR ee.content_hash<>e.content_hash)
		 ORDER BY e.updated_at ASC
		 LIMIT ?`, model, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EmbeddingPending{}
	for rows.Next() {
		var p EmbeddingPending
		if err := rows.Scan(&p.EntryID, &p.Text, &p.ContentHash); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CountPendingEmbeddingEntries counts active entries whose vector for the
// model is missing or stale. It is used by the manual backfill report.
func (s *Store) CountPendingEmbeddingEntries(ctx context.Context, model string) (int, error) {
	model = strings.TrimSpace(model)
	if model == "" || !s.embeddingTableExists(ctx) {
		return 0, nil
	}
	var count int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*)
		 FROM entries e
		 LEFT JOIN entry_embeddings ee ON ee.entry_id=e.id AND ee.model=?
		 WHERE e.status='active'
		   AND (ee.entry_id IS NULL OR ee.content_hash<>e.content_hash)`, model).Scan(&count)
	if err != nil {
		return 0, err
	}
	return count, nil
}

// UpsertEntryEmbeddings stores vectors for one model in a single transaction.
// Rows are keyed by (entry_id, model): switching models keeps old vectors
// isolated instead of overwriting them, and a corrected entry's new hash
// replaces the stale row in place.
func (s *Store) UpsertEntryEmbeddings(ctx context.Context, model string, rows []EntryEmbedding) error {
	model = strings.TrimSpace(model)
	if model == "" || len(rows) == 0 {
		return nil
	}
	if !s.embeddingTableExists(ctx) {
		return fmt.Errorf("memstore: entry_embeddings table is missing; run: picoclaw memory migrate")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := s.now()
	for _, row := range rows {
		if strings.TrimSpace(row.EntryID) == "" || len(row.Vector) == 0 {
			continue
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO entry_embeddings(entry_id, model, dim, vector, content_hash, created_at)
			 VALUES(?,?,?,?,?,?)
			 ON CONFLICT(entry_id, model) DO UPDATE SET
			   dim=excluded.dim, vector=excluded.vector,
			   content_hash=excluded.content_hash, created_at=excluded.created_at`,
			row.EntryID, model, len(row.Vector), encodeVector(row.Vector), row.ContentHash, now)
		if err != nil {
			return err
		}
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// searchSemantic scores stored vectors against the query vector. The JOIN with
// entries carries the full permission predicate, so visibility is enforced in
// SQL before any scoring; stale vectors (content hash mismatch) never
// participate. Cosine scores are returned for the top-K entries only.
func (s *Store) searchSemantic(
	ctx context.Context,
	queryVector []float32,
	model string,
	topK int,
	base string,
	args []any,
) (map[string]float64, error) {
	if len(queryVector) == 0 || strings.TrimSpace(model) == "" {
		return nil, nil
	}
	if !s.embeddingTableExists(ctx) {
		return nil, nil
	}
	if topK <= 0 {
		topK = 20
	}
	qargs := append([]any{model}, args...)
	rows, err := s.db.QueryContext(ctx,
		`SELECT ee.entry_id, ee.vector
		 FROM entry_embeddings ee
		 JOIN entries e ON e.id=ee.entry_id
		 WHERE ee.model=? AND ee.content_hash=e.content_hash AND `+base, qargs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type hit struct {
		id    string
		score float64
	}
	hits := []hit{}
	for rows.Next() {
		var id string
		var blob []byte
		if err := rows.Scan(&id, &blob); err != nil {
			return nil, err
		}
		vec := decodeVector(blob)
		score := cosineSimilarity(queryVector, vec)
		if score <= 0 {
			continue
		}
		hits = append(hits, hit{id: id, score: score})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	if len(hits) > topK {
		hits = hits[:topK]
	}
	out := make(map[string]float64, len(hits))
	for _, h := range hits {
		out[h.id] = h.score
	}
	return out, nil
}

// encodeVector renders a float32 vector as a little-endian BLOB.
func encodeVector(vec []float32) []byte {
	buf := make([]byte, 4*len(vec))
	for i, v := range vec {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(v))
	}
	return buf
}

// decodeVector parses the BLOB written by encodeVector.
func decodeVector(blob []byte) []float32 {
	if len(blob)%4 != 0 {
		return nil
	}
	out := make([]float32, len(blob)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(blob[i*4:]))
	}
	return out
}

// cosineSimilarity returns the cosine similarity of two vectors, or 0 when
// either is empty or has a different dimension.
func cosineSimilarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		va, vb := float64(a[i]), float64(b[i])
		dot += va * vb
		na += va * va
		nb += vb * vb
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}
