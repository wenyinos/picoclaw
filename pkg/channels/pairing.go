package channels

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/resourcelock"
)

const (
	pairingCodeLength           = 8
	pairingCodeAlphabet         = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	pairingDefaultTTL           = 15 * time.Minute
	pairingReplyCooldown        = 60 * time.Second
	pairingMaxPendingPerChannel = 64
	pairingLockTimeout          = 5 * time.Second
	pairingStateVersion         = 1
)

var (
	// ErrPairingCodeNotFound is returned when a pending pairing code is missing or expired.
	ErrPairingCodeNotFound = errors.New("pairing code not found or expired")
	// ErrPairingApprovedNotFound is returned when revoking an unknown approved sender.
	ErrPairingApprovedNotFound = errors.New("approved sender not found")
)

// PairingPending represents a waiting direct-message pairing request for one channel.
type PairingPending struct {
	Code        string    `json:"code"`
	Channel     string    `json:"channel"`
	CanonicalID string    `json:"canonical_id"`
	Platform    string    `json:"platform,omitempty"`
	PlatformID  string    `json:"platform_id,omitempty"`
	Username    string    `json:"username,omitempty"`
	DisplayName string    `json:"display_name,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	LastReplyAt time.Time `json:"last_reply_at"`
}

// PairingApproved represents an authorized direct-message sender added through pairing.
type PairingApproved struct {
	CanonicalID string    `json:"canonical_id"`
	Platform    string    `json:"platform,omitempty"`
	PlatformID  string    `json:"platform_id,omitempty"`
	Username    string    `json:"username,omitempty"`
	DisplayName string    `json:"display_name,omitempty"`
	ApprovedAt  time.Time `json:"approved_at"`
}

// PairingChannelSnapshot holds the active pending and approved lists for one channel.
type PairingChannelSnapshot struct {
	Pending  []PairingPending  `json:"pending"`
	Approved []PairingApproved `json:"approved"`
}

type pairingChannelState struct {
	Pending  []PairingPending  `json:"pending,omitempty"`
	Approved []PairingApproved `json:"approved,omitempty"`
}

type pairingFileState struct {
	Version  int                             `json:"version"`
	Channels map[string]*pairingChannelState `json:"channels"`
}

// PairingStore persists per-channel DM pairing codes and approved senders in
// PICOCLAW_HOME/state/pairing.json with cross-process locking and mtime-based reload.
type PairingStore struct {
	storePath     string
	lockDir       string
	ttl           time.Duration
	replyCooldown time.Duration
	maxPending    int
	nowFunc       func() time.Time

	mu          sync.Mutex
	cached      *pairingFileState
	lastModTime time.Time
	lastSize    int64
	hasStat     bool
}

// NewPairingStore creates a PairingStore rooted at homeDir (or config.GetHome()).
func NewPairingStore(homeDir string) *PairingStore {
	home := strings.TrimSpace(homeDir)
	if home == "" {
		home = config.GetHome()
	}
	return &PairingStore{
		storePath:     filepath.Join(home, "state", "pairing.json"),
		lockDir:       resourcelock.LockDir(home),
		ttl:           pairingDefaultTTL,
		replyCooldown: pairingReplyCooldown,
		maxPending:    pairingMaxPendingPerChannel,
		nowFunc:       time.Now,
	}
}

// Path returns the backing JSON file path.
func (s *PairingStore) Path() string {
	if s == nil {
		return ""
	}
	return s.storePath
}

// NormalizePairingCode trims whitespace/hyphens and uppercases a pairing code.
func NormalizePairingCode(code string) string {
	code = strings.TrimSpace(code)
	code = strings.ReplaceAll(code, "-", "")
	code = strings.ReplaceAll(code, " ", "")
	return strings.ToUpper(code)
}

func (s *PairingStore) now() time.Time {
	if s != nil && s.nowFunc != nil {
		return s.nowFunc().UTC()
	}
	return time.Now().UTC()
}

// IsApproved reports whether sender is approved for channelKey via pairing.
// It checks the backing file stat so approvals written by the dashboard process
// take effect in the running gateway without restart.
func (s *PairingStore) IsApproved(channelKey string, sender bus.SenderInfo) bool {
	if s == nil {
		return false
	}
	channelKey = strings.TrimSpace(channelKey)
	if channelKey == "" {
		return false
	}
	canonicalID := canonicalPairingID(sender)
	if canonicalID == "" {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.loadCachedLocked()
	if err != nil || state == nil {
		return false
	}
	chState := state.Channels[channelKey]
	if chState == nil {
		return false
	}
	for _, entry := range chState.Approved {
		if pairingEntryMatchesSender(entry, sender, canonicalID) {
			return true
		}
	}
	return false
}

// RequestPairing creates or reuses a pending pairing code for sender on channelKey.
// shouldReply is false if the sender is already approved or still within reply cooldown.
func (s *PairingStore) RequestPairing(
	channelKey string,
	sender bus.SenderInfo,
) (string, bool, error) {
	if s == nil {
		return "", false, errors.New("pairing store not configured")
	}
	channelKey = strings.TrimSpace(channelKey)
	if channelKey == "" {
		return "", false, errors.New("channel key is required")
	}
	canonicalID := canonicalPairingID(sender)
	if canonicalID == "" {
		return "", false, errors.New("sender identifier is required")
	}

	var code string
	var shouldReply bool
	err := s.updateLocked(func(state *pairingFileState, now time.Time) (bool, error) {
		chState := ensurePairingChannelState(state, channelKey)
		changed := pruneExpiredPending(chState, now)

		for _, entry := range chState.Approved {
			if pairingEntryMatchesSender(entry, sender, canonicalID) {
				return changed, nil
			}
		}

		for i := range chState.Pending {
			p := &chState.Pending[i]
			if !strings.EqualFold(p.CanonicalID, canonicalID) {
				continue
			}
			code = p.Code
			if u := strings.TrimSpace(sender.Username); u != "" && u != p.Username {
				p.Username = u
				changed = true
			}
			if d := strings.TrimSpace(sender.DisplayName); d != "" && d != p.DisplayName {
				p.DisplayName = d
				changed = true
			}
			if now.Sub(p.LastReplyAt) >= s.replyCooldown {
				p.LastReplyAt = now
				shouldReply = true
				changed = true
			}
			return changed, nil
		}

		newCode, genErr := generateUniquePairingCode(chState.Pending)
		if genErr != nil {
			return changed, genErr
		}
		if s.maxPending > 0 && len(chState.Pending) >= s.maxPending {
			evictOldestPending(chState, len(chState.Pending)-s.maxPending+1)
		}
		chState.Pending = append(chState.Pending, PairingPending{
			Code:        newCode,
			Channel:     channelKey,
			CanonicalID: canonicalID,
			Platform:    strings.TrimSpace(sender.Platform),
			PlatformID:  strings.TrimSpace(sender.PlatformID),
			Username:    strings.TrimSpace(sender.Username),
			DisplayName: strings.TrimSpace(sender.DisplayName),
			CreatedAt:   now,
			ExpiresAt:   now.Add(s.ttl),
			LastReplyAt: now,
		})
		code = newCode
		shouldReply = true
		return true, nil
	})
	if err != nil {
		return "", false, err
	}
	return code, shouldReply, nil
}

// Approve consumes a pending pairing code for channelKey and adds the sender to approved.
func (s *PairingStore) Approve(channelKey, code string) (*PairingApproved, error) {
	if s == nil {
		return nil, errors.New("pairing store not configured")
	}
	channelKey = strings.TrimSpace(channelKey)
	normalized := NormalizePairingCode(code)
	if channelKey == "" || normalized == "" {
		return nil, ErrPairingCodeNotFound
	}

	var approved *PairingApproved
	err := s.updateLocked(func(state *pairingFileState, now time.Time) (bool, error) {
		chState := state.Channels[channelKey]
		if chState == nil {
			return false, ErrPairingCodeNotFound
		}
		changed := pruneExpiredPending(chState, now)
		idx := -1
		for i := range chState.Pending {
			if NormalizePairingCode(chState.Pending[i].Code) == normalized {
				idx = i
				break
			}
		}
		if idx < 0 {
			return changed, ErrPairingCodeNotFound
		}

		p := chState.Pending[idx]
		chState.Pending = append(chState.Pending[:idx], chState.Pending[idx+1:]...)

		entry := PairingApproved{
			CanonicalID: p.CanonicalID,
			Platform:    p.Platform,
			PlatformID:  p.PlatformID,
			Username:    p.Username,
			DisplayName: p.DisplayName,
			ApprovedAt:  now,
		}
		replaced := false
		for i := range chState.Approved {
			if strings.EqualFold(chState.Approved[i].CanonicalID, p.CanonicalID) {
				chState.Approved[i] = entry
				replaced = true
				break
			}
		}
		if !replaced {
			chState.Approved = append(chState.Approved, entry)
		}
		copyEntry := entry
		approved = &copyEntry
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	return approved, nil
}

// Reject removes a pending pairing code for channelKey.
func (s *PairingStore) Reject(channelKey, code string) error {
	if s == nil {
		return errors.New("pairing store not configured")
	}
	channelKey = strings.TrimSpace(channelKey)
	normalized := NormalizePairingCode(code)
	if channelKey == "" || normalized == "" {
		return ErrPairingCodeNotFound
	}

	return s.updateLocked(func(state *pairingFileState, now time.Time) (bool, error) {
		chState := state.Channels[channelKey]
		if chState == nil {
			return false, ErrPairingCodeNotFound
		}
		changed := pruneExpiredPending(chState, now)
		idx := -1
		for i := range chState.Pending {
			if NormalizePairingCode(chState.Pending[i].Code) == normalized {
				idx = i
				break
			}
		}
		if idx < 0 {
			return changed, ErrPairingCodeNotFound
		}
		chState.Pending = append(chState.Pending[:idx], chState.Pending[idx+1:]...)
		return true, nil
	})
}

// Revoke removes an approved sender from channelKey by canonicalID or platformID.
func (s *PairingStore) Revoke(channelKey, canonicalID string) error {
	if s == nil {
		return errors.New("pairing store not configured")
	}
	channelKey = strings.TrimSpace(channelKey)
	target := strings.TrimSpace(canonicalID)
	if channelKey == "" || target == "" {
		return ErrPairingApprovedNotFound
	}

	return s.updateLocked(func(state *pairingFileState, now time.Time) (bool, error) {
		chState := state.Channels[channelKey]
		if chState == nil {
			return false, ErrPairingApprovedNotFound
		}
		changed := pruneExpiredPending(chState, now)
		idx := -1
		for i, entry := range chState.Approved {
			if strings.EqualFold(entry.CanonicalID, target) ||
				(entry.PlatformID != "" && entry.PlatformID == target) {
				idx = i
				break
			}
		}
		if idx < 0 {
			return changed, ErrPairingApprovedNotFound
		}
		chState.Approved = append(chState.Approved[:idx], chState.Approved[idx+1:]...)
		return true, nil
	})
}

// List returns non-expired pending requests and approved senders for channelKey.
func (s *PairingStore) List(channelKey string) (PairingChannelSnapshot, error) {
	snapshot := PairingChannelSnapshot{
		Pending:  []PairingPending{},
		Approved: []PairingApproved{},
	}
	if s == nil {
		return snapshot, nil
	}
	channelKey = strings.TrimSpace(channelKey)
	if channelKey == "" {
		return snapshot, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.loadCachedLocked()
	if err != nil {
		return snapshot, err
	}
	chState := state.Channels[channelKey]
	if chState == nil {
		return snapshot, nil
	}

	now := s.now()
	for _, p := range chState.Pending {
		if now.Before(p.ExpiresAt) {
			snapshot.Pending = append(snapshot.Pending, p)
		}
	}
	sort.Slice(snapshot.Pending, func(i, j int) bool {
		return snapshot.Pending[i].CreatedAt.After(snapshot.Pending[j].CreatedAt)
	})

	snapshot.Approved = append(snapshot.Approved, chState.Approved...)
	sort.Slice(snapshot.Approved, func(i, j int) bool {
		return snapshot.Approved[i].ApprovedAt.After(snapshot.Approved[j].ApprovedAt)
	})
	return snapshot, nil
}

func (s *PairingStore) updateLocked(fn func(state *pairingFileState, now time.Time) (bool, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	handle, err := resourcelock.Acquire(
		context.Background(),
		s.lockDir,
		pairingLockTimeout,
		resourcelock.ScopedPathSpec("pairing", s.storePath, resourcelock.Exclusive),
	)
	if err != nil {
		return fmt.Errorf("pairing: acquire lock: %w", err)
	}
	defer handle.Release()

	state, err := s.readFromDiskLocked()
	if err != nil {
		return err
	}
	changed, fnErr := fn(state, s.now())
	if changed {
		if saveErr := s.writeToDiskLocked(state); saveErr != nil {
			if fnErr != nil {
				return fnErr
			}
			return saveErr
		}
	} else {
		s.cached = state
	}
	return fnErr
}

func (s *PairingStore) loadCachedLocked() (*pairingFileState, error) {
	info, err := os.Stat(s.storePath)
	if err != nil {
		if os.IsNotExist(err) {
			empty := newEmptyPairingFileState()
			s.cached = empty
			s.hasStat = false
			return empty, nil
		}
		return nil, fmt.Errorf("pairing: stat state file: %w", err)
	}
	if s.cached != nil && s.hasStat &&
		info.ModTime().Equal(s.lastModTime) &&
		info.Size() == s.lastSize {
		return s.cached, nil
	}
	return s.readFromDiskLocked()
}

func (s *PairingStore) readFromDiskLocked() (*pairingFileState, error) {
	data, err := os.ReadFile(s.storePath)
	if err != nil {
		if os.IsNotExist(err) {
			empty := newEmptyPairingFileState()
			s.cached = empty
			s.hasStat = false
			return empty, nil
		}
		return nil, fmt.Errorf("pairing: read state file: %w", err)
	}
	state := newEmptyPairingFileState()
	if len(strings.TrimSpace(string(data))) > 0 {
		if err := json.Unmarshal(data, state); err != nil {
			return nil, fmt.Errorf("pairing: decode state file: %w", err)
		}
	}
	if state.Channels == nil {
		state.Channels = make(map[string]*pairingChannelState)
	}
	if state.Version == 0 {
		state.Version = pairingStateVersion
	}
	if info, statErr := os.Stat(s.storePath); statErr == nil {
		s.lastModTime = info.ModTime()
		s.lastSize = info.Size()
		s.hasStat = true
	}
	s.cached = state
	return state, nil
}

func (s *PairingStore) writeToDiskLocked(state *pairingFileState) error {
	dir := filepath.Dir(s.storePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("pairing: create state dir: %w", err)
	}
	if state.Version == 0 {
		state.Version = pairingStateVersion
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("pairing: encode state file: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".pairing-*.tmp")
	if err != nil {
		return fmt.Errorf("pairing: create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("pairing: write temp file: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("pairing: chmod temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("pairing: close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, s.storePath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("pairing: replace state file: %w", err)
	}
	if info, statErr := os.Stat(s.storePath); statErr == nil {
		s.lastModTime = info.ModTime()
		s.lastSize = info.Size()
		s.hasStat = true
	} else {
		s.hasStat = false
	}
	s.cached = state
	return nil
}

func newEmptyPairingFileState() *pairingFileState {
	return &pairingFileState{
		Version:  pairingStateVersion,
		Channels: make(map[string]*pairingChannelState),
	}
}

func ensurePairingChannelState(state *pairingFileState, channelKey string) *pairingChannelState {
	if state.Channels == nil {
		state.Channels = make(map[string]*pairingChannelState)
	}
	chState := state.Channels[channelKey]
	if chState == nil {
		chState = &pairingChannelState{}
		state.Channels[channelKey] = chState
	}
	return chState
}

func pruneExpiredPending(chState *pairingChannelState, now time.Time) bool {
	if chState == nil || len(chState.Pending) == 0 {
		return false
	}
	kept := chState.Pending[:0]
	removed := false
	for _, p := range chState.Pending {
		if now.Before(p.ExpiresAt) {
			kept = append(kept, p)
		} else {
			removed = true
		}
	}
	if removed {
		chState.Pending = kept
	}
	return removed
}

func evictOldestPending(chState *pairingChannelState, drop int) {
	if chState == nil || drop <= 0 || len(chState.Pending) == 0 {
		return
	}
	sort.Slice(chState.Pending, func(i, j int) bool {
		return chState.Pending[i].CreatedAt.Before(chState.Pending[j].CreatedAt)
	})
	if drop >= len(chState.Pending) {
		chState.Pending = nil
		return
	}
	chState.Pending = append([]PairingPending(nil), chState.Pending[drop:]...)
}

func generateUniquePairingCode(existing []PairingPending) (string, error) {
	used := make(map[string]struct{}, len(existing))
	for _, p := range existing {
		used[NormalizePairingCode(p.Code)] = struct{}{}
	}
	alphabetLen := big.NewInt(int64(len(pairingCodeAlphabet)))
	for attempt := 0; attempt < 32; attempt++ {
		var b strings.Builder
		b.Grow(pairingCodeLength)
		for i := 0; i < pairingCodeLength; i++ {
			n, err := rand.Int(rand.Reader, alphabetLen)
			if err != nil {
				return "", fmt.Errorf("pairing: generate code: %w", err)
			}
			b.WriteByte(pairingCodeAlphabet[n.Int64()])
		}
		code := b.String()
		if _, exists := used[code]; !exists {
			return code, nil
		}
	}
	return "", errors.New("pairing: failed to generate unique code")
}

func canonicalPairingID(sender bus.SenderInfo) string {
	if id := strings.TrimSpace(sender.CanonicalID); id != "" {
		return id
	}
	platform := strings.TrimSpace(sender.Platform)
	platformID := strings.TrimSpace(sender.PlatformID)
	if platform != "" && platformID != "" {
		return identity.BuildCanonicalID(platform, platformID)
	}
	return platformID
}

func pairingEntryMatchesSender(entry PairingApproved, sender bus.SenderInfo, canonicalID string) bool {
	if canonicalID != "" && strings.EqualFold(entry.CanonicalID, canonicalID) {
		return true
	}
	if entry.CanonicalID != "" && identity.MatchAllowed(sender, entry.CanonicalID) {
		return true
	}
	return false
}
