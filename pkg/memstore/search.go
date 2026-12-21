package memstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// SearchEntries is the administrative/tool search path. Unlike Search, it is
// not limited to episodic/procedural memories and does not apply audience
// filtering unless the caller explicitly asks for an audience. This lets the
// memory tool find profile, relationship, boundary, and private memories.
func (s *Store) SearchEntries(ctx context.Context, opts SearchOptions) ([]Entry, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}
	scored, err := s.retrieveCandidates(ctx, opts, true)
	if err != nil {
		return nil, err
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	offset := opts.Offset
	if offset < 0 {
		offset = 0
	}
	if offset >= len(scored) {
		return []Entry{}, nil
	}
	scored = scored[offset:]
	if len(scored) > limit {
		scored = scored[:limit]
	}
	out := make([]Entry, 0, len(scored))
	for _, item := range scored {
		out = append(out, item.entry)
	}
	return out, nil
}

func recencyScore(updatedAt, now int64) float64 {
	age := now - updatedAt
	if age <= 0 {
		return 1
	}
	recency := 1 - float64(age)/(1000*60*60*24*30)
	if recency < 0 {
		return 0
	}
	return recency
}

// RepairFilter selects entries for a bulk migration. Empty fields mean "any".
type RepairFilter struct {
	Realm    string `json:"realm"`
	Layer    string `json:"layer"`
	Status   string `json:"status"`
	Audience string `json:"audience"`
	Query    string `json:"query"`
}

// RepairTarget is the new classification for matched entries.
type RepairTarget struct {
	Realm    string `json:"realm"`
	Layer    string `json:"layer"`
	Audience string `json:"audience"`
}

// RepairPreview reports how many entries match a migration and returns a small
// sample for confirmation together with the guard values required by apply.
type RepairPreview struct {
	Count             int     `json:"count"`
	Entries           []Entry `json:"entries"`
	FilterFingerprint string  `json:"filter_fingerprint"`
	Revision          int64   `json:"revision"`
}

// RepairGuard binds an apply request to the preview the operator confirmed.
type RepairGuard struct {
	FilterFingerprint string `json:"filter_fingerprint"`
	ExpectedCount     int    `json:"expected_count"`
	ExpectedRevision  int64  `json:"expected_revision"`
}

// ErrRepairPreviewMismatch indicates the database changed since the preview.
var ErrRepairPreviewMismatch = errors.New("memstore: repair preview is stale")

// RepairFilterFingerprint returns a stable digest for a repair filter.
func RepairFilterFingerprint(filter RepairFilter) string {
	data, _ := json.Marshal(filter)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func repairWhere(filter RepairFilter) (string, []any) {
	where := []string{"1=1"}
	args := []any{}
	if filter.Realm != "" {
		where = append(where, "realm=?")
		args = append(args, filter.Realm)
	}
	if filter.Layer != "" {
		where = append(where, "layer=?")
		args = append(args, filter.Layer)
	}
	if filter.Status != "" && !strings.EqualFold(filter.Status, "all") {
		where = append(where, "status=?")
		args = append(args, filter.Status)
	}
	if filter.Audience != "" {
		where = append(where, "audience=?")
		args = append(args, filter.Audience)
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		where = append(where, "(text LIKE ? OR value LIKE ? OR subject LIKE ? OR predicate LIKE ? OR facet LIKE ?)")
		like := "%" + q + "%"
		args = append(args, like, like, like, like, like)
	}
	return strings.Join(where, " AND "), args
}

func validateRepairTarget(target RepairTarget) error {
	switch target.Realm {
	case RealmReal, RealmFictional, RealmWork, RealmUnknown:
	default:
		return fmt.Errorf("memstore: invalid target realm %q", target.Realm)
	}
	switch target.Layer {
	case LayerPersona, LayerProfile, LayerRelationship, LayerEpisodic, LayerProcedural, LayerBoundary:
	default:
		return fmt.Errorf("memstore: invalid target layer %q", target.Layer)
	}
	if target.Audience != "" && target.Audience != "all" && target.Audience != "private" &&
		!strings.HasPrefix(target.Audience, "channel:") {
		return fmt.Errorf("memstore: invalid target audience %q", target.Audience)
	}
	return nil
}

// PreviewRepair counts matching entries and returns up to 20 examples.
func (s *Store) PreviewRepair(ctx context.Context, filter RepairFilter) (RepairPreview, error) {
	if err := s.checkReady(); err != nil {
		return RepairPreview{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	where, args := repairWhere(filter)
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM entries WHERE `+where, args...).Scan(&count); err != nil {
		return RepairPreview{}, err
	}
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT `+entryColumns+` FROM entries WHERE `+where+` ORDER BY importance DESC, updated_at DESC LIMIT 20`,
		args...)
	if err != nil {
		return RepairPreview{}, err
	}
	defer rows.Close()
	var entries []Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return RepairPreview{}, err
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return RepairPreview{}, err
	}
	return RepairPreview{
		Count:             count,
		Entries:           entries,
		FilterFingerprint: RepairFilterFingerprint(filter),
		Revision:          s.Revision(),
	}, nil
}

// ApplyRepair creates a consistent backup and then updates the classification
// of matching entries in one transaction. Callers that show a preview should
// use ApplyRepairGuarded so stale previews are rejected before any side effect.
func (s *Store) ApplyRepair(ctx context.Context, filter RepairFilter, target RepairTarget) (int, string, error) {
	return s.ApplyRepairGuarded(ctx, filter, target, nil)
}

// ApplyRepairGuarded enforces the preview guard before creating a backup or
// modifying entries.
func (s *Store) ApplyRepairGuarded(
	ctx context.Context,
	filter RepairFilter,
	target RepairTarget,
	guard *RepairGuard,
) (int, string, error) {
	if err := s.checkReady(); err != nil {
		return 0, "", err
	}
	if err := validateRepairTarget(target); err != nil {
		return 0, "", err
	}
	if filter.Realm == "" && filter.Layer == "" && filter.Audience == "" && strings.TrimSpace(filter.Query) == "" {
		return 0, "", fmt.Errorf("memstore: refusing to reclassify without a realm, layer, audience, or query filter")
	}
	where, args := repairWhere(filter)

	s.mu.Lock()
	defer s.mu.Unlock()

	if guard != nil {
		if guard.FilterFingerprint == "" || guard.FilterFingerprint != RepairFilterFingerprint(filter) {
			return 0, "", fmt.Errorf("%w: filter fingerprint does not match", ErrRepairPreviewMismatch)
		}
		if guard.ExpectedRevision != 0 && guard.ExpectedRevision != s.Revision() {
			return 0, "", fmt.Errorf(
				"%w: revision changed (%d != %d)",
				ErrRepairPreviewMismatch,
				guard.ExpectedRevision,
				s.Revision(),
			)
		}
		var currentCount int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM entries WHERE `+where, args...).
			Scan(&currentCount); err != nil {
			return 0, "", err
		}
		if guard.ExpectedCount < 0 || currentCount != guard.ExpectedCount {
			return 0, "", fmt.Errorf(
				"%w: matched count changed (%d != %d)",
				ErrRepairPreviewMismatch,
				guard.ExpectedCount,
				currentCount,
			)
		}
	}

	backupPath, err := s.backupWithRotation(ctx, "repair")
	if err != nil {
		return 0, "", err
	}

	now := s.now()
	set := "realm=?, layer=?, updated_at=?, row_revision=row_revision+1"
	updateArgs := make([]any, 0, 4+len(args))
	if target.Audience != "" {
		set = "realm=?, layer=?, audience=?, updated_at=?, row_revision=row_revision+1"
		updateArgs = append(updateArgs, target.Realm, target.Layer, target.Audience, now)
	} else {
		updateArgs = append(updateArgs, target.Realm, target.Layer, now)
	}
	updateArgs = append(updateArgs, args...)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, backupPath, err
	}
	defer func() { _ = tx.Rollback() }()
	idRows, err := tx.QueryContext(ctx, `SELECT id FROM entries WHERE `+where, args...)
	if err != nil {
		return 0, backupPath, err
	}
	var affectedIDs []string
	for idRows.Next() {
		var id string
		if err := idRows.Scan(&id); err != nil {
			_ = idRows.Close()
			return 0, backupPath, err
		}
		affectedIDs = append(affectedIDs, id)
	}
	_ = idRows.Close()
	if err := idRows.Err(); err != nil {
		return 0, backupPath, err
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE entries SET `+set+` WHERE `+where, updateArgs...)
	if err != nil {
		return 0, backupPath, err
	}
	n, _ := res.RowsAffected()
	for _, id := range affectedIDs {
		if err := s.invalidateSummariesForEntryTx(ctx, tx, id, "repair"); err != nil {
			return 0, backupPath, err
		}
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation:     "repair",
		Reason:        fmt.Sprintf("reclassify to realm=%s layer=%s", target.Realm, target.Layer),
		AffectedCount: int(n),
		CreatedAt:     now,
	}); err != nil {
		return 0, backupPath, err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return 0, backupPath, err
	}
	if err := tx.Commit(); err != nil {
		return 0, backupPath, err
	}
	return int(n), backupPath, nil
}
