package memstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/logger"
)

// SourceLocator identifies one message that fed a forgotten memory. It stores
// locating hints and a versioned HMAC of the evidence text, never the text
// itself: the cleanup worker must be able to find the message without keeping
// a copy of the forgotten content.
type SourceLocator struct {
	SessionKey     string `json:"session_key,omitempty"`
	ConversationID string `json:"conversation_id,omitempty"`
	MessageID      *int64 `json:"message_id,omitempty"`
	OriginEventID  string `json:"origin_event_id,omitempty"`
	EvidenceHMAC   string `json:"evidence_hmac,omitempty"`
	KeyID          string `json:"key_id,omitempty"`
	RootType       string `json:"root_type,omitempty"`
	RootVersion    int    `json:"root_version,omitempty"`
}

// Cleanup receipt states are terminal only when the current backend state has
// been verified. "removed" means this attempt deleted at least one matching
// message; "verified_absent" means the target is absent now without claiming
// which earlier run removed it.
const (
	ReceiptPending        = "pending"
	ReceiptRunning        = "running"
	ReceiptRemoved        = "removed"
	ReceiptVerifiedAbsent = "verified_absent"
	ReceiptUnavailable    = "unavailable"
	ReceiptOutcomeUnknown = "outcome_unknown"
	ReceiptBlocked        = "blocked"
)

// LocatorReceipt is the per-backend result for one manifest locator.
type LocatorReceipt struct {
	Backend    string `json:"backend"`
	LocatorKey string `json:"locator_key"`
	State      string `json:"state"`
	ReasonCode string `json:"reason_code,omitempty"`
	Removed    int    `json:"removed,omitempty"`
}

// LocatorReceiptKey identifies a locator without storing source text or a
// reversible session locator in the receipt table.
func LocatorReceiptKey(loc SourceLocator) string {
	raw, _ := json.Marshal(struct {
		SessionKey     string `json:"session_key,omitempty"`
		ConversationID string `json:"conversation_id,omitempty"`
		MessageID      *int64 `json:"message_id,omitempty"`
		OriginEventID  string `json:"origin_event_id,omitempty"`
		EvidenceHMAC   string `json:"evidence_hmac,omitempty"`
		KeyID          string `json:"key_id,omitempty"`
		RootType       string `json:"root_type,omitempty"`
		RootVersion    int    `json:"root_version,omitempty"`
	}{
		SessionKey: loc.SessionKey, ConversationID: loc.ConversationID,
		MessageID: loc.MessageID, OriginEventID: loc.OriginEventID,
		EvidenceHMAC: loc.EvidenceHMAC, KeyID: loc.KeyID,
		RootType: loc.RootType, RootVersion: loc.RootVersion,
	})
	return ContentHash(Normalize(string(raw)))
}

// CleanupOutcome reports what a backend could and could not clean. Unavailable
// locators are reported as partial, never as success.
type CleanupOutcome struct {
	Backend           string           `json:"backend,omitempty"`
	Removed           int              `json:"removed"`
	AlreadyAbsent     int              `json:"already_absent"`
	Unavailable       int              `json:"unavailable"`
	OutcomeUnknown    int              `json:"outcome_unknown"`
	PersistenceErrors int              `json:"persistence_errors,omitempty"`
	Sessions          int              `json:"sessions"`
	Details           []string         `json:"details,omitempty"`
	Receipts          []LocatorReceipt `json:"receipts,omitempty"`
}

func (o *CleanupOutcome) notePersistenceFailure(jobID, action string, err error) {
	o.PersistenceErrors++
	o.Details = append(o.Details, fmt.Sprintf("job %s: cannot persist %s: %v", jobID, action, err))
	logger.WarnCF("memstore", "cleanup persistence failed", map[string]any{
		"job_id": jobID, "action": action, "error": err.Error(),
	})
}

// EvidenceRootV1 is the host-generated locator for one complete source unit.
// The digest is HMAC(Normalize(text)) using the forget-ledger key; no text is
// stored here.
type EvidenceRootV1 struct {
	V                int    `json:"v"`
	Algo             string `json:"algo"`
	KeyID            string `json:"key_id"`
	Type             string `json:"type"`
	Canonicalization string `json:"canonicalization"`
	Digest           string `json:"digest"`
}

func encodeEvidenceRoot(rootType, keyID, digest string) (string, error) {
	if strings.TrimSpace(rootType) == "" || keyID == "" || digest == "" {
		return "", fmt.Errorf("memstore: incomplete evidence root")
	}
	raw, err := json.Marshal(EvidenceRootV1{
		V: 1, Algo: "hmac-sha256", KeyID: keyID, Type: rootType,
		Canonicalization: "normalize-v1", Digest: digest,
	})
	return string(raw), err
}

func parseEvidenceRoot(raw string) (EvidenceRootV1, bool) {
	var root EvidenceRootV1
	if strings.TrimSpace(raw) == "" || json.Unmarshal([]byte(raw), &root) != nil {
		return root, false
	}
	if root.V != 1 || root.Algo != "hmac-sha256" || root.KeyID == "" ||
		root.Type == "" || root.Canonicalization != "normalize-v1" || root.Digest == "" {
		return root, false
	}
	return root, true
}

// SessionOwnership lets a multi-store cleaner skip sessions that another
// backend owns instead of falsely reporting them unavailable.
type SessionOwnership interface {
	OwnsSession(sessionKey string) bool
}

// MessageCleaner removes specific messages from a session/transcript backend.
// Implementations must return per-locator outcomes; silently claiming success
// is a contract violation.
type MessageCleaner interface {
	CleanLocators(ctx context.Context, locators []SourceLocator) (CleanupOutcome, error)
}

// originEventIDsLocked returns the distinct source events for one entry. It is
// stored in the ledger manifest so a restored database can rebuild cleanup
// targets without the deleted sources rows.
func (s *Store) originEventIDsLocked(ctx context.Context, entryID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT origin_event_id FROM sources
		 WHERE entry_id=? AND origin_event_id<>'' ORDER BY origin_event_id`, entryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// sourceLocatorsLocked collects locating hints for an entry's sources before
// the rows are deleted. The evidence digest uses the active ledger key.
func (s *Store) sourceLocatorsLocked(ctx context.Context, entryID string) ([]SourceLocator, error) {
	return s.querySourceLocatorsLocked(ctx, "entry_id", entryID)
}

func (s *Store) querySourceLocatorsLocked(ctx context.Context, whereColumn, value string) ([]SourceLocator, error) {
	var query string
	switch whereColumn {
	case "entry_id":
		query = `SELECT session_key,conversation_id,message_id,origin_event_id,evidence_text,
		                evidence_root,LENGTH(evidence_text)
		         FROM sources WHERE entry_id=?`
	case "origin_event_id":
		query = `SELECT session_key,conversation_id,message_id,origin_event_id,evidence_text,
		                evidence_root,LENGTH(evidence_text)
		         FROM sources WHERE origin_event_id=?`
	default:
		return nil, fmt.Errorf("memstore: unsupported source locator filter %q", whereColumn)
	}
	rows, err := s.db.QueryContext(ctx, query, value)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SourceLocator
	for rows.Next() {
		var loc SourceLocator
		var messageID *int64
		var evidence, rootRaw string
		var evidenceLen int
		if err := rows.Scan(&loc.SessionKey, &loc.ConversationID, &messageID,
			&loc.OriginEventID, &evidence, &rootRaw, &evidenceLen); err != nil {
			return nil, err
		}
		loc.MessageID = messageID
		if root, ok := parseEvidenceRoot(rootRaw); ok {
			loc.EvidenceHMAC = root.Digest
			loc.KeyID = root.KeyID
			loc.RootType = root.Type
			loc.RootVersion = root.V
		} else if s.ledger != nil && strings.TrimSpace(evidence) != "" && evidenceLen < 120 {
			// Legacy locator: only a provably complete (untruncated) evidence
			// string can be matched against a whole stored message field.
			digest, keyID, _ := s.ledger.Digest(evidence)
			loc.EvidenceHMAC = digest
			loc.KeyID = keyID
		}
		if loc.SessionKey == "" && loc.EvidenceHMAC == "" {
			continue // nothing locatable: do not invent a target
		}
		out = append(out, loc)
	}
	return out, rows.Err()
}

// enqueueCleanupJobTx records the cross-store cleanup obligation in the same
// transaction as the entry deletion, so a crash cannot lose it.
func enqueueCleanupJobTx(ctx context.Context, tx *sql.Tx, requestID, manifest string) error {
	now := nowMillis()
	_, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO memory_jobs
		 (job_id,job_kind,input_fingerprint,generation,policy_revision,state,attempts,
		  next_run_at,priority,payload,created_at,updated_at)
		 VALUES(?,?,?,0,0,'pending',0,?,0,?,?,?)`,
		"forget:"+requestID, "forget_cleanup", requestID, now, manifest, now, now)
	return err
}

// enqueueReplayCleanupJobTx creates a fresh execution projection for an
// explicit owner Replay. Unlike the normal outbox enqueue this must not be
// ignored just because an older job with the same request ID is already done:
// the owner may have restored a session copy after that job completed.
func enqueueReplayCleanupJobTx(ctx context.Context, tx *sql.Tx, requestID, manifest string) error {
	now := nowMillis()
	_, err := tx.ExecContext(ctx,
		`INSERT INTO memory_jobs
		 (job_id,job_kind,input_fingerprint,generation,policy_revision,state,attempts,
		  next_run_at,priority,payload,created_at,updated_at)
		 VALUES(?,?,?,0,0,'pending',0,?,0,?,?,?)`,
		"forget:"+requestID+":replay:"+randomUUID()[:8], "forget_cleanup",
		requestID, now, manifest, now, now)
	return err
}

func normalizeCleanupReceipts(locators []SourceLocator, produced []LocatorReceipt) []LocatorReceipt {
	byBackendKey := map[string]LocatorReceipt{}
	order := make([]string, 0, len(produced))
	primaryByKey := map[string]LocatorReceipt{}
	for _, receipt := range produced {
		if receipt.LocatorKey == "" || receipt.Backend == "" {
			continue
		}
		compositeKey := receipt.Backend + "|" + receipt.LocatorKey
		if existing, ok := byBackendKey[compositeKey]; ok {
			if receiptSeverity(receipt.State) > receiptSeverity(existing.State) {
				byBackendKey[compositeKey] = receipt
			}
		} else {
			byBackendKey[compositeKey] = receipt
			order = append(order, compositeKey)
		}
		if existing, ok := primaryByKey[receipt.LocatorKey]; ok {
			if receiptSeverity(receipt.State) > receiptSeverity(existing.State) {
				primaryByKey[receipt.LocatorKey] = receipt
			}
		} else {
			primaryByKey[receipt.LocatorKey] = receipt
		}
	}
	out := make([]LocatorReceipt, 0, len(order)+len(locators))
	seen := map[string]bool{}
	for _, loc := range locators {
		key := LocatorReceiptKey(loc)
		primaryBackend := cleanupBackendForLocator(loc)
		compositeKey := primaryBackend + "|" + key
		if receipt, ok := byBackendKey[compositeKey]; ok {
			out = append(out, receipt)
			seen[compositeKey] = true
			continue
		}
		if _, ok := primaryByKey[key]; !ok {
			out = append(out, LocatorReceipt{
				Backend: primaryBackend, LocatorKey: key,
				State: ReceiptUnavailable, ReasonCode: "no_backend_receipt",
			})
			continue
		}
	}
	for _, compositeKey := range order {
		if seen[compositeKey] {
			continue
		}
		out = append(out, byBackendKey[compositeKey])
	}
	return out
}

func cleanupBackendForLocator(loc SourceLocator) string {
	if strings.HasPrefix(loc.RootType, "seahorse.") {
		return "seahorse"
	}
	return "jsonl"
}

func receiptSeverity(state string) int {
	switch state {
	case ReceiptBlocked, ReceiptOutcomeUnknown, ReceiptUnavailable:
		return 3
	case ReceiptPending, ReceiptRunning:
		return 2
	case ReceiptRemoved, ReceiptVerifiedAbsent:
		return 1
	default:
		return 3
	}
}

func cleanupReceiptsIncomplete(receipts []LocatorReceipt) (unknown, unavailable int) {
	for _, receipt := range receipts {
		switch receipt.State {
		case ReceiptOutcomeUnknown:
			unknown++
		case ReceiptUnavailable, ReceiptBlocked, ReceiptPending, ReceiptRunning:
			unavailable++
		}
	}
	return unknown, unavailable
}

const cleanupLeaseDuration = 2 * time.Minute

// RunCleanupJobs consumes forget_cleanup jobs and hands the manifests to a
// backend cleaner. It is safe to call on every gateway start or from the
// `memory cleanup` CLI command.
func (s *Store) RunCleanupJobs(ctx context.Context, cleaner MessageCleaner, maxJobs int) (CleanupOutcome, error) {
	if err := s.checkReady(); err != nil {
		return CleanupOutcome{}, err
	}

	total := CleanupOutcome{}
	if cleaner == nil {
		return total, fmt.Errorf("memstore: cleanup needs a backend cleaner")
	}
	if maxJobs <= 0 || maxJobs > 100 {
		maxJobs = 20
	}
	for i := 0; i < maxJobs; i++ {
		job, err := s.LeaseJobKind(ctx, "cleanup", "forget_cleanup", 0)
		if err != nil {
			return total, err
		}
		if job == nil {
			break
		}
		if s.ledger == nil {
			total.Unavailable++
			total.Details = append(total.Details, fmt.Sprintf("job %s: forget ledger unavailable", job.JobID))
			if err := s.BlockJob(
				ctx,
				job.JobID,
				job.LeaseToken,
				"forget ledger unavailable; cleanup cannot persist receipts",
			); err != nil {
				total.notePersistenceFailure(job.JobID, "block job", err)
			}
			continue
		}
		requestID := strings.TrimSpace(job.InputFingerprint)
		if requestID == "" {
			requestID = strings.TrimPrefix(job.JobID, "forget:")
		}
		intent, err := s.ledger.IntentByRequestID(ctx, requestID)
		if err != nil {
			total.Unavailable++
			total.Details = append(total.Details, fmt.Sprintf("job %s: receipt lookup failed: %v", job.JobID, err))
			if err := s.FailJob(ctx, job.JobID, job.LeaseToken, "receipt lookup failed", 0, 5); err != nil {
				total.notePersistenceFailure(job.JobID, "fail job", err)
			}
			continue
		}
		if intent == nil {
			total.Unavailable++
			total.Details = append(total.Details, fmt.Sprintf("job %s: ledger intent missing", job.JobID))
			if err := s.BlockJob(
				ctx,
				job.JobID,
				job.LeaseToken,
				"ledger intent missing; cleanup cannot be attributed",
			); err != nil {
				total.notePersistenceFailure(job.JobID, "block job", err)
			}
			continue
		}
		manifest, err := ParseManifest(job.Payload)
		if err != nil {
			total.Unavailable++
			total.Details = append(total.Details,
				fmt.Sprintf("job %s: invalid manifest: %v", job.JobID, err))
			if err := s.BlockJob(ctx, job.JobID, job.LeaseToken, "invalid manifest: "+err.Error()); err != nil {
				total.notePersistenceFailure(job.JobID, "block job", err)
			}
			continue
		}
		if len(manifest.Locators) == 0 {
			// Nothing locatable was recorded: the job must stay visible for a
			// human instead of claiming that every copy was removed.
			total.Unavailable++
			total.Details = append(total.Details,
				fmt.Sprintf("job %s: no locator recorded (partial)", job.JobID))
			if err := s.BlockJob(
				ctx,
				job.JobID,
				job.LeaseToken,
				"no locator recorded; cleanup is partial",
			); err != nil {
				total.notePersistenceFailure(job.JobID, "block job", err)
			}
			continue
		}
		running := make([]LocatorReceipt, 0, len(manifest.Locators))
		for _, loc := range manifest.Locators {
			running = append(running, LocatorReceipt{
				Backend: cleanupBackendForLocator(loc), LocatorKey: LocatorReceiptKey(loc),
				State: ReceiptRunning, ReasonCode: "cleanup_started",
			})
		}
		if err := s.ledger.SaveReceipts(ctx, *intent, running, job.Attempts); err != nil {
			total.Unavailable += len(manifest.Locators)
			total.Details = append(total.Details, fmt.Sprintf("job %s: cannot persist running receipts", job.JobID))
			if err := s.FailJob(ctx, job.JobID, job.LeaseToken, "cannot persist cleanup receipts", 0, 5); err != nil {
				total.notePersistenceFailure(job.JobID, "fail job", err)
			}
			continue
		}
		cleanCtx, cleanCancel := context.WithCancel(ctx)
		leaseStop := make(chan struct{})
		leaseDone := make(chan struct{})
		var leaseErrs []error
		go func() {
			defer close(leaseDone)
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-cleanCtx.Done():
					return
				case <-leaseStop:
					return
				case <-ticker.C:
					if err := s.RenewJobLease(ctx, job.JobID, job.LeaseToken, cleanupLeaseDuration); err != nil {
						if errors.Is(err, ErrJobLeaseLost) {
							cleanCancel()
							return
						}
						leaseErrs = append(leaseErrs, err)
					}
				}
			}
		}()
		outcome, err := cleaner.CleanLocators(cleanCtx, manifest.Locators)
		close(leaseStop)
		<-leaseDone
		cleanCancel()
		for _, leaseErr := range leaseErrs {
			total.notePersistenceFailure(job.JobID, "renew job lease", leaseErr)
		}
		if err != nil {
			total.Unavailable += len(manifest.Locators)
			total.Details = append(total.Details,
				fmt.Sprintf("job %s: backend error: %v", job.JobID, err))
			failed := make([]LocatorReceipt, 0, len(manifest.Locators))
			for _, loc := range manifest.Locators {
				failed = append(failed, LocatorReceipt{
					Backend: cleanupBackendForLocator(loc), LocatorKey: LocatorReceiptKey(loc),
					State: ReceiptUnavailable, ReasonCode: "backend_error",
				})
			}
			if saveErr := s.ledger.SaveReceipts(ctx, *intent, failed, job.Attempts); saveErr != nil {
				total.notePersistenceFailure(job.JobID, "save receipts", saveErr)
			}
			if failErr := s.FailJob(ctx, job.JobID, job.LeaseToken, err.Error(), 0, 5); failErr != nil {
				total.notePersistenceFailure(job.JobID, "fail job", failErr)
			}
			continue
		}

		receipts := normalizeCleanupReceipts(manifest.Locators, outcome.Receipts)
		missing := 0
		for _, r := range receipts {
			if r.State == ReceiptUnavailable && r.ReasonCode == "no_backend_receipt" {
				missing++
			}
		}
		total.Removed += outcome.Removed
		total.AlreadyAbsent += outcome.AlreadyAbsent
		total.Unavailable += outcome.Unavailable + missing
		total.OutcomeUnknown += outcome.OutcomeUnknown
		total.Sessions += outcome.Sessions
		total.Details = append(total.Details, outcome.Details...)
		total.Receipts = append(total.Receipts, receipts...)
		if missing > 0 {
			total.Details = append(total.Details,
				fmt.Sprintf("job %s: %d locator(s) had no backend receipt", job.JobID, missing))
		}
		if err := s.ledger.SaveReceipts(ctx, *intent, receipts, job.Attempts); err != nil {
			total.Unavailable += len(manifest.Locators)
			total.Details = append(total.Details,
				fmt.Sprintf("job %s: cannot persist final receipts", job.JobID))
			if failErr := s.FailJob(
				ctx,
				job.JobID,
				job.LeaseToken,
				"cannot persist cleanup receipts",
				0,
				5,
			); failErr != nil {
				total.notePersistenceFailure(job.JobID, "fail job", failErr)
			}
			continue
		}
		unknown, unavailable := cleanupReceiptsIncomplete(receipts)
		if unknown > 0 {
			reason := fmt.Sprintf("%d locator(s) have an indeterminate backend outcome", unknown)
			total.Details = append(total.Details, fmt.Sprintf("job %s: %s", job.JobID, reason))
			if err := s.BlockJob(ctx, job.JobID, job.LeaseToken, reason); err != nil {
				total.notePersistenceFailure(job.JobID, "block job", err)
			}
			continue
		}
		if unavailable > 0 {
			reason := fmt.Sprintf("%d locator(s) unverifiable; cleanup is partial", unavailable)
			total.Details = append(total.Details,
				fmt.Sprintf("job %s: %s", job.JobID, reason))
			if err := s.BlockJob(ctx, job.JobID, job.LeaseToken, reason); err != nil {
				total.notePersistenceFailure(job.JobID, "block job", err)
			}
			continue
		}
		if err := s.CompleteJob(ctx, job.JobID, job.LeaseToken); err != nil {
			return total, err
		}
	}
	return total, nil
}

// ForgetManifestLocators returns the locators of one journal intent, for
// audit output.
func ParseLocators(raw string) ([]SourceLocator, error) {
	manifest, err := ParseManifest(raw)
	if err != nil {
		return nil, err
	}
	return manifest.Locators, nil
}

// MarshalLocators is a test/debug helper.
func MarshalLocators(locators []SourceLocator) string {
	raw, _ := json.Marshal(locators)
	return string(raw)
}
