package memstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// SummaryClaim is one sentence of a stage summary plus the memories that back
// it. A claim without live evidence must not be published.
type SummaryClaim struct {
	ClaimID  string   `json:"claim_id"`
	Text     string   `json:"text"`
	EntryIDs []string `json:"entry_ids"`
}

// SummaryVersion is one published (or invalidated) stage summary.
type SummaryVersion struct {
	ID               int64          `json:"id"`
	ClusterID        string         `json:"cluster_id"`
	DomainID         string         `json:"domain_id,omitempty"`
	Version          int            `json:"version"`
	Generation       int            `json:"generation"`
	Summary          string         `json:"summary"`
	Claims           []SummaryClaim `json:"claims,omitempty"`
	Confidence       float64        `json:"confidence"`
	Model            string         `json:"model,omitempty"`
	PromptVersion    string         `json:"prompt_version,omitempty"`
	InputFingerprint string         `json:"input_fingerprint,omitempty"`
	Status           string         `json:"status"`
	ReviewStatus     string         `json:"review_status,omitempty"`
	CreatedAt        int64          `json:"created_at"`
	InvalidatedAt    *int64         `json:"invalidated_at,omitempty"`
}

// Summarizer turns a cluster's entries into draft claims. Implementations may
// be deterministic fakes in tests, local templates, or an external model
// behind an explicit processing grant.
type Summarizer interface {
	Summarize(ctx context.Context, cluster Cluster, entries []Entry) ([]SummaryClaim, error)
}

// PublishSummary stores a new summary version after verifying every claim is
// backed by live entries in the same domain and cluster.
func (s *Store) PublishSummary(
	ctx context.Context,
	clusterID, summary string,
	claims []SummaryClaim,
	model, promptVersion string,
) (*SummaryVersion, error) {
	return s.publishSummary(ctx, clusterID, summary, claims, model, promptVersion, -1)
}

// PublishSummaryAtGeneration additionally refuses to publish a draft when the
// cluster generation changed during generation.
func (s *Store) PublishSummaryAtGeneration(
	ctx context.Context,
	clusterID, summary string,
	claims []SummaryClaim,
	model, promptVersion string,
	expectedGeneration int,
) (*SummaryVersion, error) {
	return s.publishSummary(ctx, clusterID, summary, claims, model, promptVersion, expectedGeneration)
}

func (s *Store) publishSummary(
	ctx context.Context,
	clusterID, summary string,
	claims []SummaryClaim,
	model, promptVersion string,
	expectedGeneration int,
) (*SummaryVersion, error) {
	return s.publishSummaryWithReview(
		ctx,
		clusterID,
		summary,
		claims,
		model,
		promptVersion,
		expectedGeneration,
		"approved",
	)
}

func (s *Store) publishSummaryWithReview(
	ctx context.Context,
	clusterID, summary string,
	claims []SummaryClaim,
	model, promptVersion string,
	expectedGeneration int,
	reviewStatus string,
) (*SummaryVersion, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}
	reviewStatus = strings.ToLower(strings.TrimSpace(reviewStatus))
	switch reviewStatus {
	case "pending", "approved", "rejected":
	case "":
		reviewStatus = "approved"
	default:
		return nil, fmt.Errorf("memstore: invalid review_status %q", reviewStatus)
	}

	if strings.TrimSpace(summary) == "" {
		return nil, fmt.Errorf("memstore: empty summary")
	}
	if len(claims) == 0 {
		return nil, fmt.Errorf("memstore: summary needs at least one evidence-bound claim")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	var domainID string
	var generation int
	if err := s.db.QueryRowContext(ctx,
		`SELECT domain_id, generation FROM memory_clusters WHERE id=?`, clusterID).
		Scan(&domainID, &generation); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("memstore: cluster %q not found", clusterID)
		}
		return nil, err
	}
	if expectedGeneration >= 0 && generation != expectedGeneration {
		return nil, fmt.Errorf(
			"memstore: cluster %q changed during summarization (generation %d != %d)",
			clusterID, generation, expectedGeneration)
	}

	// Verify claims before anything is written: the fingerprint locks the
	// exact evidence set so a later retry cannot publish a drifted summary.
	fingerprintParts := []string{clusterID}
	evidence := map[string][]Entry{}
	for _, claim := range claims {
		if strings.TrimSpace(claim.ClaimID) == "" || strings.TrimSpace(claim.Text) == "" {
			return nil, fmt.Errorf("memstore: claim needs id and text")
		}
		if len(claim.EntryIDs) == 0 {
			return nil, fmt.Errorf("memstore: claim %q has no evidence", claim.ClaimID)
		}
		for _, entryID := range claim.EntryIDs {
			e, err := s.getLocked(ctx, entryID)
			if err != nil {
				return nil, fmt.Errorf("memstore: claim %q evidence %q unavailable", claim.ClaimID, entryID)
			}
			if e.Status != StatusActive {
				return nil, fmt.Errorf("memstore: claim %q evidence %q is not active", claim.ClaimID, entryID)
			}
			if domainID != "" && e.DomainID != domainID {
				return nil, fmt.Errorf("memstore: claim %q mixes domains", claim.ClaimID)
			}
			var membership int
			if err := s.db.QueryRowContext(ctx,
				`SELECT COUNT(*) FROM memory_cluster_members WHERE cluster_id=? AND entry_id=?`,
				clusterID, entryID).Scan(&membership); err != nil {
				return nil, err
			}
			if membership == 0 {
				return nil, fmt.Errorf(
					"memstore: claim %q evidence %q is not a member of cluster %q",
					claim.ClaimID, entryID, clusterID)
			}
			fingerprintParts = append(fingerprintParts, fmt.Sprintf("%s@%d", entryID, e.RowRevision))
			evidence[claim.ClaimID] = append(evidence[claim.ClaimID], *e)
		}
	}
	fingerprint := ContentHash(Normalize(strings.Join(fingerprintParts, "|")))

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// Supersede previous active versions of this cluster.
	if _, err := tx.ExecContext(ctx,
		`UPDATE memory_summary_versions SET status='superseded', superseded_at=?
		 WHERE cluster_id=? AND status='active'`, now, clusterID); err != nil {
		return nil, err
	}
	var version int
	_ = tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(version),0)+1 FROM memory_summary_versions WHERE cluster_id=?`,
		clusterID).Scan(&version)
	claimsJSON, _ := json.Marshal(claims)
	res, err := tx.ExecContext(ctx,
		`INSERT INTO memory_summary_versions
		 (cluster_id,version,summary,confidence,model,prompt_version,status,created_at,
		  domain_id,generation,input_fingerprint,claims,review_status)
		 VALUES(?,?,?,?,?,?,'active',?,?,?,?,?,?)`,
		clusterID, version, strings.TrimSpace(summary), 0.8, model, promptVersion, now,
		domainID, generation, fingerprint, string(claimsJSON), reviewStatus)
	if err != nil {
		return nil, err
	}
	summaryID, _ := res.LastInsertId()
	for _, claim := range claims {
		for _, e := range evidence[claim.ClaimID] {
			var sourceID int64
			_ = tx.QueryRowContext(ctx,
				`SELECT COALESCE(MIN(id),0) FROM sources WHERE entry_id=?`, e.ID).Scan(&sourceID)
			if _, err := tx.ExecContext(ctx,
				`INSERT OR IGNORE INTO memory_summary_evidence
				 (summary_version_id,claim_id,entry_id,source_id,row_revision,created_at)
				 VALUES(?,?,?,?,?,?)`,
				summaryID, claim.ClaimID, e.ID, sourceID, e.RowRevision, now); err != nil {
				return nil, err
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT OR IGNORE INTO memory_dependencies
				 (parent_kind,parent_id,parent_revision,child_kind,child_id,dependency_type,created_at)
				 VALUES('entry',?,?,'summary',?,'summarized_by',?)`,
				e.ID, e.RowRevision, fmt.Sprintf("%d", summaryID), now); err != nil {
				return nil, err
			}
		}
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &SummaryVersion{
		ID: summaryID, ClusterID: clusterID, DomainID: domainID, Version: version,
		Generation: generation, Summary: strings.TrimSpace(summary), Claims: claims,
		Confidence: 0.8, Model: model, PromptVersion: promptVersion,
		InputFingerprint: fingerprint, Status: "active", ReviewStatus: reviewStatus,
		CreatedAt: now,
	}, nil
}

// InvalidateClusterSummaries marks every active summary of a cluster dirty and
// bumps its generation so in-flight generation cannot publish (FR-08).
func (s *Store) InvalidateClusterSummaries(ctx context.Context, clusterID, reason string) (int, error) {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE memory_summary_versions
		 SET status='invalidated', invalidated_at=?, superseded_at=COALESCE(superseded_at,?)
		 WHERE cluster_id=? AND status='active'`, now, now, clusterID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if _, err := tx.ExecContext(ctx,
		`UPDATE memory_clusters SET generation=generation+1, updated_at=? WHERE id=?`,
		now, clusterID); err != nil {
		return int(n), err
	}
	if n > 0 {
		if err := s.bumpRevision(ctx, tx); err != nil {
			return int(n), err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO memory_operations
			 (operation,target_entry_id,reason,affected_count,created_at,reason_code)
			 VALUES('invalidate_summary','',?,?,?,'dependency_change')`,
			reason, n, now); err != nil {
			return int(n), err
		}
	}
	if err := tx.Commit(); err != nil {
		return int(n), err
	}
	return int(n), nil
}

// invalidateSummariesForEntryTx invalidates every cluster containing an entry
// inside the caller's transaction, so a content/permission/status change and
// the dependent-summary invalidation commit together.
func (s *Store) invalidateSummariesForEntryTx(
	ctx context.Context,
	tx *sql.Tx,
	entryID, reason string,
) error {
	rows, err := tx.QueryContext(ctx,
		`SELECT DISTINCT cluster_id FROM memory_cluster_members WHERE entry_id=?`, entryID)
	if err != nil {
		return err
	}
	var clusters []string
	for rows.Next() {
		var clusterID string
		if err := rows.Scan(&clusterID); err != nil {
			_ = rows.Close()
			return err
		}
		clusters = append(clusters, clusterID)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	now := s.now()
	for _, clusterID := range clusters {
		res, err := tx.ExecContext(ctx,
			`UPDATE memory_summary_versions
			 SET status='invalidated', invalidated_at=?, superseded_at=COALESCE(superseded_at,?)
			 WHERE cluster_id=? AND status='active'`, now, now, clusterID)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if _, err := tx.ExecContext(ctx,
			`UPDATE memory_clusters SET generation=generation+1, updated_at=? WHERE id=?`,
			now, clusterID); err != nil {
			return err
		}
		if n > 0 {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO memory_operations
				 (operation,target_entry_id,reason,affected_count,created_at,reason_code)
				 VALUES('invalidate_summary','',?,?,?,'dependency_change')`,
				reason, n, now); err != nil {
				return err
			}
		}
	}
	return nil
}

// InvalidateSummariesForEntry invalidates every cluster containing an entry.
// It is called on forget, correction, archive and visibility changes.
func (s *Store) InvalidateSummariesForEntry(ctx context.Context, entryID, reason string) (int, error) {
	clusters, err := s.clusterIDsLocked(ctx, entryID)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, clusterID := range clusters {
		n, err := s.InvalidateClusterSummaries(ctx, clusterID, reason)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// ListSummaries returns the versions of one cluster, newest first.
func (s *Store) ListSummaries(ctx context.Context, clusterID string, limit int) ([]SummaryVersion, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id,cluster_id,domain_id,version,generation,summary,claims,confidence,
		        model,prompt_version,input_fingerprint,status,review_status,created_at,invalidated_at
		 FROM memory_summary_versions WHERE cluster_id=? ORDER BY version DESC LIMIT ?`,
		clusterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SummaryVersion{}
	for rows.Next() {
		var v SummaryVersion
		var claims string
		var invalidated sql.NullInt64
		if err := rows.Scan(&v.ID, &v.ClusterID, &v.DomainID, &v.Version, &v.Generation,
			&v.Summary, &claims, &v.Confidence, &v.Model, &v.PromptVersion,
			&v.InputFingerprint, &v.Status, &v.ReviewStatus, &v.CreatedAt, &invalidated); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(claims), &v.Claims)
		if invalidated.Valid {
			ts := invalidated.Int64
			v.InvalidatedAt = &ts
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// getEntriesByIDsBatch fetches entries and their sources in batched queries to
// avoid N+1 round trips. Returned entries preserve the order of ids; missing
// entries are omitted.
func (s *Store) getEntriesByIDsBatch(ctx context.Context, ids []string) ([]Entry, error) {
	if len(ids) == 0 {
		return []Entry{}, nil
	}
	if err := s.checkReady(); err != nil {
		return nil, err
	}
	unique := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return []Entry{}, nil
	}
	byID := make(map[string]Entry, len(unique))
	const batchSize = 400
	for start := 0; start < len(unique); start += batchSize {
		end := start + batchSize
		if end > len(unique) {
			end = len(unique)
		}
		chunk := unique[start:end]
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		inClause := placeholders(len(chunk))
		rows, err := s.db.QueryContext(ctx,
			`SELECT `+entryColumns+` FROM entries WHERE id IN (`+inClause+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			e, err := scanEntry(rows)
			if err != nil {
				_ = rows.Close()
				return nil, err
			}
			byID[e.ID] = e
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()

		srcRows, err := s.db.QueryContext(ctx,
			`SELECT id,entry_id,conversation_id,session_key,message_id,source_id,source_type,
			        evidence_text,extraction_model,prompt_version,confidence,user_confirmed,
			        origin_event_id,origin_revision,confirmation_event_id,evidence_root,created_at
			 FROM sources WHERE entry_id IN (`+inClause+`) ORDER BY entry_id, created_at`, args...)
		if err == nil {
			for srcRows.Next() {
				var src Source
				var messageID sql.NullInt64
				var confirmed int
				if err := srcRows.Scan(
					&src.ID, &src.EntryID, &src.ConversationID, &src.SessionKey, &messageID,
					&src.SourceID, &src.SourceType, &src.EvidenceText, &src.ExtractionModel,
					&src.PromptVersion, &src.Confidence, &confirmed,
					&src.OriginEventID, &src.OriginRevision, &src.ConfirmationEventID,
					&src.EvidenceRoot, &src.CreatedAt,
				); err == nil {
					if messageID.Valid {
						v := messageID.Int64
						src.MessageID = &v
					}
					src.UserConfirmed = confirmed == 1
					if e, ok := byID[src.EntryID]; ok {
						e.Sources = append(e.Sources, src)
						byID[src.EntryID] = e
					}
				}
			}
			if err := srcRows.Err(); err != nil {
				_ = srcRows.Close()
				return nil, err
			}
			_ = srcRows.Close()
		}
	}
	out := make([]Entry, 0, len(ids))
	for _, id := range ids {
		if e, ok := byID[id]; ok {
			out = append(out, e)
		}
	}
	return out, nil
}

// ExpandSummaryEvidence returns the live entries behind a summary version.
// Invalidated summaries still expand for audit, but their status is visible.
func (s *Store) ExpandSummaryEvidence(ctx context.Context, summaryVersionID int64) ([]Entry, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT entry_id FROM memory_summary_evidence WHERE summary_version_id=? ORDER BY claim_id, entry_id`,
		summaryVersionID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return s.getEntriesByIDsBatch(ctx, ids)
}

// GenerateSummary asks a Summarizer for draft claims for a cluster, then
// publishes them. A nil summarizer returns the deterministic rule-based draft
// so the feature works without any external model (G5 default).
func (s *Store) GenerateSummary(ctx context.Context, clusterID string, summarizer Summarizer) (*SummaryVersion, error) {
	return s.GenerateSummaryWithReview(ctx, clusterID, summarizer, "approved")
}

// GenerateSummaryWithReview asks a Summarizer for draft claims for a cluster
// and publishes them with the requested review_status ("pending", "approved",
// or "rejected"). An empty reviewStatus defaults to "pending".
func (s *Store) GenerateSummaryWithReview(
	ctx context.Context,
	clusterID string,
	summarizer Summarizer,
	reviewStatus string,
) (*SummaryVersion, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}
	reviewStatus = strings.ToLower(strings.TrimSpace(reviewStatus))
	if reviewStatus == "" {
		reviewStatus = "pending"
	}

	s.mu.Lock()
	var domainID string
	var generation int
	err := s.db.QueryRowContext(ctx,
		`SELECT domain_id, generation FROM memory_clusters WHERE id=?`, clusterID).
		Scan(&domainID, &generation)
	s.mu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("memstore: cluster %q: %w", clusterID, err)
	}
	entries, err := s.ClusterEntries(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("memstore: cluster %q has no members", clusterID)
	}
	model := "llm-summarizer"
	if summarizer == nil {
		summarizer = ruleSummarizer{}
		model = "rule-summarizer"
	}
	claims, err := summarizer.Summarize(ctx,
		Cluster{ID: clusterID, Realm: entries[0].Realm, DomainID: entries[0].DomainID},
		entries)
	if err != nil {
		return nil, err
	}
	lines := make([]string, 0, len(claims))
	for _, c := range claims {
		lines = append(lines, "· "+c.Text)
	}
	// Generation is re-checked inside publishSummaryWithReview via the expected
	// generation and evidence fingerprints; a cluster that changed during
	// summarization fails there.
	return s.publishSummaryWithReview(
		ctx, clusterID, strings.Join(lines, "\n"), claims, model, "v1", generation, reviewStatus)
}

// ApprovedSummariesForContext returns only active, owner-approved, non-invalidated
// summaries for one domain (and optional realm), trimmed to the token budget.
func (s *Store) ApprovedSummariesForContext(
	ctx context.Context,
	domainID, realm string,
	budget int,
) ([]SummaryVersion, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}
	domainID = normalizeCompanionDomain(domainID)
	realm = strings.TrimSpace(realm)

	var conds []string
	var args []any
	conds = append(conds, "status='active'", "review_status='approved'", "invalidated_at IS NULL")
	if domainID == DomainLegacyUnassigned {
		conds = append(conds, "(domain_id=? OR domain_id='')")
		args = append(args, domainID)
	} else {
		conds = append(conds, "domain_id=?")
		args = append(args, domainID)
	}
	if realm != "" {
		conds = append(conds,
			"EXISTS (SELECT 1 FROM memory_clusters c WHERE c.id=memory_summary_versions.cluster_id AND c.realm=?)")
		args = append(args, realm)
	}
	query := `SELECT id,cluster_id,domain_id,version,generation,summary,claims,confidence,
	                 model,prompt_version,input_fingerprint,status,review_status,created_at,invalidated_at
	          FROM memory_summary_versions
	          WHERE ` + strings.Join(conds, " AND ") + `
	          ORDER BY created_at DESC, id DESC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("memstore: list approved summaries: %w", err)
	}
	defer rows.Close()

	var out []SummaryVersion
	usedTokens := 0
	for rows.Next() {
		var v SummaryVersion
		var claims string
		var invalidated sql.NullInt64
		if err := rows.Scan(&v.ID, &v.ClusterID, &v.DomainID, &v.Version, &v.Generation,
			&v.Summary, &claims, &v.Confidence, &v.Model, &v.PromptVersion,
			&v.InputFingerprint, &v.Status, &v.ReviewStatus, &v.CreatedAt, &invalidated); err != nil {
			return nil, fmt.Errorf("memstore: scan approved summary: %w", err)
		}
		_ = json.Unmarshal([]byte(claims), &v.Claims)
		if invalidated.Valid {
			ts := invalidated.Int64
			v.InvalidatedAt = &ts
		}
		if budget > 0 {
			cost := EstimateTokens(v.Summary)
			if usedTokens+cost > budget {
				continue
			}
			usedTokens += cost
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("memstore: iterate approved summaries: %w", err)
	}
	return out, nil
}

// SuggestTopicClusters scans unclustered active entries in one domain, groups
// them by predicate/facet/topic keyword, and creates idempotent proposed
// clusters for groups reaching minMembers (default 3). Existing clusters,
// especially manual active ones, are never overwritten.
func (s *Store) SuggestTopicClusters(ctx context.Context, domainID string, minMembers int) ([]Cluster, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}
	domainID = normalizeCompanionDomain(domainID)
	if minMembers <= 0 {
		minMembers = 3
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var (
		query string
		args  []any
	)
	if domainID == DomainLegacyUnassigned {
		query = `SELECT ` + entryColumns + ` FROM entries
		         WHERE (domain_id=? OR domain_id='') AND status='active'
		           AND NOT EXISTS (SELECT 1 FROM memory_cluster_members m WHERE m.entry_id=entries.id)
		         ORDER BY created_at ASC, id ASC`
		args = []any{domainID}
	} else {
		query = `SELECT ` + entryColumns + ` FROM entries
		         WHERE domain_id=? AND status='active'
		           AND NOT EXISTS (SELECT 1 FROM memory_cluster_members m WHERE m.entry_id=entries.id)
		         ORDER BY created_at ASC, id ASC`
		args = []any{domainID}
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("memstore: scan unclustered entries: %w", err)
	}
	var unclustered []Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("memstore: scan unclustered entry: %w", err)
		}
		unclustered = append(unclustered, e)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("memstore: iterate unclustered entries: %w", err)
	}
	_ = rows.Close()

	groups := make(map[string][]Entry)
	for _, e := range unclustered {
		key := suggestClusterTopicKey(e)
		if key == "" {
			continue
		}
		groups[key] = append(groups[key], e)
	}

	keys := make([]string, 0, len(groups))
	for k, items := range groups {
		if len(items) >= minMembers {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return []Cluster{}, nil
	}

	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("memstore: suggest clusters begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	created := make([]Cluster, 0, len(keys))
	changed := false
	for _, topic := range keys {
		items := groups[topic]
		clusterID := "cluster:auto:" + ContentHash(domainID + "|" + topic)[:12]

		var existingStatus string
		err := tx.QueryRowContext(ctx, `SELECT status FROM memory_clusters WHERE id=?`, clusterID).
			Scan(&existingStatus)
		if err == nil {
			// Idempotent: never overwrite existing active or proposed clusters.
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("memstore: check existing cluster %q: %w", clusterID, err)
		}

		// Also avoid duplicating a manual active cluster with the exact same topic in the same domain.
		var manualCount int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM memory_clusters WHERE domain_id=? AND topic=? AND status='active'`,
			domainID, topic).Scan(&manualCount); err != nil {
			return nil, fmt.Errorf("memstore: check active cluster for topic %q: %w", topic, err)
		}
		if manualCount > 0 {
			continue
		}

		var stageStart, stageEnd int64
		for i, e := range items {
			ts := entryTimelineTimestamp(e)
			if i == 0 || ts < stageStart {
				stageStart = ts
			}
			endTS := ts
			if e.EventEnd != nil && *e.EventEnd > endTS {
				endTS = *e.EventEnd
			}
			if i == 0 || endTS > stageEnd {
				stageEnd = endTS
			}
		}

		realm := items[0].Realm
		if strings.TrimSpace(realm) == "" {
			realm = RealmReal
		}
		title := topic
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO memory_clusters
			 (id,realm,title,topic,status,created_at,updated_at,domain_id,generation,stage_start,stage_end)
			 VALUES(?,?,?,?,'proposed',?,?,?,1,?,?)`,
			clusterID, realm, title, topic, now, now, domainID, stageStart, stageEnd); err != nil {
			return nil, fmt.Errorf("memstore: insert proposed cluster %q: %w", clusterID, err)
		}
		for i, e := range items {
			if _, err := tx.ExecContext(ctx,
				`INSERT OR IGNORE INTO memory_cluster_members(cluster_id,entry_id,ordinal) VALUES(?,?,?)`,
				clusterID, e.ID, i+1); err != nil {
				return nil, fmt.Errorf("memstore: insert proposed cluster member %q: %w", e.ID, err)
			}
		}
		ss, se := stageStart, stageEnd
		created = append(created, Cluster{
			ID:         clusterID,
			Realm:      realm,
			Title:      title,
			Topic:      topic,
			Status:     "proposed",
			CreatedAt:  now,
			UpdatedAt:  now,
			DomainID:   domainID,
			Generation: 1,
			StageStart: &ss,
			StageEnd:   &se,
		})
		changed = true
	}

	if changed {
		if err := s.bumpRevision(ctx, tx); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("memstore: suggest clusters commit: %w", err)
	}
	return created, nil
}

// ApproveCluster promotes a proposed cluster to active status.
func (s *Store) ApproveCluster(ctx context.Context, clusterID string) error {
	if err := s.checkReady(); err != nil {
		return err
	}
	clusterID = strings.TrimSpace(clusterID)
	if clusterID == "" {
		return fmt.Errorf("memstore: cluster id is required")
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	var status string
	if err := s.db.QueryRowContext(ctx, `SELECT status FROM memory_clusters WHERE id=?`, clusterID).
		Scan(&status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("memstore: cluster %q not found", clusterID)
		}
		return fmt.Errorf("memstore: load cluster %q: %w", clusterID, err)
	}
	if status == "active" {
		return nil
	}
	if status != "proposed" {
		return fmt.Errorf("memstore: cluster %q has status %q, expected proposed", clusterID, status)
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE memory_clusters SET status='active', updated_at=? WHERE id=?`, now, clusterID); err != nil {
		return fmt.Errorf("memstore: approve cluster %q: %w", clusterID, err)
	}
	return s.bumpRevisionLocked(ctx)
}

func suggestClusterTopicKey(e Entry) string {
	if p := Normalize(e.Predicate); p != "" {
		return p
	}
	if f := Normalize(e.Facet); f != "" {
		return f
	}
	if t := strings.TrimSpace(e.TemplateKey); t != "" {
		return Normalize(t)
	}
	tokens := strings.Fields(Normalize(e.Text))
	if len(tokens) > 0 {
		return tokens[0]
	}
	return ""
}

func entryTimelineTimestamp(e Entry) int64 {
	if e.EventAt != nil {
		return *e.EventAt
	}
	if e.EventStart != nil {
		return *e.EventStart
	}
	return e.CreatedAt
}

// ruleSummarizer is the local, evidence-first default: one claim per entry.
type ruleSummarizer struct{}

func (ruleSummarizer) Summarize(_ context.Context, _ Cluster, entries []Entry) ([]SummaryClaim, error) {
	claims := make([]SummaryClaim, 0, len(entries))
	for i, e := range entries {
		claims = append(claims, SummaryClaim{
			ClaimID:  fmt.Sprintf("c%d", i+1),
			Text:     strings.TrimSpace(e.Text),
			EntryIDs: []string{e.ID},
		})
	}
	return claims, nil
}

// ListClusters returns every topic/stage cluster, newest first.
func (s *Store) ListClusters(ctx context.Context) ([]Cluster, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id,realm,title,topic,status,created_at,updated_at,domain_id,generation,
		        stage_start,stage_end
		 FROM memory_clusters ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Cluster{}
	for rows.Next() {
		var c Cluster
		var stageStart, stageEnd sql.NullInt64
		if err := rows.Scan(&c.ID, &c.Realm, &c.Title, &c.Topic, &c.Status,
			&c.CreatedAt, &c.UpdatedAt, &c.DomainID, &c.Generation, &stageStart, &stageEnd); err != nil {
			return nil, err
		}
		if stageStart.Valid {
			v := stageStart.Int64
			c.StageStart = &v
		}
		if stageEnd.Valid {
			v := stageEnd.Int64
			c.StageEnd = &v
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ListClustersForDomain returns topic/stage clusters belonging to one domain,
// newest first. Legacy domain includes rows with an empty domain_id.
func (s *Store) ListClustersForDomain(ctx context.Context, domainID string) ([]Cluster, error) {
	domainID = normalizeCompanionDomain(domainID)
	var rows *sql.Rows
	var err error
	if domainID == DomainLegacyUnassigned {
		rows, err = s.db.QueryContext(ctx,
			`SELECT id,realm,title,topic,status,created_at,updated_at,domain_id,generation,
			        stage_start,stage_end
			 FROM memory_clusters WHERE domain_id=? OR domain_id='' ORDER BY updated_at DESC`, domainID)
	} else {
		rows, err = s.db.QueryContext(ctx,
			`SELECT id,realm,title,topic,status,created_at,updated_at,domain_id,generation,
			        stage_start,stage_end
			 FROM memory_clusters WHERE domain_id=? ORDER BY updated_at DESC`, domainID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Cluster{}
	for rows.Next() {
		var c Cluster
		var stageStart, stageEnd sql.NullInt64
		if err := rows.Scan(&c.ID, &c.Realm, &c.Title, &c.Topic, &c.Status,
			&c.CreatedAt, &c.UpdatedAt, &c.DomainID, &c.Generation, &stageStart, &stageEnd); err != nil {
			return nil, err
		}
		if stageStart.Valid {
			v := stageStart.Int64
			c.StageStart = &v
		}
		if stageEnd.Valid {
			v := stageEnd.Int64
			c.StageEnd = &v
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CreateCluster creates a manual topic/stage capsule. Automatic clustering is
// deliberately not enabled: the first version is user-organized.
func (s *Store) CreateCluster(ctx context.Context, c Cluster) (*Cluster, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}

	if strings.TrimSpace(c.Title) == "" {
		return nil, fmt.Errorf("memstore: cluster title is required")
	}
	if c.ID == "" {
		c.ID = "cluster:" + randomUUID()[:8]
	}
	if c.Realm == "" {
		c.Realm = RealmReal
	}
	if c.DomainID == "" {
		c.DomainID = DomainLegacyUnassigned
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(
		ctx,
		`INSERT INTO memory_clusters(id,realm,title,topic,status,created_at,updated_at,domain_id,generation,stage_start,stage_end)
		 VALUES(?,?,?,?,'active',?,?,?,1,?,?)`,
		c.ID,
		c.Realm,
		strings.TrimSpace(c.Title),
		c.Topic,
		now,
		now,
		c.DomainID,
		c.StageStart,
		c.StageEnd,
	)
	if err != nil {
		return nil, err
	}
	if err := s.bumpRevisionLocked(ctx); err != nil {
		return nil, err
	}
	c.CreatedAt, c.UpdatedAt, c.Generation = now, now, 1
	return &c, nil
}

// AddClusterMembers appends entries to a cluster. Cross-domain membership is
// rejected: a summary must never mix permission partitions.
func (s *Store) AddClusterMembers(ctx context.Context, clusterID string, entryIDs []string) error {
	if err := s.checkReady(); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	var domainID string
	if err := s.db.QueryRowContext(ctx,
		`SELECT domain_id FROM memory_clusters WHERE id=?`, clusterID).Scan(&domainID); err != nil {
		return fmt.Errorf("memstore: cluster %q: %w", clusterID, err)
	}
	for _, entryID := range entryIDs {
		e, err := s.getLocked(ctx, entryID)
		if err != nil {
			return err
		}
		if domainID != "" && e.DomainID != domainID {
			return fmt.Errorf("memstore: entry %q belongs to another domain", entryID)
		}
	}
	now := s.now()
	var ordinal int
	_ = s.db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(ordinal),0) FROM memory_cluster_members WHERE cluster_id=?`,
		clusterID).Scan(&ordinal)
	for _, entryID := range entryIDs {
		ordinal++
		if _, err := s.db.ExecContext(ctx,
			`INSERT OR IGNORE INTO memory_cluster_members(cluster_id,entry_id,ordinal) VALUES(?,?,?)`,
			clusterID, entryID, ordinal); err != nil {
			return err
		}
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE memory_clusters SET updated_at=?, generation=generation+1 WHERE id=?`,
		now, clusterID); err != nil {
		return err
	}
	return s.bumpRevisionLocked(ctx)
}

// ClusterEntries returns cluster members in ordinal order.
func (s *Store) ClusterEntries(ctx context.Context, clusterID string) ([]Entry, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT entry_id FROM memory_cluster_members WHERE cluster_id=? ORDER BY ordinal, entry_id`,
		clusterID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return s.getEntriesByIDsBatch(ctx, ids)
}

// getLocked loads one entry without taking the store lock (callers hold it).
func (s *Store) getLocked(ctx context.Context, id string) (*Entry, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+entryColumns+` FROM entries WHERE id=?`, id)
	e, err := scanEntry(row)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// TouchFreshness re-evaluates stale hints for one domain. It never rewrites
// facts; it only marks entries whose review window has passed.
func (s *Store) TouchFreshness(ctx context.Context, domainID string, staleAfterDays int) (int, error) {
	if staleAfterDays <= 0 {
		staleAfterDays = 180
	}
	cutoff := s.now() - int64(staleAfterDays)*24*60*60*1000
	if strings.TrimSpace(domainID) == "" {
		domainID = DomainLegacyUnassigned
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE entries SET freshness=? WHERE domain_id=? AND status='active'
		   AND freshness<>? AND updated_at < ? AND layer='profile'`,
		FreshnessStale, domainID, FreshnessStale, cutoff)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		if err := s.bumpRevision(ctx, tx); err != nil {
			return int(n), err
		}
	}
	if err := tx.Commit(); err != nil {
		return int(n), err
	}
	return int(n), nil
}

// MarkStaleOverdue is used by maintenance jobs to flag unanswered review
// hints. It returns the number of entries whose freshness was set.
func (s *Store) MarkStaleOverdue(ctx context.Context) (int, error) {
	return s.TouchFreshness(ctx, DomainLegacyUnassigned, 180)
}
