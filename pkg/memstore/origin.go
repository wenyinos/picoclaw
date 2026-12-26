package memstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// OriginEvent is the stable identity of one complete inbound source unit. It
// contains locator metadata only; the text remains in the source backend.
type OriginEvent struct {
	EventID              string `json:"event_id"`
	OriginRevision       int64  `json:"origin_revision"`
	SourceBackend        string `json:"source_backend"`
	SourceLocator        string `json:"source_locator,omitempty"`
	SessionKey           string `json:"session_key"`
	MessageID            string `json:"message_id,omitempty"`
	Role                 string `json:"role"`
	Available            bool   `json:"available"`
	EventAt              int64  `json:"event_at,omitempty"`
	CapturePolicyVersion int64  `json:"capture_policy_version"`
	DomainID             string `json:"domain_id"`
	CreatedAt            int64  `json:"created_at"`
}

// BuildOriginEventID derives an opaque, stable ID from host-controlled source
// identity components. Model-supplied values never reach this helper directly.
func BuildOriginEventID(parts ...string) string {
	clean := make([]string, len(parts))
	for i, part := range parts {
		clean[i] = strings.TrimSpace(part)
	}
	return "oe_" + ContentHash(strings.Join(clean, "\x00"))[:32]
}

// RecordOriginEvent persists one origin before a derived memory is written.
// Replaying the same event is idempotent; a different locator for the same ID
// is rejected rather than silently overwriting provenance.
func (s *Store) RecordOriginEvent(ctx context.Context, event OriginEvent) error {
	if err := s.checkReady(); err != nil {
		return err
	}
	event.EventID = strings.TrimSpace(event.EventID)
	if event.EventID == "" {
		return fmt.Errorf("memstore: origin event needs an id")
	}
	if event.OriginRevision <= 0 {
		event.OriginRevision = 1
	}
	if event.SourceBackend == "" {
		event.SourceBackend = "jsonl"
	}
	if event.CapturePolicyVersion <= 0 {
		event.CapturePolicyVersion = 1
	}
	if event.DomainID == "" {
		event.DomainID = DomainLegacyUnassigned
	}
	if event.CreatedAt == 0 {
		event.CreatedAt = s.now()
	}
	available := 0
	if event.Available {
		available = 1
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var existingLocator, existingSession, existingMessage string
	var existingRevision int64
	err = tx.QueryRowContext(ctx,
		`SELECT source_locator,session_key,message_id,origin_revision
		 FROM memory_origin_events WHERE event_id=?`, event.EventID).
		Scan(&existingLocator, &existingSession, &existingMessage, &existingRevision)
	if err == nil {
		if existingLocator != event.SourceLocator || existingSession != event.SessionKey ||
			existingMessage != event.MessageID {
			return fmt.Errorf("memstore: origin event %q already names a different source", event.EventID)
		}
		if existingRevision != event.OriginRevision {
			return fmt.Errorf("memstore: origin event %q revision conflict", event.EventID)
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO memory_origin_events
		 (event_id,origin_revision,source_backend,source_locator,session_key,message_id,role,
		  available,event_at,capture_policy_version,domain_id,created_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		event.EventID, event.OriginRevision, event.SourceBackend, event.SourceLocator,
		event.SessionKey, event.MessageID, event.Role, available, nullableMillis(event.EventAt),
		event.CapturePolicyVersion, event.DomainID, event.CreatedAt); err != nil {
		return err
	}
	return tx.Commit()
}

func nullableMillis(value int64) any {
	if value <= 0 {
		return nil
	}
	return value
}

// MarkOriginUnavailable records a trusted edit/retraction signal. It persists
// the retraction obligation in the independent forget ledger before updating
// memory.db, marks unsupported facts for review without deleting them, and
// cascades invalidation/review marks to derived relationship_state,
// memory_commitments and memory_recalls rows.
func (s *Store) MarkOriginUnavailable(ctx context.Context, eventID string) error {
	if err := s.checkReady(); err != nil {
		return err
	}
	eventID = strings.TrimSpace(eventID)
	if eventID == "" {
		return fmt.Errorf("memstore: origin event id is required")
	}

	var domainID, sourceLocator string
	var available int
	if err := s.db.QueryRowContext(
		ctx,
		`SELECT domain_id, source_locator, available FROM memory_origin_events WHERE event_id=?`,
		eventID,
	).Scan(&domainID, &sourceLocator, &available); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("memstore: origin event %q not found or already unavailable", eventID)
		}
		return err
	}
	if available != 1 {
		return fmt.Errorf("memstore: origin event %q not found or already unavailable", eventID)
	}

	if s.ledger != nil {
		digestInput := strings.TrimSpace(sourceLocator)
		if digestInput == "" {
			digestInput = eventID
		}
		locatorDigest, keyID, _ := s.ledger.Digest(digestInput)
		if _, err := s.ledger.RecordOriginRetraction(ctx, eventID, domainID, locatorDigest, keyID); err != nil {
			return fmt.Errorf("memstore: persist origin retraction: %w", err)
		}
	}

	s.mu.Lock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	applied, err := s.markOriginUnavailableTx(ctx, tx, eventID, s.now())
	if err != nil {
		_ = tx.Rollback()
		s.mu.Unlock()
		return err
	}
	if !applied {
		_ = tx.Rollback()
		s.mu.Unlock()
		return fmt.Errorf("memstore: origin event %q not found or already unavailable", eventID)
	}
	if err := tx.Commit(); err != nil {
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()

	if s.ledger != nil {
		if err := s.ledger.MarkOriginRetractionApplied(ctx, eventID); err != nil {
			return fmt.Errorf("memstore: mark origin retraction applied: %w", err)
		}
	}
	return nil
}

func (s *Store) markOriginUnavailableTx(
	ctx context.Context,
	tx *sql.Tx,
	eventID string,
	now int64,
) (bool, error) {
	res, err := tx.ExecContext(ctx,
		`UPDATE memory_origin_events SET available=0 WHERE event_id=? AND available=1`, eventID)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT DISTINCT entry_id FROM sources WHERE origin_event_id=?`, eventID)
	if err != nil {
		return false, err
	}
	var entryIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return false, err
		}
		entryIDs = append(entryIDs, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return false, err
	}
	_ = rows.Close()

	affected := 0
	var affectedEntryIDs []string
	for _, id := range entryIDs {
		var support int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM sources s
			 LEFT JOIN memory_origin_events o ON o.event_id=s.origin_event_id
			 WHERE s.entry_id=?
			   AND (s.origin_event_id='' OR (o.event_id IS NOT NULL AND o.available=1))`,
			id).Scan(&support); err != nil {
			return false, err
		}
		if support > 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE entries SET evidence_status='unsupported', freshness='stale',
			 row_revision=row_revision+1, updated_at=? WHERE id=?`, now, id); err != nil {
			return false, err
		}
		if err := s.invalidateSummariesForEntryTx(ctx, tx, id, "origin_unavailable"); err != nil {
			return false, err
		}
		affectedEntryIDs = append(affectedEntryIDs, id)
		affected++
	}

	if err := cascadeOriginRetractionTx(ctx, tx, eventID, affectedEntryIDs, now); err != nil {
		return false, err
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation: "origin_unavailable", TargetEntryID: eventID,
		Reason: "trusted source retracted", AffectedCount: affected, CreatedAt: now,
		ReasonCode: "source_unavailable",
	}); err != nil {
		return false, err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return false, err
	}
	return true, nil
}

func cascadeOriginRetractionTx(
	ctx context.Context,
	tx *sql.Tx,
	eventID string,
	affectedEntryIDs []string,
	now int64,
) error {
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE relationship_state SET valid_to=?, updated_at=?
		 WHERE source_event_id=? AND valid_to IS NULL`,
		now, now, eventID,
	); err != nil {
		return fmt.Errorf("memstore: archive relationship_state for retracted origin: %w", err)
	}

	var commitmentIDs []string
	cRows, err := tx.QueryContext(
		ctx,
		`SELECT id FROM memory_commitments WHERE source_event_id=?`,
		eventID,
	)
	if err != nil {
		return fmt.Errorf("memstore: query commitments for retracted origin: %w", err)
	}
	for cRows.Next() {
		var id string
		if err := cRows.Scan(&id); err != nil {
			_ = cRows.Close()
			return err
		}
		commitmentIDs = append(commitmentIDs, id)
	}
	if err := cRows.Err(); err != nil {
		_ = cRows.Close()
		return err
	}
	_ = cRows.Close()

	if len(commitmentIDs) > 0 {
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE memory_commitments SET status='proposed', revision=revision+1, updated_at=?
			 WHERE source_event_id=? AND status NOT IN ('cancelled','fulfilled','proposed')`,
			now, eventID,
		); err != nil {
			return fmt.Errorf("memstore: downgrade commitments for retracted origin: %w", err)
		}
	}

	refSet := map[string]bool{eventID: true}
	for _, cid := range commitmentIDs {
		refSet[cid] = true
	}
	entrySet := map[string]bool{}
	for _, eid := range affectedEntryIDs {
		entrySet[eid] = true
	}
	rRows, err := tx.QueryContext(
		ctx,
		`SELECT id, entry_ids, target_ref FROM memory_recalls
		 WHERE status NOT IN ('cancelled','sent')`,
	)
	if err != nil {
		return fmt.Errorf("memstore: query recalls for retracted origin: %w", err)
	}
	var cancelRecallIDs []string
	for rRows.Next() {
		var id, entryIDsRaw, targetRef string
		if err := rRows.Scan(&id, &entryIDsRaw, &targetRef); err != nil {
			_ = rRows.Close()
			return err
		}
		matched := refSet[strings.TrimSpace(targetRef)]
		if !matched && len(entrySet) > 0 && strings.TrimSpace(entryIDsRaw) != "" {
			for _, part := range strings.Split(entryIDsRaw, ",") {
				if entrySet[strings.TrimSpace(part)] {
					matched = true
					break
				}
			}
		}
		if matched {
			cancelRecallIDs = append(cancelRecallIDs, id)
		}
	}
	if err := rRows.Err(); err != nil {
		_ = rRows.Close()
		return err
	}
	_ = rRows.Close()

	for _, id := range cancelRecallIDs {
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE memory_recalls SET status='cancelled' WHERE id=?`,
			id,
		); err != nil {
			return fmt.Errorf("memstore: cancel recall %q for retracted origin: %w", id, err)
		}
	}
	return nil
}

// EnqueueOriginCleanup enqueues backend cleanup jobs for all locatable sources
// linked to eventID so JSONL/Seahorse/Evolution cleaners can remove copies and
// persist forget_receipts. The job id is deterministic ("origin:" + eventID).
func (s *Store) EnqueueOriginCleanup(ctx context.Context, eventID string) error {
	if err := s.checkReady(); err != nil {
		return err
	}
	if s.ledger == nil {
		return fmt.Errorf("memstore: forget ledger unavailable")
	}
	eventID = strings.TrimSpace(eventID)
	if eventID == "" {
		return fmt.Errorf("memstore: origin event id is required")
	}

	var domainID string
	if err := s.db.QueryRowContext(
		ctx,
		`SELECT domain_id FROM memory_origin_events WHERE event_id=?`,
		eventID,
	).Scan(&domainID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("memstore: origin event %q not found", eventID)
		}
		return err
	}

	s.mu.Lock()
	locators, err := s.originLocatorsLocked(ctx, eventID)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if len(locators) == 0 {
		return fmt.Errorf("memstore: origin event %q has no locatable source", eventID)
	}

	jobID := "origin:" + eventID
	manifest := MarshalManifest(ForgetTargetManifest{
		Version:        ForgetManifestVersionV2,
		OriginEventIDs: []string{eventID},
		Locators:       locators,
	})
	digest, keyID, hashVersion := s.ledger.Digest(jobID)
	intent, err := s.ledger.RecordIntent(ctx, ForgetIntent{
		RequestID:      jobID,
		DomainID:       domainID,
		ScopeJSON:      `{"source":"origin_retraction"}`,
		SelectorType:   "origin_event",
		SelectorDigest: digest,
		HashVersion:    hashVersion,
		KeyID:          keyID,
		TargetManifest: manifest,
	})
	if err != nil {
		return fmt.Errorf("memstore: record origin cleanup intent: %w", err)
	}
	if err := s.ledger.MarkApplied(ctx, intent.Seq, s.revision.Load()); err != nil {
		return fmt.Errorf("memstore: mark origin cleanup intent applied: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if _, err := s.db.ExecContext(
		ctx,
		`INSERT OR IGNORE INTO memory_jobs
		 (job_id,job_kind,input_fingerprint,generation,policy_revision,state,attempts,
		  next_run_at,priority,payload,created_at,updated_at)
		 VALUES(?,?,?,0,0,'pending',0,?,0,?,?,?)`,
		jobID, "forget_cleanup", jobID, now, manifest, now, now,
	); err != nil {
		return fmt.Errorf("memstore: enqueue origin cleanup job: %w", err)
	}
	return nil
}

func (s *Store) originLocatorsLocked(ctx context.Context, eventID string) ([]SourceLocator, error) {
	return s.querySourceLocatorsLocked(ctx, "origin_event_id", eventID)
}
