// Package resourcelock provides cross-process resource locks stored outside
// the files that restores replace. Lock files live under <home>/.locks and are
// keyed by canonical resource paths; they are never deleted while held.
package resourcelock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/logger"
)

// Mode selects shared (snapshot/runtime) or exclusive (replacement) access.
type Mode int

const (
	Shared Mode = iota
	Exclusive
)

// Spec identifies one lock key and the mode requested for it.
type Spec struct {
	Key  string
	Mode Mode
}

func PathSpec(path string, mode Mode) Spec {
	return Spec{Key: "path:" + canonicalPath(path), Mode: mode}
}

func NamedSpec(name string, mode Mode) Spec {
	return Spec{Key: "name:" + name, Mode: mode}
}

// ScopedPathSpec returns a path lock in an isolated namespace. It lets a
// writer mutex serialize peers without contending with long-lived shared data
// locks held on the same path by a running gateway or backup.
func ScopedPathSpec(scope, path string, mode Mode) Spec {
	return Spec{Key: scope + ":" + canonicalPath(path), Mode: mode}
}

// LockDir returns the stable lock directory for a PicoClaw home.
func LockDir(home string) string {
	if strings.TrimSpace(home) == "" {
		home = DefaultHome()
	}
	return filepath.Join(home, ".locks")
}

// DefaultHome mirrors config.GetHome without importing config.
func DefaultHome() string {
	if h := strings.TrimSpace(os.Getenv("PICOCLAW_HOME")); h != "" {
		return h
	}
	if uh, err := os.UserHomeDir(); err == nil && uh != "" {
		return filepath.Join(uh, ".picoclaw")
	}
	return "."
}

// Handle holds the acquired lock files until Release.
type Handle struct {
	mu    sync.Mutex
	files []*os.File
}

func (h *Handle) Release() {
	_ = h.ReleaseErr()
}

// ReleaseErr unlocks and closes all acquired lock files in reverse order.
// It is idempotent and safe for concurrent calls. Every file is processed even
// if an earlier unlock or close fails, and the first error is returned.
func (h *Handle) ReleaseErr() error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	files := h.files
	h.files = nil
	h.mu.Unlock()

	var firstErr error
	for i := len(files) - 1; i >= 0; i-- {
		f := files[i]
		if f == nil {
			continue
		}
		if err := unlockFile(f); err != nil {
			logger.WarnCF("resourcelock", "Failed to release resource lock", map[string]any{
				"stage": "unlock",
				"path":  f.Name(),
				"error": err.Error(),
			})
			if firstErr == nil {
				firstErr = fmt.Errorf("resourcelock: unlock %s: %w", f.Name(), err)
			}
		}
		if err := f.Close(); err != nil {
			logger.WarnCF("resourcelock", "Failed to release resource lock", map[string]any{
				"stage": "close",
				"path":  f.Name(),
				"error": err.Error(),
			})
			if firstErr == nil {
				firstErr = fmt.Errorf("resourcelock: close %s: %w", f.Name(), err)
			}
		}
	}
	return firstErr
}

func canonicalPath(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err == nil {
		path = abs
	}
	path = filepath.Clean(path)
	// Resolve symlinks on the longest existing ancestor so aliases map to the
	// same lock key even when the final file does not exist yet.
	var tail []string
	current := path
	for {
		if resolved, err := filepath.EvalSymlinks(current); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return filepath.Clean(resolved)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return path
		}
		tail = append(tail, filepath.Base(current))
		current = parent
	}
}

func lockFileName(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:16]) + ".lock"
}

// Acquire locks all requested resources in sorted key order. Duplicate keys
// collapse to the strongest requested mode.
func Acquire(ctx context.Context, lockDir string, timeout time.Duration, specs ...Spec) (*Handle, error) {
	if len(specs) == 0 {
		return nil, fmt.Errorf("resourcelock: no resources requested")
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if err := os.MkdirAll(lockDir, 0o700); err != nil {
		return nil, fmt.Errorf("resourcelock: create lock dir: %w", err)
	}
	merged := map[string]Mode{}
	for _, spec := range specs {
		if strings.TrimSpace(spec.Key) == "" || strings.HasSuffix(spec.Key, ":") {
			return nil, fmt.Errorf("resourcelock: empty resource key")
		}
		if old, ok := merged[spec.Key]; !ok || spec.Mode > old {
			merged[spec.Key] = spec.Mode
		}
	}
	keys := make([]string, 0, len(merged))
	for key := range merged {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	deadline := time.Now().Add(timeout)
	for {
		handle := &Handle{}
		lockedAll := true
		var busyErr error
		for _, key := range keys {
			path := filepath.Join(lockDir, lockFileName(key))
			f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
			if err != nil {
				handle.Release()
				return nil, fmt.Errorf("resourcelock: open lock file: %w", err)
			}
			if err := tryLockFile(f, merged[key]); err != nil {
				if closeErr := f.Close(); closeErr != nil {
					logger.WarnCF("resourcelock", "Failed to release resource lock", map[string]any{
						"stage": "close",
						"path":  f.Name(),
						"error": closeErr.Error(),
					})
				}
				if isWouldBlock(err) {
					lockedAll = false
					busyErr = fmt.Errorf("resourcelock: resource busy (%s)", strings.TrimPrefix(key, "path:"))
					break
				}
				handle.Release()
				return nil, fmt.Errorf("resourcelock: lock resource: %w", err)
			}
			handle.files = append(handle.files, f)
		}
		if lockedAll {
			return handle, nil
		}
		handle.Release()
		if time.Now().After(deadline) {
			if busyErr == nil {
				busyErr = fmt.Errorf("resourcelock: resource busy")
			}
			return nil, busyErr
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}
