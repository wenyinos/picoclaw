package proactive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/resourcelock"
)

const registryVersion = 1

var (
	// ErrTargetNotFound is returned when a botId+targetId pair is absent.
	ErrTargetNotFound = errors.New("proactive: target not found")
	// ErrTargetExists is returned when create would duplicate the identity.
	ErrTargetExists = errors.New("proactive: target already exists")
	// ErrTargetLimit is returned when the registry reached MaxTargets.
	ErrTargetLimit = errors.New("proactive: target limit reached")
	// ErrInvalidTarget is wrapped by every target validation error.
	ErrInvalidTarget = errors.New("proactive: invalid target")
	// ErrUnsupportedRegistryVersion is returned for a newer registry file.
	ErrUnsupportedRegistryVersion = errors.New("proactive: unsupported targets file version")
)

type registryFile struct {
	Version    int      `json:"version"`
	Generation int64    `json:"generation,omitempty"`
	Targets    []Target `json:"targets"`
}

// Registry is a concurrency-safe JSON-backed target registry. Writes go to a
// temporary file in the same directory and are renamed into place with mode
// 0600. A damaged file is reported as an error and is never overwritten or
// truncated by a failed load.
type Registry struct {
	path       string
	maxTargets int

	mu         sync.RWMutex
	targets    []Target
	generation int64
}

func (r *Registry) fileLockDir() string {
	return filepath.Join(filepath.Dir(r.path), ".locks")
}

func (r *Registry) acquireWriteLock() (*resourcelock.Handle, error) {
	handle, err := resourcelock.Acquire(context.Background(), r.fileLockDir(), 3*time.Second,
		resourcelock.PathSpec(r.path, resourcelock.Exclusive))
	if err != nil {
		return nil, fmt.Errorf("proactive: lock targets file: %w", err)
	}
	return handle, nil
}

// NewRegistry loads path. A missing file yields an empty registry; an invalid
// file returns an error and leaves the file untouched.
func NewRegistry(path string, maxTargets int) (*Registry, error) {
	if maxTargets <= 0 {
		maxTargets = config.ProactiveDeliveryConfig{}.EffectiveMaxTargets()
	}
	r := &Registry{
		path:       path,
		maxTargets: maxTargets,
	}
	if err := r.Reload(); err != nil {
		return nil, err
	}
	return r, nil
}

// NewRegistryFromConfig resolves the configured path relative to workspace and
// loads the registry.
func NewRegistryFromConfig(cfg config.ProactiveDeliveryConfig, workspace string) (*Registry, error) {
	return NewRegistry(ResolveTargetsPath(cfg, workspace), cfg.EffectiveMaxTargets())
}

// Path returns the backing file path.
func (r *Registry) Path() string { return r.path }

// MaxTargets returns the configured cap.
func (r *Registry) MaxTargets() int { return r.maxTargets }

// Reload re-reads the backing file. On failure the in-memory state is kept.
func (r *Registry) Reload() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reloadLocked()
}

func (r *Registry) reloadLocked() error {
	loaded, generation, err := loadRegistryFile(r.path)
	if err != nil {
		return err
	}
	r.targets = loaded
	r.generation = generation
	return nil
}

// readSnapshotRLocked picks up externally committed updates (for example a
// target revocation from the dashboard) without mutating cached fields, so
// read methods can hold only a read lock. Corrupt files fall back to the last
// known in-memory state.
func (r *Registry) readSnapshotRLocked() ([]Target, int64) {
	loaded, generation, err := loadRegistryFile(r.path)
	if err != nil {
		return r.targets, r.generation
	}
	return loaded, generation
}

// Generation returns the persisted monotonic generation observed by the
// registry. Every successful mutation increments it.
func (r *Registry) Generation() int64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, generation := r.readSnapshotRLocked()
	return generation
}

// List returns a copy of all targets in stable insertion order.
func (r *Registry) List() []Target {
	r.mu.RLock()
	defer r.mu.RUnlock()
	targets, _ := r.readSnapshotRLocked()
	return cloneTargets(targets)
}

// ListByBot returns a copy of the targets belonging to botID.
func (r *Registry) ListByBot(botID string) []Target {
	botID = normalizeBotID(botID)
	r.mu.RLock()
	defer r.mu.RUnlock()
	targets, _ := r.readSnapshotRLocked()
	out := make([]Target, 0, len(targets))
	for _, t := range targets {
		if t.BotID == botID {
			out = append(out, t)
		}
	}
	return out
}

// HasBot reports whether at least one target belongs to botID.
func (r *Registry) HasBot(botID string) bool {
	botID = normalizeBotID(botID)
	r.mu.RLock()
	defer r.mu.RUnlock()
	targets, _ := r.readSnapshotRLocked()
	for _, t := range targets {
		if t.BotID == botID {
			return true
		}
	}
	return false
}

// Get returns the target for botID+targetID.
func (r *Registry) Get(botID, targetID string) (Target, bool) {
	botID = normalizeBotID(botID)
	targetID = normalizeTargetID(targetID)
	r.mu.RLock()
	defer r.mu.RUnlock()
	targets, _ := r.readSnapshotRLocked()
	idx := indexOfTargets(targets, botID, targetID)
	if idx < 0 {
		return Target{}, false
	}
	return targets[idx], true
}

// Create stores a new target. When TargetID is empty a fresh ID is generated.
// CreatedAt is always assigned by the registry. The file is re-read under a
// cross-process lock, modified and written before the in-memory state changes.
func (r *Registry) Create(t Target) (Target, error) {
	t = NormalizeTarget(t)
	if t.TargetID == "" {
		id, err := NewTargetID()
		if err != nil {
			return Target{}, err
		}
		t.TargetID = id
	}
	if err := ValidateTarget(t); err != nil {
		return Target{}, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	handle, err := r.acquireWriteLock()
	if err != nil {
		return Target{}, err
	}
	defer handle.Release()
	loaded, generation, err := loadRegistryFile(r.path)
	if err != nil {
		return Target{}, err
	}
	if indexOfTargets(loaded, t.BotID, t.TargetID) >= 0 {
		return Target{}, fmt.Errorf("%w: %s/%s", ErrTargetExists, t.BotID, t.TargetID)
	}
	if len(loaded) >= r.maxTargets {
		return Target{}, fmt.Errorf("%w: max %d", ErrTargetLimit, r.maxTargets)
	}
	t.CreatedAt = time.Now().UTC()
	next := make([]Target, len(loaded), len(loaded)+1)
	copy(next, loaded)
	next = append(next, t)
	generation++
	if err := r.saveLocked(next, generation); err != nil {
		return Target{}, err
	}
	r.targets = next
	r.generation = generation
	return t, nil
}

// Update replaces the mutable fields of an existing target. The TargetID and
// CreatedAt values cannot change; the lookup identity is BotID+TargetID.
func (r *Registry) Update(t Target) (Target, error) {
	t = NormalizeTarget(t)
	if t.TargetID == "" {
		return Target{}, fmt.Errorf("%w: target_id is required for update", ErrInvalidTarget)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	handle, err := r.acquireWriteLock()
	if err != nil {
		return Target{}, err
	}
	defer handle.Release()
	loaded, generation, err := loadRegistryFile(r.path)
	if err != nil {
		return Target{}, err
	}
	idx := indexOfTargets(loaded, t.BotID, t.TargetID)
	if idx < 0 {
		return Target{}, fmt.Errorf("%w: %s/%s", ErrTargetNotFound, t.BotID, t.TargetID)
	}
	if err := ValidateTarget(t); err != nil {
		return Target{}, err
	}
	existing := loaded[idx]
	t.CreatedAt = existing.CreatedAt
	next := make([]Target, len(loaded))
	copy(next, loaded)
	next[idx] = t
	generation++
	if err := r.saveLocked(next, generation); err != nil {
		return Target{}, err
	}
	r.targets = next
	r.generation = generation
	return t, nil
}

// Delete removes botID+targetID.
func (r *Registry) Delete(botID, targetID string) error {
	botID = normalizeBotID(botID)
	targetID = normalizeTargetID(targetID)

	r.mu.Lock()
	defer r.mu.Unlock()
	handle, err := r.acquireWriteLock()
	if err != nil {
		return err
	}
	defer handle.Release()
	loaded, generation, err := loadRegistryFile(r.path)
	if err != nil {
		return err
	}
	idx := indexOfTargets(loaded, botID, targetID)
	if idx < 0 {
		return fmt.Errorf("%w: %s/%s", ErrTargetNotFound, botID, targetID)
	}
	next := make([]Target, 0, len(loaded)-1)
	next = append(next, loaded[:idx]...)
	next = append(next, loaded[idx+1:]...)
	generation++
	if err := r.saveLocked(next, generation); err != nil {
		return err
	}
	r.targets = next
	r.generation = generation
	return nil
}

// Test validates a candidate target without persisting it.
func (r *Registry) Test(t Target) error {
	return ValidateTarget(t)
}

func indexOfTargets(targets []Target, botID, targetID string) int {
	for i, t := range targets {
		if t.BotID == botID && t.TargetID == targetID {
			return i
		}
	}
	return -1
}

func (r *Registry) saveLocked(targets []Target, generation int64) error {
	data, err := json.MarshalIndent(registryFile{
		Version: registryVersion, Generation: generation, Targets: targets,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("proactive: encode targets file: %w", err)
	}
	data = append(data, '\n')
	if err := writeFileAtomic(r.path, data, 0o600); err != nil {
		return fmt.Errorf("proactive: write targets file %q: %w", r.path, err)
	}
	return nil
}

func loadRegistryFile(path string) ([]Target, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, nil
		}
		return nil, 0, fmt.Errorf("proactive: open targets file %q: %w", path, err)
	}
	defer f.Close()

	data, err := io.ReadAll(f)
	if err != nil {
		return nil, 0, fmt.Errorf("proactive: read targets file %q: %w", path, err)
	}
	if len(data) == 0 {
		return nil, 0, fmt.Errorf("proactive: targets file %q is empty", path)
	}

	var file registryFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, 0, fmt.Errorf("proactive: parse targets file %q: %w", path, err)
	}
	if file.Version > registryVersion {
		return nil, 0, fmt.Errorf(
			"%w: got %d, supported %d",
			ErrUnsupportedRegistryVersion,
			file.Version,
			registryVersion,
		)
	}
	if file.Generation < 0 {
		return nil, 0, fmt.Errorf("proactive: targets file %q has invalid generation", path)
	}

	out := make([]Target, 0, len(file.Targets))
	seen := make(map[string]struct{}, len(file.Targets))
	for _, t := range file.Targets {
		t = NormalizeTarget(t)
		if err := ValidateTarget(t); err != nil {
			return nil, 0, fmt.Errorf("proactive: targets file %q: %w", path, err)
		}
		key := t.BotID + "\x00" + t.TargetID
		if _, exists := seen[key]; exists {
			return nil, 0, fmt.Errorf("proactive: targets file %q: duplicate target %s/%s", path, t.BotID, t.TargetID)
		}
		seen[key] = struct{}{}
		out = append(out, t)
	}
	return out, file.Generation, nil
}

// writeFileAtomic writes data through a temporary file in the same directory
// and renames it into place. The parent directory is created with mode 0700
// and the target file with mode 0600.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create directory: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".proactive-targets-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(perm); err != nil {
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	cleanup = false

	if dirFile, err := os.Open(dir); err == nil {
		_ = dirFile.Sync()
		_ = dirFile.Close()
	}
	return nil
}

func cloneTargets(targets []Target) []Target {
	if len(targets) == 0 {
		return nil
	}
	out := make([]Target, len(targets))
	copy(out, targets)
	return out
}

func normalizeBotID(id string) string {
	return strings.TrimSpace(id)
}

func normalizeTargetID(id string) string {
	return strings.TrimSpace(id)
}
