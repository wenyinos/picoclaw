package memstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// prepareAddInput validates and fills write defaults shared by Add and
// Correct. Secrets are rejected here, before any transaction starts.
func prepareAddInput(in *AddInput) error {
	if strings.TrimSpace(in.Text) == "" {
		return fmt.Errorf("memstore: empty text")
	}
	// Secrets are a storage-level invariant, not a policy applied by one
	// caller: tools, API handlers, extraction and imports all pass through Add.
	if strings.TrimSpace(in.Sensitivity) == SensitivitySecret ||
		SensitivityForText(in.Text) == SensitivitySecret {
		return fmt.Errorf("memstore: credentials and secrets are never stored in long-term memory")
	}
	in.Realm = normalizeRealm(in.Realm)
	in.Layer = normalizeLayer(in.Layer)
	in.Predicate = normalizePredicateTraced(in.Predicate, &in.Attributes)
	in.Facet = strings.TrimSpace(in.Facet)
	if in.Scope == "" {
		in.Scope = "user"
	}
	if in.Audience == "" {
		in.Audience = "all"
	}
	if strings.TrimSpace(in.DomainID) == "" {
		in.DomainID = DomainLegacyUnassigned
	}
	if strings.TrimSpace(in.Sensitivity) == "" {
		in.Sensitivity = "normal"
	}
	if strings.TrimSpace(in.EvidenceStatus) == "" {
		in.EvidenceStatus = EvidenceSupported
	}
	if strings.TrimSpace(in.Freshness) == "" {
		in.Freshness = FreshnessUnknown
	}
	if in.Confidence <= 0 {
		in.Confidence = 0.7
	}
	if in.EventTimePrecision == "" {
		in.EventTimePrecision = PrecisionUnknown
	}
	if in.EventTimeSource == "" {
		if in.SourceType == SourceInferred || in.SourceType == SourceLLMInferred {
			in.EventTimeSource = "model_inferred"
		} else {
			in.EventTimeSource = "user_stated"
		}
	}
	if err := validateTemporalInput(in); err != nil {
		return err
	}
	return nil
}

var (
	minValidEventTimeMs = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	maxValidEventTimeMs = time.Date(2200, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
)

func isValidEventTimePrecision(p string) bool {
	switch p {
	case PrecisionExact, PrecisionDate, PrecisionApproximate,
		PrecisionRange, PrecisionNarrative, PrecisionPlanned, PrecisionUnknown:
		return true
	default:
		return false
	}
}

func validateTemporalInput(in *AddInput) error {
	if !isValidEventTimePrecision(in.EventTimePrecision) {
		return fmt.Errorf("memstore: invalid event_time_precision %q", in.EventTimePrecision)
	}
	if in.EventTimezone != "" {
		if _, err := time.LoadLocation(in.EventTimezone); err != nil {
			return fmt.Errorf("memstore: invalid event_timezone %q: %w", in.EventTimezone, err)
		}
	}
	checkMsRange := func(name string, v *int64) error {
		if v == nil {
			return nil
		}
		if *v >= 1_000_000_000 && *v < 10_000_000_000 {
			return fmt.Errorf("memstore: %s=%d appears to be Unix seconds instead of milliseconds", name, *v)
		}
		if *v < minValidEventTimeMs || *v > maxValidEventTimeMs {
			return fmt.Errorf("memstore: %s=%d out of valid millisecond range [%d, %d]",
				name, *v, minValidEventTimeMs, maxValidEventTimeMs)
		}
		return nil
	}
	if err := checkMsRange("event_at", in.EventAt); err != nil {
		return err
	}
	if err := checkMsRange("event_start", in.EventStart); err != nil {
		return err
	}
	if err := checkMsRange("event_end", in.EventEnd); err != nil {
		return err
	}
	if in.EventStart != nil && in.EventEnd != nil && *in.EventStart > *in.EventEnd {
		return fmt.Errorf("memstore: event_start (%d) must be <= event_end (%d)", *in.EventStart, *in.EventEnd)
	}
	if in.ValidFrom != nil && in.ValidTo != nil && *in.ValidFrom > *in.ValidTo {
		return fmt.Errorf("memstore: valid_from (%d) must be <= valid_to (%d)", *in.ValidFrom, *in.ValidTo)
	}
	if (in.EventTimePrecision == PrecisionApproximate || in.EventTimePrecision == PrecisionNarrative) &&
		in.EventAt != nil && in.EventStart == nil && in.EventEnd == nil {
		return fmt.Errorf(
			"memstore: %s precision cannot use a single event_at without event_start/event_end",
			in.EventTimePrecision,
		)
	}
	return nil
}

// forgottenTx reports whether text was permanently forgotten. Both the main
// operation log and the independent ledger are checked so a restored backup
// cannot be used to re-learn the same content.
func (s *Store) forgottenTx(ctx context.Context, tx *sql.Tx, hash, text string) (bool, error) {
	var forgotten int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM memory_operations WHERE operation IN ('forget','replay_forget') AND content_hash=?`,
		hash).Scan(&forgotten); err != nil {
		return false, err
	}
	if forgotten > 0 {
		return true, nil
	}
	if s.ledger != nil {
		return s.ledger.HasDigestAcrossKeys(ctx, text)
	}
	return false, nil
}

func (s *Store) validateOriginTx(ctx context.Context, tx *sql.Tx, in AddInput) error {
	eventID := strings.TrimSpace(in.OriginEventID)
	if eventID == "" {
		return nil
	}
	var available int
	var domainID string
	var revision int64
	if err := tx.QueryRowContext(ctx,
		`SELECT available,domain_id,origin_revision FROM memory_origin_events WHERE event_id=?`,
		eventID).Scan(&available, &domainID, &revision); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("memstore: origin event %q was not recorded by the host", eventID)
		}
		return err
	}
	if available != 1 {
		return fmt.Errorf("memstore: origin event %q is unavailable", eventID)
	}
	if domainID != in.DomainID {
		return fmt.Errorf("memstore: origin event domain %q does not match write domain %q", domainID, in.DomainID)
	}
	if in.OriginRevision > 0 && in.OriginRevision != revision {
		return fmt.Errorf("memstore: origin event revision %d does not match recorded %d", in.OriginRevision, revision)
	}
	return nil
}

func (s *Store) prepareEvidenceRoot(in *AddInput) error {
	if strings.TrimSpace(in.EvidenceRoot) != "" {
		if _, ok := parseEvidenceRoot(in.EvidenceRoot); !ok {
			return fmt.Errorf("memstore: malformed evidence root")
		}
		return nil
	}
	if strings.TrimSpace(in.EvidenceText) == "" {
		return nil
	}
	sourced := in.SourceType == SourceInferred || in.SessionKey != "" || in.OriginEventID != ""
	if s.ledger == nil {
		if sourced {
			return fmt.Errorf("memstore: sourced write needs a healthy forget ledger for its evidence root")
		}
		return nil
	}
	rootType := strings.TrimSpace(in.EvidenceRootType)
	if rootType == "" {
		rootType = "manual.evidence"
	}
	digest, keyID, _ := s.ledger.Digest(in.EvidenceText)
	root, err := encodeEvidenceRoot(rootType, keyID, digest)
	if err != nil {
		return err
	}
	in.EvidenceRoot = root
	return nil
}

// Add inserts or merges a memory after exact/near duplicate and conflict checks.
func (s *Store) Add(ctx context.Context, in AddInput) (*AddResult, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}
	if err := prepareAddInput(&in); err != nil {
		return nil, err
	}
	if err := s.prepareEvidenceRoot(&in); err != nil {
		return nil, err
	}
	now := s.now()
	norm := Normalize(in.Text)
	hash := ContentHash(norm)
	sim := SimHash(norm)

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := s.validateOriginTx(ctx, tx, in); err != nil {
		return nil, err
	}
	// 0. forget tombstone: a forgotten sentence must not come back just because
	// the next turn extracts the same words again. The independent ledger is
	// checked too, so a restored backup cannot re-learn it either.
	if !in.BypassForgetTombstone {
		blocked, err := s.forgottenTx(ctx, tx, hash, in.Text)
		if err != nil {
			return nil, err
		}
		if blocked {
			return &AddResult{Action: "blocked_forget"}, nil
		}
	}

	// 1. exact duplicate within the same domain, including pending/archived
	// rows so repeated imports cannot create copies of the same memory. The
	// domain filter is what keeps identical text in another permission
	// partition independent (FR-03/B03).
	var existingID, existingStatus string
	explicitSupersede := strings.TrimSpace(in.SupersedesID) != ""
	if !explicitSupersede {
		err = tx.QueryRowContext(ctx,
			`SELECT id, status FROM entries WHERE content_hash=? AND domain_id=?
		 ORDER BY CASE status WHEN 'active' THEN 0 WHEN 'pending_review' THEN 1 ELSE 2 END
		 LIMIT 1`, hash, in.DomainID).Scan(&existingID, &existingStatus)
		if err == nil {
			if err := mergeInto(ctx, tx, existingID, in, now); err != nil {
				return nil, err
			}
			if err := s.bumpRevision(ctx, tx); err != nil {
				return nil, err
			}
			if err := tx.Commit(); err != nil {
				return nil, err
			}
			e, err := s.Get(ctx, existingID)
			if err != nil {
				return nil, fmt.Errorf("memstore: load duplicate entry %q: %w", existingID, err)
			}
			return &AddResult{Action: "duplicate", Entry: e, ExistingID: existingID}, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}

		// 2. template fold, same domain only.
		if in.TemplateKey != "" {
			err = tx.QueryRowContext(
				ctx,
				`SELECT id FROM entries WHERE template_key=? AND domain_id=? AND status IN ('active','pending_review') LIMIT 1`,
				in.TemplateKey,
				in.DomainID,
			).Scan(&existingID)
			if err == nil {
				if err := mergeInto(ctx, tx, existingID, in, now); err != nil {
					return nil, err
				}
				if err := s.bumpRevision(ctx, tx); err != nil {
					return nil, err
				}
				if err := tx.Commit(); err != nil {
					return nil, err
				}
				e, err := s.Get(ctx, existingID)
				if err != nil {
					return nil, fmt.Errorf("memstore: load merged entry %q: %w", existingID, err)
				}
				return &AddResult{Action: "merged", Entry: e, ExistingID: existingID}, nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
		}

		// 3. near duplicate within the same domain/realm/layer.
		rows, err := tx.QueryContext(ctx,
			`SELECT id, normalized, simhash FROM entries
		 WHERE status IN ('active','pending_review') AND domain_id=? AND realm=? AND layer=?
		 ORDER BY updated_at DESC LIMIT 300`,
			in.DomainID, in.Realm, in.Layer)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, candidateNorm string
			var candidateSim int64
			if err := rows.Scan(&id, &candidateNorm, &candidateSim); err != nil {
				_ = rows.Close()
				return nil, err
			}
			// Chinese bigram Jaccard: 0.75 merges paraphrases such as
			// "避开花生" / "请避开" without collapsing unrelated short facts.
			if Jaccard(norm, candidateNorm) >= 0.75 || Hamming(sim, candidateSim) <= 3 {
				_ = rows.Close()
				if err := mergeInto(ctx, tx, id, in, now); err != nil {
					return nil, err
				}
				if err := s.bumpRevision(ctx, tx); err != nil {
					return nil, err
				}
				if err := tx.Commit(); err != nil {
					return nil, err
				}
				e, err := s.Get(ctx, id)
				if err != nil {
					return nil, fmt.Errorf("memstore: load merged entry %q: %w", id, err)
				}
				return &AddResult{Action: "merged", Entry: e, ExistingID: id}, nil
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}

	// 4. conflict: explicit supersede wins; automatic supersede is limited to
	// scalar profile facts with an explicit facet. A pinned core entry is never
	// replaced automatically: the new value waits for review instead.
	supersededID, pinnedBlockID, err := resolveSupersededID(ctx, tx, in, now)
	if err != nil {
		return nil, err
	}

	status := writeStatus(in, pinnedBlockID)
	e, err := buildAndInsertEntryTx(ctx, tx, in, now, status, supersededID, pinnedBlockID)
	if err != nil {
		return nil, err
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation:     "add",
		TargetEntryID: e.ID,
		ContentHash:   e.ContentHash,
		Reason:        "memory add",
		AffectedCount: 1,
		CreatedAt:     now,
		ReasonCode:    "add",
	}); err != nil {
		return nil, err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	action := "added"
	if supersededID != "" {
		action = "superseded"
	}
	if pinnedBlockID != "" {
		action = "pending_review"
	}
	return &AddResult{Action: action, Entry: e, ExistingID: supersededID}, nil
}

func writeStatus(in AddInput, pinnedBlockID string) string {
	status := strings.TrimSpace(in.ForceStatus)
	if status == "" {
		switch {
		case pinnedBlockID != "":
			status = StatusPending
		case in.Realm == RealmUnknown:
			status = StatusPending
		default:
			status = StatusActive
		}
	}
	return status
}

// buildAndInsertEntryTx writes the replacement entry plus its supersede edge,
// contradiction edge and source inside the caller's transaction. Correct uses
// the same helper so the new version and its audit edge commit atomically.
func buildAndInsertEntryTx(
	ctx context.Context,
	tx *sql.Tx,
	in AddInput,
	now int64,
	status, supersededID, pinnedBlockID string,
) (*Entry, error) {
	norm := Normalize(in.Text)
	hash := ContentHash(norm)
	sim := SimHash(norm)
	e := Entry{
		ID:              newID(),
		Realm:           in.Realm,
		Layer:           in.Layer,
		Scope:           in.Scope,
		Audience:        in.Audience,
		Subject:         strings.TrimSpace(in.Subject),
		Predicate:       strings.TrimSpace(in.Predicate),
		Facet:           strings.TrimSpace(in.Facet),
		Value:           strings.TrimSpace(in.Value),
		Text:            strings.TrimSpace(in.Text),
		Normalized:      norm,
		ContentHash:     hash,
		Simhash:         sim,
		TemplateKey:     in.TemplateKey,
		Occurrences:     1,
		Importance:      clamp01(in.Importance),
		EmotionalWeight: clamp01(in.EmotionalWeight),
		Valence:         clamp(in.Valence, -1, 1),
		Confidence:      clamp01(in.Confidence),
		Status:          status,
		EventAt:         in.EventAt,
		ExpiresAt:       in.ExpiresAt,
		CreatedAt:       now,
		UpdatedAt:       now,
		Attributes:      in.Attributes,

		EventTimePrecision: in.EventTimePrecision,
		EventTimezone:      in.EventTimezone,
		EventTimeSource:    in.EventTimeSource,
		ValidFrom:          in.ValidFrom,
		ValidTo:            in.ValidTo,
		PinnedCore:         in.PinnedCore,

		DomainID:       in.DomainID,
		RowRevision:    1,
		EventStart:     in.EventStart,
		EventEnd:       in.EventEnd,
		Sensitivity:    in.Sensitivity,
		Qualifiers:     strings.TrimSpace(in.Qualifiers),
		EvidenceStatus: in.EvidenceStatus,
		Freshness:      in.Freshness,
	}
	if e.Qualifiers != "" {
		e.QualifiersHash = ContentHash(Normalize(e.Qualifiers))
	}
	if e.Importance == 0 {
		e.Importance = 0.5
	}
	attrs, _ := json.Marshal(e.Attributes)
	if e.Attributes == nil {
		attrs = []byte("{}")
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO entries (`+entryColumns+`)
		VALUES (`+entryPlaceholders+`)`,
		e.ID, e.Realm, e.Layer, e.Scope, e.Audience, e.Subject, e.Predicate, e.Facet, e.Value,
		e.Text, e.Normalized, e.ContentHash, e.Simhash, e.TemplateKey, e.ClusterID,
		e.Occurrences, e.Importance, e.EmotionalWeight, e.Valence, e.Confidence,
		e.Status, e.EventAt, e.ExpiresAt, e.CreatedAt, e.UpdatedAt, e.LastUsedAt,
		e.UseCount, string(attrs),
		e.EventTimePrecision, e.EventTimezone, e.EventTimeSource,
		e.ValidFrom, e.ValidTo, boolInt(e.PinnedCore),
		e.DomainID, e.RowRevision, e.ArchivedFrom, e.EventStart, e.EventEnd,
		e.Sensitivity, e.Qualifiers, e.QualifiersHash, e.EvidenceStatus, e.Freshness); err != nil {
		return nil, err
	}
	if supersededID != "" {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO supersedes(entry_id,superseded_id,created_at) VALUES(?,?,?)`,
			e.ID, supersededID, now); err != nil {
			return nil, err
		}
		if err := insertRelation(ctx, tx, Relation{
			SourceID: e.ID, TargetID: supersededID, RelationType: RelSupersedes,
			Confidence: 1, SourceType: SourceExplicit, CreatedAt: now,
		}); err != nil {
			return nil, err
		}
	}
	if pinnedBlockID != "" {
		if err := insertRelation(ctx, tx, Relation{
			SourceID: e.ID, TargetID: pinnedBlockID, RelationType: RelContradicts,
			Confidence: 0.8, SourceType: SourceInferred, CreatedAt: now,
		}); err != nil {
			return nil, err
		}
	}
	if err := insertSource(ctx, tx, e.ID, in, now); err != nil {
		return nil, err
	}
	return &e, nil
}

// resolveSupersededID returns the entry that the new write replaces and, when
// an automatic conflict hit a pinned core entry, the pinned entry that blocked
// the replacement. Pinned entries can only be replaced through Correct.
func resolveSupersededID(ctx context.Context, tx *sql.Tx, in AddInput, now int64) (string, string, error) {
	if id := strings.TrimSpace(in.SupersedesID); id != "" {
		var status, domainID, layer string
		var pinned int
		if err := tx.QueryRowContext(ctx, `SELECT status, pinned_core, domain_id, layer FROM entries WHERE id=?`, id).
			Scan(&status, &pinned, &domainID, &layer); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return "", "", fmt.Errorf("memstore: supersedes target %q not found", id)
			}
			return "", "", err
		}
		if domainID != in.DomainID {
			return "", "", fmt.Errorf("memstore: cannot supersede an entry across permission domains")
		}
		if status != StatusActive {
			return "", "", fmt.Errorf("memstore: supersedes target %q is not active", id)
		}
		// Correct already passed its Force approval gate in CorrectAtRevision;
		// plain Add writes cannot supersede a boundary rule directly.
		if normalizeLayer(layer) == LayerBoundary && !in.Force {
			return "", "", ErrBoundaryProposalRequired
		}
		if pinned == 1 && !in.Force {
			return "", "", fmt.Errorf("memstore: entry %q is pinned_core, use memory.correct with force", id)
		}
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE entries SET status='superseded', valid_to=?, row_revision=row_revision+1, updated_at=? WHERE id=?`,
			now,
			now,
			id,
		); err != nil {
			return "", "", err
		}
		return id, "", nil
	}

	if in.Layer != LayerProfile || strings.TrimSpace(in.Facet) == "" ||
		strings.TrimSpace(in.Value) == "" || strings.TrimSpace(in.Subject) == "" ||
		!isScalarPredicate(in.Predicate) {
		return "", "", nil
	}

	var oldID, oldValue, oldLayer string
	var oldPinned int
	err := tx.QueryRowContext(ctx,
		`SELECT id, value, pinned_core, layer FROM entries
		 WHERE status='active' AND domain_id=? AND realm=? AND subject=? AND predicate=? AND facet=?
		 ORDER BY updated_at DESC LIMIT 1`,
		in.DomainID, in.Realm, in.Subject, in.Predicate, in.Facet).Scan(&oldID, &oldValue, &oldPinned, &oldLayer)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	if Normalize(oldValue) == Normalize(in.Value) {
		return "", "", nil
	}
	// A boundary rule is never replaced by an automatic profile conflict.
	if normalizeLayer(oldLayer) == LayerBoundary {
		return "", "", ErrBoundaryProposalRequired
	}
	if oldPinned == 1 {
		return "", oldID, nil
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE entries SET status='superseded', valid_to=?, row_revision=row_revision+1, updated_at=? WHERE id=?`,
		now,
		now,
		oldID,
	); err != nil {
		return "", "", err
	}
	return oldID, "", nil
}

func mergeInto(ctx context.Context, tx *sql.Tx, id string, in AddInput, now int64) error {
	if _, err := tx.ExecContext(ctx,
		`UPDATE entries SET occurrences=occurrences+1, updated_at=?,
		 importance=MAX(importance,?), confidence=MAX(confidence,?)
		 WHERE id=?`, now, clamp01(in.Importance), clamp01(in.Confidence), id); err != nil {
		return err
	}
	return insertSource(ctx, tx, id, in, now)
}

func insertSource(ctx context.Context, tx *sql.Tx, entryID string, in AddInput, now int64) error {
	sourceType := in.SourceType
	if sourceType == "" {
		sourceType = SourceManual
	}
	confidence := in.Confidence
	if confidence <= 0 {
		confidence = 0.8
	}
	originRevision := in.OriginRevision
	if originRevision <= 0 {
		originRevision = 1
	}
	_, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO sources(entry_id,conversation_id,session_key,message_id,
			source_id,source_type,evidence_text,extraction_model,prompt_version,
			confidence,user_confirmed,origin_event_id,origin_revision,
			confirmation_event_id,evidence_root,created_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		entryID, in.ConversationID, in.SessionKey, in.MessageID,
		in.SourceID, sourceType, truncateRunes(strings.TrimSpace(in.EvidenceText), 120),
		in.ModelID, in.PromptVersion, confidence, boolInt(in.SourceConfirmed),
		in.OriginEventID, originRevision, in.ConfirmationEventID, in.EvidenceRoot, now)
	return err
}

// insertRelation stores a typed edge, ignoring duplicates.
func insertRelation(ctx context.Context, tx *sql.Tx, r Relation) error {
	if r.Confidence <= 0 {
		r.Confidence = 1
	}
	if r.SourceType == "" {
		r.SourceType = SourceInferred
	}
	_, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO memory_relations
			(source_id,target_id,relation_type,confidence,source_type,created_at)
		 VALUES(?,?,?,?,?,?)`,
		r.SourceID, r.TargetID, r.RelationType, r.Confidence, r.SourceType, r.CreatedAt)
	return err
}

// Update applies editable metadata to an entry. Content changes go through
// Correct so a correction gets a version and its own evidence; pinned_core
// entries refuse text/audience/status changes unless force is set (B02).
func (s *Store) Update(ctx context.Context, id string, in AddInput) (*Entry, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}

	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()

	old, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Text) != "" && strings.TrimSpace(in.Text) != old.Text {
		return nil, fmt.Errorf("memstore: Update cannot change text; use Correct")
	}
	if in.ForceStatus != "" && in.ForceStatus != old.Status {
		return nil, fmt.Errorf("memstore: Update cannot change lifecycle status; use SetStatus or a governed plan")
	}
	if in.PinnedCore && !old.PinnedCore {
		return nil, fmt.Errorf("memstore: pinned core changes require explicit owner approval")
	}
	if old.PinnedCore && !in.Force {
		switch {
		case in.Audience != "" && in.Audience != old.Audience:
			return nil, fmt.Errorf("memstore: entry %q is pinned_core; audience changes need explicit approval", id)
		case in.Scope != "" && in.Scope != old.Scope:
			return nil, fmt.Errorf("memstore: entry %q is pinned_core; scope changes need explicit approval", id)
		case in.Realm != "" && normalizeRealm(in.Realm) != old.Realm:
			return nil, fmt.Errorf("memstore: entry %q is pinned_core; realm changes need explicit approval", id)
		case in.Layer != "" && normalizeLayer(in.Layer) != old.Layer:
			return nil, fmt.Errorf("memstore: entry %q is pinned_core; layer changes need explicit approval", id)
		case in.ForceStatus != "" && in.ForceStatus != old.Status:
			return nil, fmt.Errorf("memstore: entry %q is pinned_core; status changes need explicit approval", id)
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	sets := []string{"updated_at=?", "row_revision=row_revision+1"}
	args := []any{now}
	if in.Realm != "" {
		sets = append(sets, "realm=?")
		args = append(args, normalizeRealm(in.Realm))
	}
	if in.Layer != "" {
		sets = append(sets, "layer=?")
		args = append(args, normalizeLayer(in.Layer))
	}
	if in.Audience != "" {
		sets = append(sets, "audience=?")
		args = append(args, in.Audience)
	}
	if in.Scope != "" {
		sets = append(sets, "scope=?")
		args = append(args, in.Scope)
	}
	if in.Subject != "" {
		sets = append(sets, "subject=?")
		args = append(args, strings.TrimSpace(in.Subject))
	}
	if in.Predicate != "" {
		orig := strings.TrimSpace(in.Predicate)
		normalized := NormalizePredicate(orig)
		sets = append(sets, "predicate=?")
		args = append(args, normalized)
		if normalized == "待分类" && orig != "" && orig != "待分类" {
			attrs := map[string]any{}
			var existing string
			_ = tx.QueryRowContext(ctx, `SELECT attributes FROM entries WHERE id=?`, id).Scan(&existing)
			_ = json.Unmarshal([]byte(existing), &attrs)
			if _, ok := attrs["original_predicate"]; !ok {
				attrs["original_predicate"] = orig
			}
			raw, _ := json.Marshal(attrs)
			sets = append(sets, "attributes=?")
			args = append(args, string(raw))
		}
	}
	if in.Attributes != nil {
		raw, _ := json.Marshal(in.Attributes)
		sets = append(sets, "attributes=?")
		args = append(args, string(raw))
	}
	if in.PinnedCore {
		sets = append(sets, "pinned_core=?")
		args = append(args, boolInt(true))
	}
	if in.ValidFrom != nil {
		sets = append(sets, "valid_from=?")
		args = append(args, *in.ValidFrom)
	}
	if in.ValidTo != nil {
		sets = append(sets, "valid_to=?")
		args = append(args, *in.ValidTo)
	}
	if in.Facet != "" {
		sets = append(sets, "facet=?")
		args = append(args, strings.TrimSpace(in.Facet))
	}
	if in.Value != "" {
		sets = append(sets, "value=?")
		args = append(args, strings.TrimSpace(in.Value))
	}
	if in.Importance > 0 {
		sets = append(sets, "importance=?")
		args = append(args, clamp01(in.Importance))
	}
	if in.EmotionalWeight > 0 {
		sets = append(sets, "emotional_weight=?")
		args = append(args, clamp01(in.EmotionalWeight))
	}
	if in.ExpiresAt != nil {
		sets = append(sets, "expires_at=?")
		args = append(args, *in.ExpiresAt)
	}
	if in.ForceStatus != "" {
		sets = append(sets, "status=?")
		args = append(args, in.ForceStatus)
	}
	args = append(args, id)
	if _, err := tx.ExecContext(ctx, `UPDATE entries SET `+strings.Join(sets, ",")+` WHERE id=?`, args...); err != nil {
		return nil, err
	}
	if in.Audience != "" || in.Scope != "" || in.ForceStatus != "" ||
		in.Realm != "" || in.Layer != "" {
		if err := s.invalidateSummariesForEntryTx(ctx, tx, id, "update"); err != nil {
			return nil, err
		}
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation: "update", TargetEntryID: id, Reason: "metadata update",
		AffectedCount: 1, CreatedAt: now, ReasonCode: "metadata_update",
	}); err != nil {
		return nil, err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// SetStatus changes an entry's lifecycle status through an audited transition.
func (s *Store) SetStatus(ctx context.Context, id, status string) error {
	if err := s.checkReady(); err != nil {
		return err
	}
	switch status {
	case StatusActive, StatusPending, StatusArchived, StatusSuperseded:
	default:
		return fmt.Errorf("memstore: unsupported entry status %q", status)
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
		`UPDATE entries SET status=?, row_revision=row_revision+1, updated_at=? WHERE id=?`,
		status, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("memstore: entry %q not found", id)
	}
	if err := s.invalidateSummariesForEntryTx(ctx, tx, id, "status"); err != nil {
		return err
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation: "status", TargetEntryID: id, Reason: "lifecycle status update",
		AffectedCount: 1, CreatedAt: now, ReasonCode: "status_" + status,
	}); err != nil {
		return err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Compact archives expired entries and old low-value episodic memories.
func (s *Store) Compact(ctx context.Context, retentionDays int) (int, error) {
	if err := s.checkReady(); err != nil {
		return 0, err
	}

	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(
		ctx,
		`UPDATE entries SET status='archived', updated_at=? WHERE status='active' AND expires_at IS NOT NULL AND expires_at < ?`,
		now,
		now,
	)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if retentionDays > 0 {
		cutoff := time.UnixMilli(now).AddDate(0, 0, -retentionDays).UnixMilli()
		res2, err := tx.ExecContext(ctx,
			`UPDATE entries SET status='archived', updated_at=?
			 WHERE status='active' AND layer='episodic' AND importance < 0.5 AND updated_at < ?`,
			now, cutoff)
		if err != nil {
			return int(n), err
		}
		n2, _ := res2.RowsAffected()
		n += n2
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation:     "compact",
		AffectedCount: int(n),
		CreatedAt:     now,
	}); err != nil {
		return int(n), err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return int(n), err
	}
	return int(n), tx.Commit()
}
