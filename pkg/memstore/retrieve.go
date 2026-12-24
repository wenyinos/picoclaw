package memstore

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sipeed/picoclaw/pkg/logger"
)

// EstimateTokens is a cheap mixed Chinese/English token estimate.
func EstimateTokens(s string) int {
	runes := utf8.RuneCountInString(s)
	if runes == 0 {
		return 0
	}
	return (runes + 1) / 2
}

// Search scores active entries for a query using the hybrid channels
// (anchor, FTS, LIKE, temporal) and returns the top matches.
func (s *Store) Search(ctx context.Context, opts SearchOptions) ([]Entry, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}

	scored, err := s.retrieveCandidates(ctx, opts, false)
	if err != nil {
		return nil, err
	}
	limit := opts.Limit
	if limit <= 0 || limit > 500 {
		limit = 300
	}
	if len(scored) > limit {
		scored = scored[:limit]
	}
	out := make([]Entry, 0, len(scored))
	for _, item := range scored {
		out = append(out, item.entry)
	}
	return out, nil
}

type scoredEntry struct {
	entry  Entry
	score  float64
	anchor float64
	pinned bool
	vector []float32
}

// retrieveCandidates merges the four retrieval channels. Permission filters
// (status/realm/scope/audience/domain) run in SQL before LIMIT, so an
// invisible candidate can never crowd out a visible memory (B07).
func (s *Store) retrieveCandidates(ctx context.Context, opts SearchOptions, admin bool) ([]scoredEntry, error) {
	where := []string{"1=1"}
	args := []any{}

	status := strings.TrimSpace(opts.Status)
	if status == "" {
		status = StatusActive
	}
	if !strings.EqualFold(status, "all") {
		where = append(where, "e.status=?")
		args = append(args, status)
	}
	if opts.Realm != "" {
		where = append(where, "e.realm=?")
		args = append(args, opts.Realm)
	}
	if !admin && !opts.IncludeFic {
		where = append(where, "e.realm IN ('real','work')")
	}
	// Group and public chats only see real, explicitly shared facts. This is an
	// intersection: an explicit work/fictional realm above cannot widen it.
	if isSharedChatKind(opts.ChatKindHint) {
		where = append(where, "e.realm='real'")
	}
	if opts.Layer != "" {
		where = append(where, "e.layer=?")
		args = append(args, opts.Layer)
	} else if !admin && !opts.AllLayers {
		where = append(where, "e.layer IN ('relationship','episodic','procedural')")
	}
	if opts.Predicate != "" {
		where = append(where, "e.predicate=?")
		args = append(args, opts.Predicate)
	}
	if opts.Facet != "" {
		where = append(where, "e.facet=?")
		args = append(args, opts.Facet)
	}
	if opts.Scope != "" {
		where = append(where, "e.scope=?")
		args = append(args, opts.Scope)
	}
	if opts.Audience != "" {
		where = append(where, "e.audience=?")
		args = append(args, opts.Audience)
	}
	if !admin || opts.ExcludeExpired {
		if opts.ExcludeExpired {
			where = append(where, "(e.expires_at IS NULL OR e.expires_at > ?)")
			args = append(args, s.now())
		}
	}
	if !admin {
		// Empty domain is not "all domains": callers without an ownership
		// binding read only the isolated legacy partition.
		domainID := strings.TrimSpace(opts.DomainID)
		if domainID == "" {
			domainID = DomainLegacyUnassigned
		}
		where = append(where, "e.domain_id=?")
		args = append(args, domainID)

		audience, audienceArgs := audienceSQLFor(opts.ChatKindHint, opts.Channel, opts.PrivateChannelExclusions)
		where = append(where, audience)
		args = append(args, audienceArgs...)
	}
	base := strings.Join(where, " AND ")

	semanticHits := map[string]semanticHit{}
	ftsRanks := map[string]float64{}
	byID := map[string]Entry{}
	addEntry := func(e Entry) { byID[e.ID] = e }
	temporalIDs := map[string]bool{}

	// Channel 1: anchor. Visible rows are selected in SQL first; the limit is
	// a scan guard, not a visibility cut.
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+entryColumns+` FROM entries e WHERE `+base+` ORDER BY e.updated_at DESC LIMIT 800`, args...)
	if err != nil {
		return nil, err
	}
	queryNorm := Normalize(opts.Query)
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		addEntry(e)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	profile := AnalyzeQuery(opts.Query)
	minScore := opts.RetrievalMinScore
	if minScore <= 0 {
		minScore = DefaultRetrievalMinScore
	}
	semanticMin := opts.SemanticMinSimilarity
	if semanticMin <= 0 {
		semanticMin = DefaultSemanticMinSimilarity
	}

	if queryNorm != "" {
		// Channel 2: FTS, only when the phrase has at least three runes.
		match, likeTerms := buildFTSQuery(opts.Query)
		ftsHits := 0
		if match != "" && s.ftsTableExists(ctx) {
			hits, err := s.searchFTS(ctx, opts.Query, 100, base, args)
			if err != nil {
				logger.DebugCF("memstore", "retrieval channel failed", map[string]any{
					"channel": "fts",
					"error":   err.Error(),
				})
			} else {
				ftsHits = len(hits)
				missingIDs := make([]string, 0, len(hits))
				for _, hit := range hits {
					ftsRanks[hit.EntryID] = hit.Rank
					if _, ok := byID[hit.EntryID]; !ok {
						missingIDs = append(missingIDs, hit.EntryID)
					}
				}
				loaded, err := s.loadEntriesByIDs(ctx, missingIDs, base, args)
				if err != nil {
					logger.DebugCF("memstore", "retrieval channel failed", map[string]any{
						"channel": "fts_load",
						"error":   err.Error(),
					})
				} else {
					for _, e := range loaded {
						addEntry(e)
					}
				}
			}
		}
		// Channel 3: LIKE. Short queries always use it; longer queries keep a
		// real fallback too (B09). The filter runs in SQL, so the LIMIT counts
		// visible rows.
		if len(likeTerms) > 0 || ftsHits < 5 {
			var missingIDs []string
			for _, term := range likeTerms {
				ids, err := s.searchLike(ctx, term, 100, base, args)
				if err != nil {
					return nil, err
				}
				for _, id := range ids {
					if _, ok := byID[id]; !ok {
						missingIDs = append(missingIDs, id)
					}
				}
			}
			loaded, err := s.loadEntriesByIDs(ctx, missingIDs, base, args)
			if err != nil {
				logger.DebugCF("memstore", "retrieval channel failed", map[string]any{
					"channel": "like_load",
					"error":   err.Error(),
				})
			} else {
				for _, e := range loaded {
					addEntry(e)
				}
			}
		}
		// Channel 4: temporal overlap. A pure time hit is a first-class
		// relevance signal, not a keyword by-product (B08).
		if hint := ParseRelativeTime(opts.Query, time.Now(), time.Local); hint != nil {
			from, to := hintRange(hint)
			if from != 0 && to > from {
				tq := `SELECT ` + entryColumns + ` FROM entries e WHERE ` + base + ` AND (
					(e.event_at IS NOT NULL AND e.event_at >= ? AND e.event_at < ?)
					OR (e.event_start IS NOT NULL AND e.event_start < ? AND COALESCE(e.event_end, ?) > ?)
					OR (e.valid_from IS NOT NULL AND e.valid_from < ? AND COALESCE(e.valid_to, ?) > ?))`
				targs := append(append([]any{}, args...), from, to, to, to, from, to, to, from)
				trows, err := s.db.QueryContext(ctx, tq, targs...)
				if err != nil {
					logger.DebugCF("memstore", "retrieval channel failed", map[string]any{
						"channel": "temporal",
						"error":   err.Error(),
					})
				} else {
					for trows.Next() {
						e, err := scanEntry(trows)
						if err != nil {
							_ = trows.Close()
							return nil, err
						}
						addEntry(e)
						temporalIDs[e.ID] = true
					}
					_ = trows.Close()
					if err := trows.Err(); err != nil {
						return nil, err
					}
				}
			}
		}
		// Classify before the semantic call: a short keyword query that already has
		// lexical evidence stays lexical-first, while a short query with no hit
		// may use semantic fallback only above a high floor (metaphor rescue).
		hasLexical := len(ftsRanks) > 0
		if !hasLexical && queryNorm != "" {
			for _, e := range byID {
				if keywordScore(e, queryNorm) >= 0.20 {
					hasLexical = true
					break
				}
			}
		}
		if profile.Mode == QueryModeKeyword {
			if !hasLexical {
				profile.Mode = QueryModeHybrid
			} else if minScore < 0.15 {
				minScore = 0.15
			}
		}
		// Short queries are precision-sensitive: semantic evidence must be
		// strong, because a short generic profile can otherwise match anything.
		if profile.Mode == QueryModeKeyword || profile.RuneCount <= 8 {
			if semanticMin < 0.65 {
				semanticMin = 0.65
			}
		}

		// Channel 5: semantic similarity. Optional: only when the caller
		// supplied a query vector and model. Permission filters run in SQL via
		// the shared base predicate, and stale vectors never participate.
		if len(opts.QueryVector) > 0 && strings.TrimSpace(opts.EmbeddingModel) != "" {
			hits, err := s.searchSemantic(
				ctx, opts.QueryVector, opts.EmbeddingModel, 20, semanticMin, base, args)
			if err != nil {
				logger.DebugCF("memstore", "retrieval channel failed", map[string]any{
					"channel": "semantic",
					"error":   err.Error(),
				})
			} else {
				missingIDs := make([]string, 0, len(hits))
				for id, hit := range hits {
					if _, ok := byID[id]; !ok {
						missingIDs = append(missingIDs, id)
					}
					semanticHits[id] = hit
				}
				loaded, err := s.loadEntriesByIDs(ctx, missingIDs, base, args)
				if err != nil {
					logger.DebugCF("memstore", "retrieval channel failed", map[string]any{
						"channel": "semantic_load",
						"error":   err.Error(),
					})
				} else {
					for _, e := range loaded {
						addEntry(e)
					}
				}
			}
		}
	}

	now := time.Now().UnixMilli()
	weights := weightsForMode(profile.Mode)
	var maxFTSRank float64
	for _, rank := range ftsRanks {
		if rank > maxFTSRank {
			maxFTSRank = rank
		}
	}
	scored := make([]scoredEntry, 0, len(byID))
	for _, e := range byID {
		anchor := anchorBoost(e, queryNorm)
		var score float64
		if queryNorm == "" {
			score = e.Importance*0.6 + recencyScore(entryTime(e), now)*0.2 + e.EmotionalWeight*0.2
		} else {
			ks := keywordScore(e, queryNorm)
			if temporal := temporalEvidence(e, profile); temporal > 0 {
				ks += temporal
				if ks > 0.90 {
					ks = 0.90
				}
			}
			lexical := ks
			if rank := ftsRanks[e.ID]; rank > 0 && maxFTSRank > 0 {
				ftsNorm := rank / (rank + maxFTSRank)
				lexical = 0.55*ftsNorm + 0.45*ks
			}
			semanticHit, hasSemantic := semanticHits[e.ID]
			semanticSim := semanticHit.Score
			// A query with no meaningful lexical evidence must not pass merely
			// on importance/recency. One or more real channels is required.
			if lexical < 0.15 && anchor < 0.4 && !temporalIDs[e.ID] && !hasSemantic {
				continue
			}
			profileOnly := e.Layer == LayerProfile && lexical == 0 && anchor == 0 && !temporalIDs[e.ID]
			if profileOnly {
				if !hasSemantic || semanticSim < 0.65 {
					continue
				}
			}
			semanticWeight := weights.Semantic
			if hasSemantic && semanticHit.WholeEntry {
				// Whole-entry vectors are only a recall fallback for entries
				// without chunks; do not let them outrank chunk evidence.
				semanticWeight *= 0.4
			}
			if profileOnly {
				semanticWeight *= 0.75
			}
			timeBoost := 0.0
			if temporalIDs[e.ID] {
				timeBoost = weights.Time
			}
			score = lexical*weights.Lexical + anchor*weights.Anchor +
				semanticSim*semanticWeight + e.Importance*weights.Importance +
				recencyScore(entryTime(e), now)*weights.Recency +
				e.EmotionalWeight*weights.Emotional + timeBoost
			// Profile facts belong to the fixed block. A generic tool search
			// must still be able to reach them, but they should not outrank
			// topic memories merely because they are short and high-importance.
			if !admin && opts.AllLayers && opts.Layer == "" && e.Layer == LayerProfile {
				score *= 0.65
			}
			if hasSemantic && semanticHit.ChunkIndex >= 0 {
				chunks := SplitTextForEmbedding(e.Text)
				if semanticHit.ChunkIndex < len(chunks) {
					start := semanticHit.ChunkIndex - 1
					if start < 0 {
						start = 0
					}
					end := semanticHit.ChunkIndex + 2
					if end > len(chunks) {
						end = len(chunks)
					}
					e.MatchedChunk = strings.Join(chunks[start:end], "\n…\n")
					e.MatchedChunkIndex = semanticHit.ChunkIndex
				}
			}
		}
		if !admin && queryNorm != "" && score < minScore {
			continue
		}
		pinned := e.PinnedCore && anchor >= 1.0
		scored = append(scored, scoredEntry{
			entry: e, score: score, anchor: anchor, pinned: pinned,
			vector: semanticHits[e.ID].Vector,
		})
	}

	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].pinned != scored[j].pinned {
			return scored[i].pinned
		}
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		if scored[i].entry.UpdatedAt != scored[j].entry.UpdatedAt {
			return scored[i].entry.UpdatedAt > scored[j].entry.UpdatedAt
		}
		return scored[i].entry.ID < scored[j].entry.ID
	})
	scored = dedupeScored(scored)
	mmrTopK := len(scored)
	if opts.Limit > 0 {
		offset := opts.Offset
		if offset < 0 {
			offset = 0
		}
		if k := maxInt((offset+opts.Limit)*4, 64); k < mmrTopK {
			mmrTopK = k
		}
	}
	scored = applyMMRTopK(scored, 0.75, mmrTopK)
	if !admin && opts.IncludeFic {
		scored = interleaveRealms(scored)
	}
	if !admin && opts.AllLayers {
		scored = limitProfileResults(scored, 2)
	}
	return scored, nil
}

func (s *Store) loadEntriesByIDs(ctx context.Context, ids []string, base string, args []any) (map[string]Entry, error) {
	out := make(map[string]Entry, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return out, nil
	}
	const batchSize = 200
	for start := 0; start < len(unique); start += batchSize {
		end := start + batchSize
		if end > len(unique) {
			end = len(unique)
		}
		batch := unique[start:end]
		placeholders := strings.Repeat("?,", len(batch))
		placeholders = placeholders[:len(placeholders)-1]
		qargs := make([]any, 0, len(batch)+len(args))
		for _, id := range batch {
			qargs = append(qargs, id)
		}
		qargs = append(qargs, args...)
		query := `SELECT ` + entryColumns + ` FROM entries e WHERE e.id IN (` + placeholders + `) AND ` + base
		rows, err := s.db.QueryContext(ctx, query, qargs...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			e, err := scanEntry(rows)
			if err != nil {
				_ = rows.Close()
				return nil, err
			}
			out[e.ID] = e
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func hintRange(h *TemporalHint) (int64, int64) {
	if h == nil {
		return 0, 0
	}
	if h.ValidFrom != nil && h.ValidTo != nil {
		return *h.ValidFrom, *h.ValidTo
	}
	if h.EventAt != nil {
		return *h.EventAt, *h.EventAt + 24*60*60*1000
	}
	return 0, 0
}

// anchorBoost makes facet/predicate matches rank above importance. Without it
// a 0.95-importance noise entry outranks a 0.80 T0 rule.
func anchorBoost(e Entry, queryNorm string) float64 {
	if queryNorm == "" {
		return 0
	}
	facet := Normalize(e.Facet)
	predicate := Normalize(e.Predicate)
	subject := Normalize(e.Subject)
	switch {
	case facet != "" && facet == queryNorm:
		return 1.0
	case predicate != "" && predicate == queryNorm:
		return 0.8
	case titleContains(e.Text, queryNorm):
		return 0.6
	case facet != "" && strings.Contains(facet, queryNorm):
		return 0.4
	case predicate != "" && strings.Contains(predicate, queryNorm):
		return 0.4
	case subject != "" && strings.Contains(subject, queryNorm):
		return 0.4
	}
	return 0
}

// titleContains checks the first-line 【...】 marker used by the reference
// database for scene titles.
func titleContains(text, queryNorm string) bool {
	line := text
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		line = text[:i]
	}
	start := strings.Index(line, "【")
	end := strings.Index(line, "】")
	prefixLen := len("【")
	if start < 0 || end <= start+prefixLen {
		return false
	}
	return strings.Contains(Normalize(line[start+prefixLen:end]), queryNorm)
}

func entryTime(e Entry) int64 {
	if e.EventAt != nil {
		return *e.EventAt
	}
	return e.UpdatedAt
}

// dedupeScored keeps the best item per (realm, subject, predicate, facet) and
// per near-identical text. Pinned entries are never dropped, but they now
// participate in comparisons so a non-pinned duplicate can still be removed.
func dedupeScored(in []scoredEntry) []scoredEntry {
	out := make([]scoredEntry, 0, len(in))
	keys := map[string]bool{}
	for _, item := range in {
		key := item.entry.Realm + "\x00" + item.entry.Subject + "\x00" +
			item.entry.Predicate + "\x00" + item.entry.Facet
		if item.entry.Facet != "" && keys[key] && !item.pinned {
			continue
		}
		dup := false
		for _, kept := range out {
			if Jaccard(item.entry.Normalized, kept.entry.Normalized) >= 0.85 {
				dup = true
				break
			}
		}
		if dup && !item.pinned {
			continue
		}
		if item.entry.Facet != "" {
			keys[key] = true
		}
		out = append(out, item)
	}
	return out
}
