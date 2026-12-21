package memstore

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	embeddingChunkMaxRunes     = 600
	embeddingChunkMinRunes     = 80
	embeddingChunkOverlapRunes = 80
	embeddingChunkMaxPerEntry  = 32
)

// EntryEmbeddingChunk is one vector row for a segment of a long entry.
type EntryEmbeddingChunk struct {
	EntryID     string
	ChunkIndex  int
	ChunkHash   string
	ContentHash string
	Vector      []float32
}

// PendingEmbeddingChunk describes one active entry whose chunk vectors are
// missing or stale for the requested model.
type PendingEmbeddingChunk struct {
	EntryID     string
	Text        string
	ContentHash string
}

// HasEmbeddingChunkTable reports whether the optional chunk table exists.
func (s *Store) HasEmbeddingChunkTable(ctx context.Context) bool {
	return s.embeddingChunkTableExists(ctx)
}

func (s *Store) embeddingChunkTableExists(ctx context.Context) bool {
	rev := s.revision.Load()
	s.embedCacheMu.RLock()
	if s.embedChunkTableExists {
		s.embedCacheMu.RUnlock()
		return true
	}
	if s.embedChunkTableChecked && s.embedChunkTableCheckedRev == rev {
		s.embedCacheMu.RUnlock()
		return false
	}
	s.embedCacheMu.RUnlock()

	var one int
	err := s.db.QueryRowContext(ctx,
		`SELECT 1 FROM sqlite_master WHERE type='table' AND name='entry_embedding_chunks'`).Scan(&one)
	exists := err == nil

	s.embedCacheMu.Lock()
	if exists {
		s.embedChunkTableExists = true
	}
	s.embedChunkTableChecked = true
	s.embedChunkTableCheckedRev = rev
	s.embedCacheMu.Unlock()
	return exists
}

// embeddingChunkRowsExist reports whether any chunk rows exist for a model.
// An existing but empty table must not suppress the legacy whole-entry
// fallback, while a populated table that yields no hits above the threshold
// must return empty instead of silently using the old vectors.
func (s *Store) embeddingChunkRowsExist(ctx context.Context, model string) bool {
	var one int
	err := s.db.QueryRowContext(ctx,
		`SELECT 1 FROM entry_embedding_chunks WHERE model=? LIMIT 1`, model).Scan(&one)
	return err == nil
}

// PendingEmbeddingChunks lists active entries that have no current chunk set.
// One entry is the unit of work so a text change atomically replaces all its
// chunks instead of mixing old and new segments.
func (s *Store) PendingEmbeddingChunks(ctx context.Context, model string, limit int) ([]PendingEmbeddingChunk, error) {
	model = strings.TrimSpace(model)
	if model == "" || !s.embeddingChunkTableExists(ctx) {
		return nil, nil
	}
	if limit <= 0 || limit > 128 {
		limit = 32
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT e.id, e.text, e.content_hash
		 FROM entries e
		 WHERE e.status='active'
		   AND NOT EXISTS (
		     SELECT 1 FROM entry_embedding_chunks c
		     WHERE c.entry_id=e.id AND c.model=? AND c.content_hash=e.content_hash
		   )
		 ORDER BY e.updated_at ASC
		 LIMIT ?`, model, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PendingEmbeddingChunk{}
	for rows.Next() {
		var p PendingEmbeddingChunk
		if err := rows.Scan(&p.EntryID, &p.Text, &p.ContentHash); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CountPendingEmbeddingChunks counts active entries missing a current chunk
// set. It intentionally counts entries, not chunks, so progress matches the
// entry-oriented background worker.
func (s *Store) CountPendingEmbeddingChunks(ctx context.Context, model string) (int, error) {
	model = strings.TrimSpace(model)
	if model == "" || !s.embeddingChunkTableExists(ctx) {
		return 0, nil
	}
	var count int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM entries e
		 WHERE e.status='active'
		   AND NOT EXISTS (
		     SELECT 1 FROM entry_embedding_chunks c
		     WHERE c.entry_id=e.id AND c.model=? AND c.content_hash=e.content_hash
		   )`, model).Scan(&count)
	if err != nil {
		return 0, err
	}
	return count, nil
}

// UpsertEmbeddingChunks atomically replaces all chunks for one entry/model.
func (s *Store) UpsertEmbeddingChunks(
	ctx context.Context,
	model, entryID, contentHash string,
	chunks []EntryEmbeddingChunk,
) error {
	model = strings.TrimSpace(model)
	entryID = strings.TrimSpace(entryID)
	if model == "" || entryID == "" {
		return fmt.Errorf("memstore: embedding chunk needs model and entry id")
	}
	if !s.embeddingChunkTableExists(ctx) {
		return fmt.Errorf("memstore: entry_embedding_chunks table is missing; run: picoclaw memory migrate")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM entry_embedding_chunks WHERE entry_id=? AND model=?`, entryID, model); err != nil {
		return err
	}
	now := s.now()
	for _, chunk := range chunks {
		if len(chunk.Vector) == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO entry_embedding_chunks(
				entry_id, model, chunk_index, chunk_hash, content_hash, dim, vector, created_at)
			 VALUES(?,?,?,?,?,?,?,?)`,
			entryID, model, chunk.ChunkIndex, chunk.ChunkHash, contentHash,
			len(chunk.Vector), encodeVector(chunk.Vector), now); err != nil {
			return err
		}
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// SplitTextForEmbedding splits long memory text on blank lines and section
// headings, keeps the first-line title as context for every chunk, and caps
// chunk length at embeddingChunkMaxRunes with a small overlap.
func SplitTextForEmbedding(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	title := ""
	if len(lines) > 0 {
		first := strings.TrimSpace(lines[0])
		if strings.HasPrefix(first, "【") && strings.Contains(first, "】") {
			title = first
		}
	}
	var segments []string
	var current []string
	flush := func() {
		joined := strings.TrimSpace(strings.Join(current, "\n"))
		if joined != "" {
			segments = append(segments, joined)
		}
		current = nil
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			flush()
			continue
		}
		if isChunkHeading(trimmed) && len(current) > 0 {
			flush()
		}
		current = append(current, line)
	}
	flush()

	var merged []string
	for _, segment := range segments {
		if len(merged) == 0 {
			merged = append(merged, segment)
			continue
		}
		last := len(merged) - 1
		if utf8.RuneCountInString(merged[last]) < embeddingChunkMinRunes &&
			utf8.RuneCountInString(merged[last])+utf8.RuneCountInString(segment) <= embeddingChunkMaxRunes {
			merged[last] += "\n" + segment
		} else {
			merged = append(merged, segment)
		}
	}

	var chunks []string
	for _, segment := range merged {
		chunks = append(chunks, splitChunkRunes(segment)...)
	}
	if len(chunks) == 0 {
		chunks = []string{text}
	}
	if len(chunks) > embeddingChunkMaxPerEntry {
		limit := embeddingChunkMaxPerEntry
		chunks[limit-1] = strings.Join(chunks[limit-1:], "\n")
		chunks = chunks[:limit]
	}
	for i, chunk := range chunks {
		chunk = strings.TrimSpace(chunk)
		if title != "" && !strings.HasPrefix(chunk, title) {
			chunk = title + "\n" + chunk
		}
		chunks[i] = chunk
	}
	return chunks
}

func isChunkHeading(line string) bool {
	if strings.HasPrefix(line, "#") {
		return true
	}
	for _, prefix := range []string{
		"零、", "一、", "二、", "三、", "四、", "五、", "六、", "七、", "八、", "九、", "十、",
		"（一）", "（二）", "（三）", "（四）", "（五）",
	} {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

func splitChunkRunes(text string) []string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) == 0 {
		return nil
	}
	if len(runes) <= embeddingChunkMaxRunes {
		return []string{string(runes)}
	}
	step := embeddingChunkMaxRunes - embeddingChunkOverlapRunes
	if step <= 0 {
		step = embeddingChunkMaxRunes
	}
	var out []string
	for start := 0; start < len(runes); start += step {
		end := start + embeddingChunkMaxRunes
		if end > len(runes) {
			end = len(runes)
		}
		out = append(out, string(runes[start:end]))
		if end == len(runes) {
			break
		}
	}
	return out
}

// searchSemanticChunks returns the best chunk score per entry. The returned
// vector is the best-matching chunk vector and is used by MMR diversity.
func (s *Store) searchSemanticChunks(
	ctx context.Context,
	queryVector []float32,
	model string,
	topK int,
	minScore float64,
	base string,
	args []any,
) (map[string]semanticHit, bool, error) {
	if !s.embeddingChunkTableExists(ctx) {
		return nil, false, nil
	}
	qargs := append([]any{model}, args...)
	rows, err := s.db.QueryContext(ctx,
		`SELECT c.entry_id, c.chunk_index, c.vector
		 FROM entry_embedding_chunks c
		 JOIN entries e ON e.id=c.entry_id
		 WHERE c.model=? AND c.content_hash=e.content_hash AND `+base, qargs...)
	if err != nil {
		return nil, true, err
	}
	defer rows.Close()
	queryNorm := vectorNorm(queryVector)
	best := map[string]semanticHit{}
	for rows.Next() {
		var id string
		var chunkIndex int
		var blob []byte
		if err := rows.Scan(&id, &chunkIndex, &blob); err != nil {
			return nil, true, err
		}
		score := cosineSimilarityBlob(queryVector, queryNorm, blob)
		if score < minScore {
			continue
		}
		if prev, ok := best[id]; !ok || score > prev.Score {
			best[id] = semanticHit{Score: score, Vector: decodeVector(blob), ChunkIndex: chunkIndex}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, true, err
	}
	if len(best) == 0 {
		return best, true, nil
	}
	type ranked struct {
		id  string
		hit semanticHit
	}
	items := make([]ranked, 0, len(best))
	for id, hit := range best {
		items = append(items, ranked{id: id, hit: hit})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].hit.Score > items[j].hit.Score })
	if len(items) > topK {
		items = items[:topK]
	}
	out := make(map[string]semanticHit, len(items))
	for _, item := range items {
		out[item.id] = item.hit
	}
	return out, true, nil
}
