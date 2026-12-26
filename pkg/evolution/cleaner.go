package evolution

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/sipeed/picoclaw/pkg/memstore"
	"github.com/sipeed/picoclaw/pkg/resourcelock"
)

// LocatorCleaner removes forgotten conversation evidence from task-records.jsonl
// under the evolution store's cross-process resource lock.
type LocatorCleaner struct {
	paths     Paths
	store     *Store
	digest    func(string) string
	keyDigest func(keyID, text string) (string, bool)
}

// NewLocatorCleaner constructs a memstore.MessageCleaner targeting the
// workspace's evolution task-records.jsonl store.
func NewLocatorCleaner(workspace string, digestFn func(string) string) *LocatorCleaner {
	paths := NewPaths(workspace, "")
	return &LocatorCleaner{
		paths:  paths,
		store:  NewStore(paths),
		digest: digestFn,
	}
}

// SetKeyDigestFunc enables multi-key HMAC resolution for rotated ledger keys.
func (c *LocatorCleaner) SetKeyDigestFunc(fn func(keyID, text string) (string, bool)) {
	if c == nil {
		return
	}
	c.keyDigest = fn
}

// CleanLocators deletes task records whose SessionKey and content HMAC match
// any locator. Missing task-records.jsonl is reported as verified_absent.
func (c *LocatorCleaner) CleanLocators(
	ctx context.Context,
	locators []memstore.SourceLocator,
) (memstore.CleanupOutcome, error) {
	outcome := memstore.CleanupOutcome{Backend: "evolution"}
	if c == nil || len(locators) == 0 {
		return outcome, nil
	}

	if _, err := os.Stat(c.paths.TaskRecords); errors.Is(err, os.ErrNotExist) {
		for _, loc := range locators {
			outcome.AlreadyAbsent++
			outcome.Receipts = append(outcome.Receipts, memstore.LocatorReceipt{
				Backend:    "evolution",
				LocatorKey: memstore.LocatorReceiptKey(loc),
				State:      memstore.ReceiptVerifiedAbsent,
				ReasonCode: "evolution_store_absent",
			})
		}
		return outcome, nil
	} else if err != nil {
		return outcome, err
	}

	unlock, err := lockStoreFileWithContext(ctx, c.paths.TaskRecords, resourcelock.Exclusive)
	if err != nil {
		return outcome, err
	}
	defer unlock()

	records, err := c.store.loadRecordsFromPathLocked(c.paths.TaskRecords)
	if err != nil {
		return outcome, err
	}

	deleted := make([]bool, len(records))
	changed := false

	for _, loc := range locators {
		key := memstore.LocatorReceiptKey(loc)
		hmac := strings.TrimSpace(loc.EvidenceHMAC)
		if hmac == "" {
			outcome.Unavailable++
			outcome.Receipts = append(outcome.Receipts, memstore.LocatorReceipt{
				Backend:    "evolution",
				LocatorKey: key,
				State:      memstore.ReceiptUnavailable,
				ReasonCode: "missing_evidence_hmac",
			})
			continue
		}
		if c.digest == nil && c.keyDigest == nil {
			outcome.Unavailable++
			outcome.Receipts = append(outcome.Receipts, memstore.LocatorReceipt{
				Backend:    "evolution",
				LocatorKey: key,
				State:      memstore.ReceiptUnavailable,
				ReasonCode: "digest_unavailable",
			})
			continue
		}

		matched := 0
		for i, rec := range records {
			if deleted[i] {
				continue
			}
			if loc.SessionKey != "" && rec.SessionKey != loc.SessionKey {
				continue
			}
			if c.recordMatchesEvidence(rec, loc, hmac) {
				deleted[i] = true
				matched++
				changed = true
			}
		}

		if matched > 0 {
			outcome.Removed += matched
			outcome.Receipts = append(outcome.Receipts, memstore.LocatorReceipt{
				Backend:    "evolution",
				LocatorKey: key,
				State:      memstore.ReceiptRemoved,
				Removed:    matched,
			})
		} else {
			outcome.AlreadyAbsent++
			outcome.Receipts = append(outcome.Receipts, memstore.LocatorReceipt{
				Backend:    "evolution",
				LocatorKey: key,
				State:      memstore.ReceiptVerifiedAbsent,
				ReasonCode: "not_found",
			})
		}
	}

	if !changed {
		return outcome, nil
	}

	remaining := make([]LearningRecord, 0, len(records))
	for i, rec := range records {
		if !deleted[i] {
			remaining = append(remaining, rec)
		}
	}
	if err := c.store.saveJSONLRecordsLocked(c.paths.TaskRecords, remaining); err != nil {
		return outcome, err
	}
	return outcome, nil
}

func (c *LocatorCleaner) recordMatchesEvidence(
	rec LearningRecord,
	loc memstore.SourceLocator,
	targetHMAC string,
) bool {
	for _, field := range []string{rec.UserGoal, rec.FinalOutput, rec.Summary} {
		if strings.TrimSpace(field) == "" {
			continue
		}
		var (
			digest string
			ok     bool
		)
		if loc.KeyID != "" && c.keyDigest != nil {
			digest, ok = c.keyDigest(loc.KeyID, field)
		} else if c.digest != nil {
			digest, ok = c.digest(field), true
		}
		if ok && digest == targetHMAC {
			return true
		}
	}
	return false
}
