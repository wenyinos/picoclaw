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

func (s *Store) invalidateEmbeddingCache() {
	s.embedCacheMu.Lock()
	s.embedTableExists = false
	s.embedTableChecked = false
	s.embedTableCheckedRev = 0
	s.embedChunkTableExists = false
	s.embedChunkTableChecked = false
	s.embedChunkTableCheckedRev = 0
	s.unchunkedCacheRev = 0
	s.unchunkedCache = nil
	s.embedCacheMu.Unlock()
}

func (s *Store) embeddingTableExists(ctx context.Context) bool {
	rev := s.revision.Load()
	s.embedCacheMu.RLock()
	if s.embedTableExists {
		s.embedCacheMu.RUnlock()
		return true
	}
	if s.embedTableChecked && s.embedTableCheckedRev == rev {
		s.embedCacheMu.RUnlock()
		return false
	}
	s.embedCacheMu.RUnlock()

	var one int
	err := s.db.QueryRowContext(ctx,
		`SELECT 1 FROM sqlite_master WHERE type='table' AND name='entry_embeddings'`).Scan(&one)
	exists := err == nil

	s.embedCacheMu.Lock()
	if exists {
		s.embedTableExists = true
	}
	s.embedTableChecked = true
	s.embedTableCheckedRev = rev
	s.embedCacheMu.Unlock()
	return exists
}

// hasUnchunkedEntries reports whether any active entry still has a current
// whole-entry embedding without a corresponding chunk set for the model. The
// result is cached per (revision, model) so fully chunked stores skip the
// secondary full-table scan.
func (s *Store) hasUnchunkedEntries(ctx context.Context, model string) bool {
	rev := s.revision.Load()
	s.embedCacheMu.RLock()
	if s.unchunkedCacheRev == rev && s.unchunkedCache != nil {
		if v, ok := s.unchunkedCache[model]; ok {
			s.embedCacheMu.RUnlock()
			return v
		}
	}
	s.embedCacheMu.RUnlock()

	var one int
	err := s.db.QueryRowContext(ctx,
		`SELECT 1
		 FROM entry_embeddings ee
		 JOIN entries e ON e.id=ee.entry_id
		 WHERE e.status='active' AND ee.model=? AND ee.content_hash=e.content_hash
		   AND NOT EXISTS (
		     SELECT 1 FROM entry_embedding_chunks c
		     WHERE c.entry_id=e.id AND c.model=ee.model AND c.content_hash=e.content_hash
		   )
		 LIMIT 1`, model).Scan(&one)
	has := err == nil

	s.embedCacheMu.Lock()
	if s.unchunkedCacheRev != rev || s.unchunkedCache == nil {
		s.unchunkedCacheRev = rev
		s.unchunkedCache = make(map[string]bool)
	}
	s.unchunkedCache[model] = has
	s.embedCacheMu.Unlock()
	return has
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

// semanticHit is one entry-level semantic result. Vector is the entry vector,
// or the best-matching chunk vector when chunk indexing is active.
type semanticHit struct {
	Score      float64
	Vector     []float32
	ChunkIndex int
	WholeEntry bool
}

// searchSemantic scores stored vectors against the query vector. The JOIN with
// entries carries the full permission predicate, so visibility is enforced in
// SQL before any scoring; stale vectors (content hash mismatch) never
// participate. When the optional chunk table exists and has rows for this
// model, entry scores use the best matching chunk instead of one averaged
// whole-entry vector.
func (s *Store) searchSemantic(
	ctx context.Context,
	queryVector []float32,
	model string,
	topK int,
	minScore float64,
	base string,
	args []any,
) (map[string]semanticHit, error) {
	if len(queryVector) == 0 || strings.TrimSpace(model) == "" {
		return nil, nil
	}
	hasEntryTable := s.embeddingTableExists(ctx)
	hasChunkTable := s.embeddingChunkTableExists(ctx)
	if !hasEntryTable && !hasChunkTable {
		return nil, nil
	}
	if topK <= 0 {
		topK = 20
	}
	if minScore < 0 {
		minScore = 0
	}
	if hasChunkTable && s.embeddingChunkRowsExist(ctx, model) {
		hits, _, err := s.searchSemanticChunks(ctx, queryVector, model, topK, minScore, base, args)
		if err != nil {
			return nil, err
		}
		// Entries that do not have a current chunk set yet keep using their
		// whole-entry vector during the gradual backfill. Once an entry has
		// chunks, only chunk scores participate (the threshold is not bypassed).
		if hasEntryTable && s.hasUnchunkedEntries(ctx, model) {
			fallback, err := s.searchSemanticEntryVectors(
				ctx, queryVector, model, topK, minScore, base, args, true)
			if err != nil {
				return nil, err
			}
			for id, hit := range fallback {
				if _, exists := hits[id]; !exists {
					hits[id] = hit
				}
			}
		}
		return trimSemanticHits(hits, topK), nil
	}
	if !hasEntryTable {
		return nil, nil
	}
	return s.searchSemanticEntryVectors(ctx, queryVector, model, topK, minScore, base, args, false)
}

// searchSemanticEntryVectors scores the original whole-entry vectors. When
// onlyMissingChunks is true, entries that already have a current chunk set are
// excluded so the chunk path remains authoritative for them.
func (s *Store) searchSemanticEntryVectors(
	ctx context.Context,
	queryVector []float32,
	model string,
	topK int,
	minScore float64,
	base string,
	args []any,
	onlyMissingChunks bool,
) (map[string]semanticHit, error) {
	if !s.embeddingTableExists(ctx) {
		return nil, nil
	}
	where := `ee.model=? AND ee.content_hash=e.content_hash AND ` + base
	if onlyMissingChunks && s.embeddingChunkTableExists(ctx) {
		where += ` AND NOT EXISTS (
			SELECT 1 FROM entry_embedding_chunks c
			WHERE c.entry_id=e.id AND c.model=ee.model AND c.content_hash=e.content_hash)`
	}
	qargs := append([]any{model}, args...)
	rows, err := s.db.QueryContext(ctx,
		`SELECT ee.entry_id, ee.vector
		 FROM entry_embeddings ee
		 JOIN entries e ON e.id=ee.entry_id
		 WHERE `+where, qargs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	queryNorm := vectorNorm(queryVector)
	hits := []struct {
		id  string
		hit semanticHit
	}{}
	for rows.Next() {
		var id string
		var blob []byte
		if err := rows.Scan(&id, &blob); err != nil {
			return nil, err
		}
		score := cosineSimilarityBlob(queryVector, queryNorm, blob)
		if score < minScore {
			continue
		}
		vec := decodeVector(blob)
		hits = append(hits, struct {
			id  string
			hit semanticHit
		}{id: id, hit: semanticHit{
			Score: score, Vector: vec, ChunkIndex: -1, WholeEntry: onlyMissingChunks,
		}})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].hit.Score > hits[j].hit.Score })
	if len(hits) > topK {
		hits = hits[:topK]
	}
	out := make(map[string]semanticHit, len(hits))
	for _, h := range hits {
		out[h.id] = h.hit
	}
	return out, nil
}

func trimSemanticHits(in map[string]semanticHit, topK int) map[string]semanticHit {
	if len(in) <= topK {
		return in
	}
	type ranked struct {
		id  string
		hit semanticHit
	}
	items := make([]ranked, 0, len(in))
	for id, hit := range in {
		items = append(items, ranked{id: id, hit: hit})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].hit.Score > items[j].hit.Score })
	out := make(map[string]semanticHit, topK)
	for _, item := range items[:topK] {
		out[item.id] = item.hit
	}
	return out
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

// vectorNorm returns the L2 norm of a float32 vector.
func vectorNorm(v []float32) float64 {
	var sum float64
	for i := range v {
		x := float64(v[i])
		sum += x * x
	}
	return math.Sqrt(sum)
}

// cosineSimilarityBlob computes cosine similarity directly from a little-endian
// float32 BLOB without allocating a decoded []float32 slice.
func cosineSimilarityBlob(query []float32, queryNorm float64, blob []byte) float64 {
	if len(query) == 0 || queryNorm == 0 || len(blob) != len(query)*4 {
		return 0
	}
	var dot, nb float64
	for i := range query {
		vb := float64(math.Float32frombits(binary.LittleEndian.Uint32(blob[i*4:])))
		dot += float64(query[i]) * vb
		nb += vb * vb
	}
	if nb == 0 {
		return 0
	}
	return dot / (queryNorm * math.Sqrt(nb))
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
