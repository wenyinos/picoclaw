package providers

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/fileutil"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	defaultFailureWindow = 24 * time.Hour
)

// CooldownTracker manages per-provider cooldown state for the fallback chain.
// Thread-safe via sync.RWMutex. Billing cooldown entries are persisted when a
// store path is configured via NewCooldownTrackerWithStore.
type CooldownTracker struct {
	mu            sync.RWMutex
	entries       map[string]*cooldownEntry
	failureWindow time.Duration
	nowFunc       func() time.Time // for testing
	storePath     string
}

type cooldownEntry struct {
	ErrorCount     int                    `json:"error_count"`
	FailureCounts  map[FailoverReason]int `json:"failure_counts,omitempty"`
	CooldownEnd    time.Time              `json:"cooldown_end,omitempty"`    // standard cooldown expiry
	DisabledUntil  time.Time              `json:"disabled_until,omitempty"`  // billing-specific disable expiry
	DisabledReason FailoverReason         `json:"disabled_reason,omitempty"` // reason for disable (billing)
	LastFailure    time.Time              `json:"last_failure,omitempty"`
}

// NewCooldownTracker creates a tracker with default 24h failure window.
func NewCooldownTracker() *CooldownTracker {
	return &CooldownTracker{
		entries:       make(map[string]*cooldownEntry),
		failureWindow: defaultFailureWindow,
		nowFunc:       time.Now,
	}
}

// NewCooldownTrackerWithStore creates a tracker that persists unexpired billing
// cooldown entries to path. Corrupted or unreadable store files are logged and
// ignored so startup is never blocked.
func NewCooldownTrackerWithStore(path string) *CooldownTracker {
	ct := NewCooldownTracker()
	ct.storePath = strings.TrimSpace(path)
	if ct.storePath != "" {
		ct.loadFromStore()
	}
	return ct
}

func (ct *CooldownTracker) loadFromStore() {
	data, err := os.ReadFile(ct.storePath)
	if err != nil {
		if !os.IsNotExist(err) {
			logger.WarnCF("providers", "Failed to read cooldown store", map[string]any{
				"path":  ct.storePath,
				"error": err.Error(),
			})
		}
		return
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return
	}

	var stored map[string]*cooldownEntry
	if err := json.Unmarshal(data, &stored); err != nil {
		logger.WarnCF("providers", "Failed to parse cooldown store; starting empty", map[string]any{
			"path":  ct.storePath,
			"error": err.Error(),
		})
		return
	}

	now := ct.nowFunc()
	ct.mu.Lock()
	defer ct.mu.Unlock()
	for key, entry := range stored {
		if entry == nil || entry.DisabledReason != FailoverBilling {
			continue
		}
		if entry.DisabledUntil.IsZero() || !now.Before(entry.DisabledUntil) {
			continue
		}
		if entry.FailureCounts == nil {
			entry.FailureCounts = make(map[FailoverReason]int)
		}
		ct.entries[key] = entry
	}
}

// snapshotBillingEntriesLocked returns a JSON-ready snapshot of unexpired
// billing cooldown entries. Caller must hold ct.mu (read or write).
func (ct *CooldownTracker) snapshotBillingEntriesLocked(now time.Time) map[string]cooldownEntry {
	out := make(map[string]cooldownEntry)
	for key, entry := range ct.entries {
		if entry == nil || entry.DisabledReason != FailoverBilling {
			continue
		}
		if entry.DisabledUntil.IsZero() || !now.Before(entry.DisabledUntil) {
			continue
		}
		counts := make(map[FailoverReason]int, len(entry.FailureCounts))
		for k, v := range entry.FailureCounts {
			counts[k] = v
		}
		out[key] = cooldownEntry{
			ErrorCount:     entry.ErrorCount,
			FailureCounts:  counts,
			CooldownEnd:    entry.CooldownEnd,
			DisabledUntil:  entry.DisabledUntil,
			DisabledReason: entry.DisabledReason,
			LastFailure:    entry.LastFailure,
		}
	}
	return out
}

func (ct *CooldownTracker) persistSnapshot(snapshot map[string]cooldownEntry) {
	if ct.storePath == "" {
		return
	}
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		logger.WarnCF("providers", "Failed to marshal cooldown store", map[string]any{
			"path":  ct.storePath,
			"error": err.Error(),
		})
		return
	}
	if err := fileutil.WriteFileAtomic(ct.storePath, data, 0o600); err != nil {
		logger.WarnCF("providers", "Failed to persist cooldown store", map[string]any{
			"path":  ct.storePath,
			"error": err.Error(),
		})
	}
}

// MarkFailure records a failure for a provider and sets appropriate cooldown.
// Resets error counts if last failure was more than failureWindow ago.
func (ct *CooldownTracker) MarkFailure(provider string, reason FailoverReason) {
	var snapshot map[string]cooldownEntry
	shouldPersist := false

	ct.mu.Lock()
	now := ct.nowFunc()
	entry := ct.getOrCreate(provider)

	// 24h failure window reset: if no failure in failureWindow, reset counters.
	if !entry.LastFailure.IsZero() && now.Sub(entry.LastFailure) > ct.failureWindow {
		entry.ErrorCount = 0
		entry.FailureCounts = make(map[FailoverReason]int)
	}

	entry.ErrorCount++
	entry.FailureCounts[reason]++
	entry.LastFailure = now

	if reason == FailoverBilling {
		billingCount := entry.FailureCounts[FailoverBilling]
		entry.DisabledUntil = now.Add(calculateBillingCooldown(billingCount))
		entry.DisabledReason = FailoverBilling
		if ct.storePath != "" {
			snapshot = ct.snapshotBillingEntriesLocked(now)
			shouldPersist = true
		}
	} else {
		entry.CooldownEnd = now.Add(calculateStandardCooldown(entry.ErrorCount))
	}
	ct.mu.Unlock()

	if shouldPersist {
		ct.persistSnapshot(snapshot)
	}
}

// MarkSuccess resets all counters and cooldowns for a provider.
func (ct *CooldownTracker) MarkSuccess(provider string) {
	var snapshot map[string]cooldownEntry
	shouldPersist := false

	ct.mu.Lock()
	entry := ct.entries[provider]
	if entry == nil {
		ct.mu.Unlock()
		return
	}

	hadBilling := entry.DisabledReason == FailoverBilling && !entry.DisabledUntil.IsZero()
	entry.ErrorCount = 0
	entry.FailureCounts = make(map[FailoverReason]int)
	entry.CooldownEnd = time.Time{}
	entry.DisabledUntil = time.Time{}
	entry.DisabledReason = ""
	if hadBilling && ct.storePath != "" {
		snapshot = ct.snapshotBillingEntriesLocked(ct.nowFunc())
		shouldPersist = true
	}
	ct.mu.Unlock()

	if shouldPersist {
		ct.persistSnapshot(snapshot)
	}
}

// IsAvailable returns true if the provider is not in cooldown or disabled.
func (ct *CooldownTracker) IsAvailable(provider string) bool {
	ct.mu.RLock()
	defer ct.mu.RUnlock()

	entry := ct.entries[provider]
	if entry == nil {
		return true
	}

	now := ct.nowFunc()

	// Billing disable takes precedence (longer cooldown).
	if !entry.DisabledUntil.IsZero() && now.Before(entry.DisabledUntil) {
		return false
	}

	// Standard cooldown.
	if !entry.CooldownEnd.IsZero() && now.Before(entry.CooldownEnd) {
		return false
	}

	return true
}

// CooldownRemaining returns how long until the provider becomes available.
// Returns 0 if already available.
func (ct *CooldownTracker) CooldownRemaining(provider string) time.Duration {
	ct.mu.RLock()
	defer ct.mu.RUnlock()

	entry := ct.entries[provider]
	if entry == nil {
		return 0
	}

	now := ct.nowFunc()
	var remaining time.Duration

	if !entry.DisabledUntil.IsZero() && now.Before(entry.DisabledUntil) {
		d := entry.DisabledUntil.Sub(now)
		if d > remaining {
			remaining = d
		}
	}

	if !entry.CooldownEnd.IsZero() && now.Before(entry.CooldownEnd) {
		d := entry.CooldownEnd.Sub(now)
		if d > remaining {
			remaining = d
		}
	}

	return remaining
}

// ErrorCount returns the current error count for a provider.
func (ct *CooldownTracker) ErrorCount(provider string) int {
	ct.mu.RLock()
	defer ct.mu.RUnlock()

	entry := ct.entries[provider]
	if entry == nil {
		return 0
	}
	return entry.ErrorCount
}

// FailureCount returns the failure count for a specific reason.
func (ct *CooldownTracker) FailureCount(provider string, reason FailoverReason) int {
	ct.mu.RLock()
	defer ct.mu.RUnlock()

	entry := ct.entries[provider]
	if entry == nil {
		return 0
	}
	return entry.FailureCounts[reason]
}

func (ct *CooldownTracker) getOrCreate(provider string) *cooldownEntry {
	entry := ct.entries[provider]
	if entry == nil {
		entry = &cooldownEntry{
			FailureCounts: make(map[FailoverReason]int),
		}
		ct.entries[provider] = entry
	}
	return entry
}

// calculateStandardCooldown computes standard exponential backoff.
// Formula from OpenClaw: min(1h, 1min * 5^min(n-1, 3))
//
//	1 error  → 1 min
//	2 errors → 5 min
//	3 errors → 25 min
//	4+ errors → 1 hour (cap)
func calculateStandardCooldown(errorCount int) time.Duration {
	n := max(1, errorCount)
	exp := min(n-1, 3)
	ms := 60_000 * int(math.Pow(5, float64(exp)))
	ms = min(3_600_000, ms) // cap at 1 hour
	return time.Duration(ms) * time.Millisecond
}

// calculateBillingCooldown computes billing-specific exponential backoff.
// Formula from OpenClaw: min(24h, 5h * 2^min(n-1, 10))
//
//	1 error  → 5 hours
//	2 errors → 10 hours
//	3 errors → 20 hours
//	4+ errors → 24 hours (cap)
func calculateBillingCooldown(billingErrorCount int) time.Duration {
	const baseMs = 5 * 60 * 60 * 1000 // 5 hours
	const maxMs = 24 * 60 * 60 * 1000 // 24 hours

	n := max(1, billingErrorCount)
	exp := min(n-1, 10)
	raw := float64(baseMs) * math.Pow(2, float64(exp))
	ms := int(math.Min(float64(maxMs), raw))
	return time.Duration(ms) * time.Millisecond
}
