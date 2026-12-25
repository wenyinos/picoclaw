package channels

import (
	"strings"
	"sync"
	"time"
)

const (
	defaultApprovalRequesterTTL = 15 * time.Minute
	maxApprovalRequesterEntries = 1024
)

type approvalRequesterEntry struct {
	requesterID string
	expiresAt   time.Time
	seq         uint64
}

// ApprovalRequesterStore maps approval IDs to the sole user allowed to resolve
// each request. The zero value is ready for concurrent use.
type ApprovalRequesterStore struct {
	mu      sync.Mutex
	entries map[string]approvalRequesterEntry
	seq     uint64
	now     func() time.Time
}

// Store records requesterID for approvalID with ttl (defaulting to 15m when
// ttl <= 0). Expired entries are pruned first, and the earliest-expiring (or
// earliest-inserted on ties) entry is evicted when the store reaches capacity.
func (s *ApprovalRequesterStore) Store(approvalID, requesterID string, ttl time.Duration) {
	if s == nil {
		return
	}
	approvalID = strings.TrimSpace(approvalID)
	requesterID = strings.TrimSpace(requesterID)
	if approvalID == "" || requesterID == "" {
		return
	}
	if ttl <= 0 {
		ttl = defaultApprovalRequesterTTL
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.entries == nil {
		s.entries = make(map[string]approvalRequesterEntry)
	}
	now := s.nowTimeLocked()
	s.purgeExpiredLocked(now)

	if _, exists := s.entries[approvalID]; !exists && len(s.entries) >= maxApprovalRequesterEntries {
		s.evictEarliestLocked()
	}
	s.seq++
	s.entries[approvalID] = approvalRequesterEntry{
		requesterID: requesterID,
		expiresAt:   now.Add(ttl),
		seq:         s.seq,
	}
}

// Match reports whether approvalID exists, is unexpired, and belongs to userID
// without removing the entry.
func (s *ApprovalRequesterStore) Match(approvalID, userID string) bool {
	if s == nil {
		return false
	}
	approvalID = strings.TrimSpace(approvalID)
	userID = strings.TrimSpace(userID)
	if approvalID == "" || userID == "" {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.entries[approvalID]
	if !ok {
		return false
	}
	if !entry.expiresAt.After(s.nowTimeLocked()) {
		delete(s.entries, approvalID)
		return false
	}
	return entry.requesterID == userID
}

// Consume atomically verifies that approvalID is unexpired and belongs to
// userID, deleting the entry only on a successful match.
func (s *ApprovalRequesterStore) Consume(approvalID, userID string) bool {
	if s == nil {
		return false
	}
	approvalID = strings.TrimSpace(approvalID)
	userID = strings.TrimSpace(userID)
	if approvalID == "" || userID == "" {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.entries[approvalID]
	if !ok {
		return false
	}
	if !entry.expiresAt.After(s.nowTimeLocked()) {
		delete(s.entries, approvalID)
		return false
	}
	if entry.requesterID != userID {
		return false
	}
	delete(s.entries, approvalID)
	return true
}

// Delete removes approvalID if present.
func (s *ApprovalRequesterStore) Delete(approvalID string) {
	if s == nil {
		return
	}
	approvalID = strings.TrimSpace(approvalID)
	if approvalID == "" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.entries, approvalID)
}

// Clear removes all stored requester entries.
func (s *ApprovalRequesterStore) Clear() {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = nil
}

func (s *ApprovalRequesterStore) nowTimeLocked() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *ApprovalRequesterStore) purgeExpiredLocked(now time.Time) {
	for id, entry := range s.entries {
		if !entry.expiresAt.After(now) {
			delete(s.entries, id)
		}
	}
}

func (s *ApprovalRequesterStore) evictEarliestLocked() {
	var (
		victimID    string
		victimEntry approvalRequesterEntry
		found       bool
	)
	for id, entry := range s.entries {
		if !found ||
			entry.expiresAt.Before(victimEntry.expiresAt) ||
			(entry.expiresAt.Equal(victimEntry.expiresAt) && entry.seq < victimEntry.seq) {
			victimID = id
			victimEntry = entry
			found = true
		}
	}
	if found {
		delete(s.entries, victimID)
	}
}
