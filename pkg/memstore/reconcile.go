package memstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// PendingReconcileReport summarizes a background reconciliation pass.
type PendingReconcileReport struct {
	Scanned                   int `json:"scanned"`
	AppliedBookkeeping        int `json:"applied_bookkeeping"`
	Replayed                  int `json:"replayed"`
	Blocked                   int `json:"blocked"`
	SkippedUnapproved         int `json:"skipped_unapproved"`
	OriginRetractionsReplayed int `json:"origin_retractions_replayed,omitempty"`
}

type pendingScope struct {
	Actor            string `json:"actor"`
	ExpectedRevision int64  `json:"expected_revision"`
}

// ReconcilePendingIntents finishes approved forget intents that were accepted
// by the independent ledger but did not complete their main-database phase.
//
// Safety rules:
//   - a main operation with the same request_id proves the main phase committed:
//     only MarkApplied is retried;
//   - otherwise the intent must carry a trusted actor and expected_revision;
//     missing approval metadata is reported and left pending;
//   - a changed target revision blocks the intent instead of deleting new data.
func (s *Store) ReconcilePendingIntents(ctx context.Context, dryRun bool) (PendingReconcileReport, error) {
	report := PendingReconcileReport{}
	if err := s.checkReady(); err != nil {
		return report, err
	}
	if s.ledger == nil {
		return report, fmt.Errorf("memstore: forget ledger unavailable")
	}
	intents, err := s.ledger.Pending(ctx)
	if err != nil {
		return report, err
	}
	for _, intent := range intents {
		report.Scanned++
		var opID int64
		err := s.db.QueryRowContext(ctx,
			`SELECT id FROM memory_operations
			 WHERE request_id=? AND operation IN ('forget','replay_forget')
			 ORDER BY id DESC LIMIT 1`, intent.RequestID).Scan(&opID)
		if err == nil {
			if !dryRun {
				if err := s.ledger.MarkApplied(ctx, intent.Seq, s.revision.Load()); err != nil {
					return report, err
				}
			}
			report.AppliedBookkeeping++
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return report, err
		}

		var scope pendingScope
		_ = json.Unmarshal([]byte(intent.ScopeJSON), &scope)
		if strings.TrimSpace(scope.Actor) == "" {
			// Legacy or unapproved pending intent: report only.
			report.SkippedUnapproved++
			continue
		}
		manifest, err := ParseManifest(intent.TargetManifest)
		if err != nil || len(manifest.EntryIDs) == 0 {
			if !dryRun {
				if err := s.ledger.MarkBlocked(
					ctx,
					intent.Seq,
					"pending intent has no replayable manifest",
				); err != nil {
					return report, fmt.Errorf("memstore: mark pending intent blocked: %w", err)
				}
			}
			report.Blocked++
			continue
		}
		domainID := strings.TrimSpace(intent.DomainID)
		if domainID == "" {
			domainID = DomainLegacyUnassigned
		}

		s.mu.Lock()
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			s.mu.Unlock()
			return report, err
		}

		clusters := map[string][]string{}
		for _, id := range manifest.EntryIDs {
			cRows, err := tx.QueryContext(ctx,
				`SELECT cluster_id FROM memory_cluster_members WHERE entry_id=? ORDER BY cluster_id`, id)
			if err != nil {
				_ = tx.Rollback()
				s.mu.Unlock()
				return report, err
			}
			var cs []string
			for cRows.Next() {
				var c string
				if err := cRows.Scan(&c); err != nil {
					_ = cRows.Close()
					_ = tx.Rollback()
					s.mu.Unlock()
					return report, err
				}
				cs = append(cs, c)
			}
			if err := cRows.Err(); err != nil {
				_ = cRows.Close()
				_ = tx.Rollback()
				s.mu.Unlock()
				return report, err
			}
			_ = cRows.Close()
			clusters[id] = cs
		}

		// Verify every target revision inside the locked transaction before touching anything.
		conflict := false
		for _, id := range manifest.EntryIDs {
			var revision int64
			var rowDomain string
			err := tx.QueryRowContext(ctx,
				`SELECT row_revision,domain_id FROM entries WHERE id=?`, id).
				Scan(&revision, &rowDomain)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				_ = tx.Rollback()
				s.mu.Unlock()
				return report, err
			}
			if rowDomain != domainID ||
				(scope.ExpectedRevision > 0 && revision != scope.ExpectedRevision) {
				conflict = true
				break
			}
		}
		if conflict {
			_ = tx.Rollback()
			s.mu.Unlock()
			if !dryRun {
				if err := s.ledger.MarkBlocked(ctx, intent.Seq, "target changed since approval"); err != nil {
					return report, fmt.Errorf("memstore: mark pending intent blocked: %w", err)
				}
			}
			report.Blocked++
			continue
		}
		if dryRun {
			_ = tx.Rollback()
			s.mu.Unlock()
			report.Replayed++
			continue
		}

		now := s.now()
		affected := 0
		for _, key := range manifest.RelationshipKeys {
			if _, err := tx.ExecContext(ctx,
				`DELETE FROM relationship_state WHERE key=?`, key); err != nil {
				_ = tx.Rollback()
				s.mu.Unlock()
				return report, err
			}
			if _, err := tx.ExecContext(ctx,
				`DELETE FROM relationship_state_history WHERE key=?`, key); err != nil {
				_ = tx.Rollback()
				s.mu.Unlock()
				return report, err
			}
		}
		for _, id := range manifest.EntryIDs {
			if err := s.redactSummariesForEntryTx(ctx, tx, id, clusters[id], now); err != nil {
				_ = tx.Rollback()
				s.mu.Unlock()
				return report, err
			}
			if _, err := tx.ExecContext(ctx,
				`DELETE FROM supersedes WHERE entry_id=? OR superseded_id=?`, id, id); err != nil {
				_ = tx.Rollback()
				s.mu.Unlock()
				return report, err
			}
			if _, err := tx.ExecContext(ctx,
				`DELETE FROM relationship_state WHERE source_event_id=?`, "entry:"+id); err != nil {
				_ = tx.Rollback()
				s.mu.Unlock()
				return report, err
			}
			if _, err := tx.ExecContext(ctx,
				`DELETE FROM relationship_state_history WHERE source_event_id=?`, "entry:"+id); err != nil {
				_ = tx.Rollback()
				s.mu.Unlock()
				return report, err
			}
			res, err := tx.ExecContext(ctx,
				`DELETE FROM entries WHERE id=? AND domain_id=?`, id, domainID)
			if err != nil {
				_ = tx.Rollback()
				s.mu.Unlock()
				return report, err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				affected += int(n)
			}
		}
		if affected > 0 {
			if err := s.logOperation(ctx, tx, OperationLog{
				Operation: "replay_forget", TargetEntryID: strings.Join(manifest.EntryIDs, ","),
				Reason: "approved pending intent reconciliation", AffectedCount: affected,
				CreatedAt: now, RequestID: intent.RequestID, ActorRef: scope.Actor,
				ReasonCode: "recovery",
			}); err != nil {
				_ = tx.Rollback()
				s.mu.Unlock()
				return report, err
			}
		}
		if err := enqueueCleanupJobTx(ctx, tx, intent.RequestID, MarshalManifest(manifest)); err != nil {
			_ = tx.Rollback()
			s.mu.Unlock()
			return report, err
		}
		if affected > 0 {
			if err := s.bumpRevision(ctx, tx); err != nil {
				_ = tx.Rollback()
				s.mu.Unlock()
				return report, err
			}
		}
		if err := tx.Commit(); err != nil {
			s.mu.Unlock()
			return report, err
		}
		s.mu.Unlock()

		if err := s.ledger.MarkApplied(ctx, intent.Seq, s.revision.Load()); err != nil {
			return report, err
		}
		report.Replayed++
	}
	replayedOrigins, err := s.reconcileOriginRetractions(ctx, dryRun)
	if err != nil {
		return report, err
	}
	report.OriginRetractionsReplayed = replayedOrigins
	return report, nil
}

// reconcileOriginRetractions replays durable origin_retractions from the
// independent ledger against memory.db so restoring an older database backup
// cannot resurrect a retracted source event.
func (s *Store) reconcileOriginRetractions(ctx context.Context, dryRun bool) (int, error) {
	if s.ledger == nil {
		return 0, nil
	}
	retractions, err := s.ledger.ListOriginRetractions(ctx, "")
	if err != nil {
		return 0, fmt.Errorf("memstore: list origin retractions for reconcile: %w", err)
	}
	replayed := 0
	for _, ret := range retractions {
		var available int
		err := s.db.QueryRowContext(
			ctx,
			`SELECT available FROM memory_origin_events WHERE event_id=?`,
			ret.EventID,
		).Scan(&available)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return replayed, fmt.Errorf("memstore: inspect origin event %q: %w", ret.EventID, err)
		}
		if available != 1 {
			if !dryRun && ret.Status != "applied" {
				if err := s.ledger.MarkOriginRetractionApplied(ctx, ret.EventID); err != nil {
					return replayed, fmt.Errorf("memstore: mark origin retraction applied: %w", err)
				}
			}
			continue
		}
		if dryRun {
			replayed++
			continue
		}
		s.mu.Lock()
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			s.mu.Unlock()
			return replayed, err
		}
		applied, err := s.markOriginUnavailableTx(ctx, tx, ret.EventID, s.now())
		if err != nil {
			_ = tx.Rollback()
			s.mu.Unlock()
			return replayed, fmt.Errorf("memstore: replay origin retraction %q: %w", ret.EventID, err)
		}
		if applied {
			if err := tx.Commit(); err != nil {
				s.mu.Unlock()
				return replayed, err
			}
		} else {
			_ = tx.Rollback()
		}
		s.mu.Unlock()
		if err := s.ledger.MarkOriginRetractionApplied(ctx, ret.EventID); err != nil {
			return replayed, fmt.Errorf("memstore: mark replayed origin retraction applied: %w", err)
		}
		if applied {
			replayed++
		}
	}
	return replayed, nil
}
