package memstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

type scanner interface {
	Scan(dest ...any) error
}

func scanEntry(row scanner) (Entry, error) {
	var e Entry
	var simhash int64
	var eventAt, expiresAt, lastUsed, validFrom, validTo sql.NullInt64
	var eventStart, eventEnd sql.NullInt64
	var pinned int
	var attrs string
	err := row.Scan(
		&e.ID, &e.Realm, &e.Layer, &e.Scope, &e.Audience, &e.Subject, &e.Predicate, &e.Facet,
		&e.Value, &e.Text, &e.Normalized, &e.ContentHash, &simhash, &e.TemplateKey,
		&e.ClusterID, &e.Occurrences, &e.Importance, &e.EmotionalWeight, &e.Valence,
		&e.Confidence, &e.Status, &eventAt, &expiresAt, &e.CreatedAt, &e.UpdatedAt,
		&lastUsed, &e.UseCount, &attrs,
		&e.EventTimePrecision, &e.EventTimezone, &e.EventTimeSource,
		&validFrom, &validTo, &pinned,
		&e.DomainID, &e.RowRevision, &e.ArchivedFrom, &eventStart, &eventEnd,
		&e.Sensitivity, &e.Qualifiers, &e.QualifiersHash, &e.EvidenceStatus, &e.Freshness,
	)
	if err != nil {
		return Entry{}, err
	}
	e.Simhash = simhash
	if eventAt.Valid {
		v := eventAt.Int64
		e.EventAt = &v
	}
	if expiresAt.Valid {
		v := expiresAt.Int64
		e.ExpiresAt = &v
	}
	if lastUsed.Valid {
		v := lastUsed.Int64
		e.LastUsedAt = &v
	}
	if validFrom.Valid {
		v := validFrom.Int64
		e.ValidFrom = &v
	}
	if validTo.Valid {
		v := validTo.Int64
		e.ValidTo = &v
	}
	if eventStart.Valid {
		v := eventStart.Int64
		e.EventStart = &v
	}
	if eventEnd.Valid {
		v := eventEnd.Int64
		e.EventEnd = &v
	}
	e.PinnedCore = pinned == 1
	e.Attributes = map[string]any{}
	if attrs != "" && attrs != "{}" {
		_ = json.Unmarshal([]byte(attrs), &e.Attributes)
	}
	return e, nil
}

// Get loads one entry with its sources.
func (s *Store) Get(ctx context.Context, id string) (*Entry, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}

	row := s.db.QueryRowContext(ctx, `SELECT `+entryColumns+` FROM entries WHERE id=?`, id)
	e, err := scanEntry(row)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id,entry_id,conversation_id,session_key,message_id,source_id,source_type,
		        evidence_text,extraction_model,prompt_version,confidence,user_confirmed,
		        origin_event_id,origin_revision,confirmation_event_id,evidence_root,created_at
		 FROM sources WHERE entry_id=? ORDER BY created_at`, id)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var src Source
			var messageID sql.NullInt64
			var confirmed int
			if err := rows.Scan(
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
				e.Sources = append(e.Sources, src)
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return &e, nil
}

// List returns filtered entries ordered by importance and recency.
func (s *Store) List(ctx context.Context, opts SearchOptions) ([]Entry, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}

	where := []string{"1=1"}
	args := []any{}
	if opts.Realm != "" {
		where = append(where, "realm=?")
		args = append(args, opts.Realm)
	}
	if isSharedChatKind(opts.ChatKindHint) {
		where = append(where, "realm='real'")
	}
	if opts.Layer != "" {
		where = append(where, "layer=?")
		args = append(args, opts.Layer)
	}
	if opts.Status != "" {
		where = append(where, "status=?")
		args = append(args, opts.Status)
	}
	if opts.Scope != "" {
		where = append(where, "scope=?")
		args = append(args, opts.Scope)
	}
	if opts.Audience != "" {
		where = append(where, "audience=?")
		args = append(args, opts.Audience)
	}
	if opts.Predicate != "" {
		where = append(where, "predicate=?")
		args = append(args, opts.Predicate)
	}
	if opts.DomainID != "" {
		where = append(where, "domain_id=?")
		args = append(args, opts.DomainID)
	}
	if opts.Facet != "" {
		where = append(where, "facet=?")
		args = append(args, opts.Facet)
	}
	if opts.ExcludeExpired {
		where = append(where, "(expires_at IS NULL OR expires_at > ?)")
		args = append(args, s.now())
	}
	if opts.ChatKindHint != "" || opts.Channel != "" {
		audience, audienceArgs := audienceSQLFor(
			opts.ChatKindHint, opts.Channel, opts.PrivateChannelExclusions)
		where = append(where, audience)
		args = append(args, audienceArgs...)
	}
	if q := strings.TrimSpace(opts.Query); q != "" {
		where = append(where, "(text LIKE ? OR value LIKE ? OR subject LIKE ? OR predicate LIKE ? OR facet LIKE ?)")
		like := "%" + q + "%"
		args = append(args, like, like, like, like, like)
	}
	limit := opts.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	offset := opts.Offset
	if offset < 0 {
		offset = 0
	}
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+entryColumns+` FROM entries e WHERE `+strings.Join(where, " AND ")+
			` ORDER BY importance DESC, updated_at DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ExportEntries pages through List so an explicit export is not silently
// truncated by the request-path limit (List caps at 500). It is for CLI/API
// export only, not for prompt retrieval.
func (s *Store) ExportEntries(ctx context.Context, opts SearchOptions) ([]Entry, error) {
	const pageSize = 500
	var out []Entry
	for {
		opts.Limit = pageSize
		opts.Offset = len(out)
		page, err := s.List(ctx, opts)
		if err != nil {
			return nil, err
		}
		out = append(out, page...)
		if len(page) < pageSize {
			return out, nil
		}
	}
}

// Overview returns dashboard counters.
func (s *Store) Overview(ctx context.Context) (Overview, error) {
	var o Overview
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM entries GROUP BY status`)
	if err != nil {
		return o, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return o, err
		}
		o.Total += n
		switch status {
		case StatusActive:
			o.Active = n
		case StatusPending:
			o.Pending = n
		case StatusSuperseded:
			o.Superseded = n
		case StatusArchived:
			o.Archived = n
		}
	}
	o.Revision = s.Revision()
	if st, err := os.Stat(s.path); err == nil {
		o.DBSize = st.Size()
	}
	return o, rows.Err()
}

// Review returns entries needing human attention.
func (s *Store) Review(ctx context.Context, kind string) ([]Entry, error) {
	if kind == "conflict" {
		rows, err := s.db.QueryContext(ctx,
			`SELECT `+entryColumns+` FROM entries
			 WHERE status='active' AND subject<>'' AND predicate<>''
			   AND (realm, subject, predicate) IN (
			     SELECT realm, subject, predicate FROM entries
			     WHERE status='active' AND subject<>'' AND predicate<>''
			     GROUP BY realm, subject, predicate HAVING COUNT(*) > 1)
			 ORDER BY realm, subject, predicate, updated_at DESC LIMIT 200`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []Entry
		for rows.Next() {
			e, err := scanEntry(rows)
			if err != nil {
				return nil, err
			}
			out = append(out, e)
		}
		return out, rows.Err()
	}
	return s.List(ctx, SearchOptions{Status: StatusPending, Limit: 200})
}

// ResolveReview applies a review decision.
func (s *Store) ResolveReview(ctx context.Context, id, action, targetID string) error {
	switch action {
	case "approve":
		return s.SetStatus(ctx, id, StatusActive)
	case "archive":
		return s.SetStatus(ctx, id, StatusArchived)
	case "approve_fictional":
		return s.approveReviewWithRealm(ctx, id, RealmFictional, action)
	case "approve_work":
		return s.approveReviewWithRealm(ctx, id, RealmWork, action)
	case "merge":
		return s.mergeReview(ctx, id, targetID)
	default:
		return fmt.Errorf("memstore: unknown action %q", action)
	}
}

func (s *Store) approveReviewWithRealm(ctx context.Context, id, realm, action string) error {
	if err := s.checkReady(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := s.now()
	res, err := tx.ExecContext(ctx,
		`UPDATE entries SET realm=?, status=?, row_revision=row_revision+1, updated_at=? WHERE id=?`,
		realm, StatusActive, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("memstore: memory not found")
	}
	if err := s.invalidateSummariesForEntryTx(ctx, tx, id, "resolve_review"); err != nil {
		return err
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation:     "resolve_review",
		TargetEntryID: id,
		Reason:        action,
		AffectedCount: 1,
		CreatedAt:     now,
		ReasonCode:    action,
	}); err != nil {
		return err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) mergeReview(ctx context.Context, id, targetID string) error {
	if err := s.checkReady(); err != nil {
		return err
	}
	if targetID == "" {
		return fmt.Errorf("memstore: merge needs target_id")
	}
	if targetID == id {
		return fmt.Errorf("memstore: merge target cannot equal source")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var exists string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM entries WHERE id=?`, targetID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("memstore: merge target %q not found", targetID)
		}
		return err
	}
	now := s.now()
	res, err := tx.ExecContext(ctx,
		`UPDATE entries SET status=?, row_revision=row_revision+1, updated_at=? WHERE id=?`,
		StatusSuperseded, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("memstore: memory not found")
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO supersedes(entry_id,superseded_id,created_at) VALUES(?,?,?)`,
		targetID, id, now); err != nil {
		return err
	}
	if err := s.invalidateSummariesForEntryTx(ctx, tx, id, "merge"); err != nil {
		return err
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation:          "merge",
		TargetEntryID:      id,
		ReplacementEntryID: targetID,
		Reason:             "merge into " + targetID,
		AffectedCount:      1,
		CreatedAt:          now,
		ReasonCode:         "merge",
	}); err != nil {
		return err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}
