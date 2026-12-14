// Package statebackup implements whole-installation migration archives. It
// complements the memory-only backups in pkg/memstore: a full archive contains
// the configuration, secrets, workspace data and consistent SQLite snapshots.
package statebackup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/memstore"
)

const (
	formatVersion     = 1
	backupPrefix      = "full-backup-"
	backupSuffix      = ".tar.gz"
	manifestName      = "manifest.json"
	pendingName       = "full-restore-pending.json"
	stagedName        = ".full-restore-staged.tar.gz"
	lastReportName    = "last-full-restore.json"
	lockName          = ".full-backup.lock"
	backupDirName     = "backups"
	preRestorePrefix  = "pre-full-restore-"
	maxEntrySize      = int64(8 << 30) // 8 GiB per file
	maxManifestSize   = int64(2 << 20)
	restoreLockWait   = 30 * time.Second
	lockStaleDuration = 5 * time.Minute
)

// ArchiveFile is one file recorded in a full manifest.
type ArchiveFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Mode   int64  `json:"mode"`
	SHA256 string `json:"sha256"`
}

// Manifest describes a full-installation archive.
type Manifest struct {
	FormatVersion int           `json:"format_version"`
	Scope         string        `json:"scope"`
	CreatedAt     string        `json:"created_at"`
	AppVersion    string        `json:"app_version,omitempty"`
	Files         []ArchiveFile `json:"files"`
	Excluded      []string      `json:"excluded,omitempty"`
}

// BackupOptions identifies the installation to archive.
type BackupOptions struct {
	Home         string
	ConfigPath   string
	Workspace    string
	MemoryDBPath string
	Retention    int
}

// BackupInfo is the dashboard/CLI view of a full archive.
type BackupInfo struct {
	Name      string   `json:"name"`
	Size      int64    `json:"size"`
	CreatedAt string   `json:"created_at"`
	Scope     string   `json:"scope"`
	Files     int      `json:"files"`
	Excluded  []string `json:"excluded,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// RestoreStatus describes a queued full restore.
type RestoreStatus struct {
	Pending         bool   `json:"pending"`
	ArchiveName     string `json:"archive_name,omitempty"`
	ArchiveSize     int64  `json:"archive_size,omitempty"`
	SHA256          string `json:"sha256,omitempty"`
	RequestedAt     string `json:"requested_at,omitempty"`
	TargetWorkspace string `json:"target_workspace,omitempty"`
	Migrate         bool   `json:"migrate"`
	RestartRequired bool   `json:"restart_required"`
}

// RestoreReport is returned after a queued full restore is applied.
type RestoreReport struct {
	Applied     bool                    `json:"applied"`
	ArchiveName string                  `json:"archive_name,omitempty"`
	RestoredAt  string                  `json:"restored_at,omitempty"`
	RollbackDir string                  `json:"rollback_dir,omitempty"`
	ConfigPath  string                  `json:"config_path,omitempty"`
	Workspace   string                  `json:"workspace,omitempty"`
	Migrated    bool                    `json:"migrated,omitempty"`
	Health      *memstore.RestoreHealth `json:"health,omitempty"`
}

type pendingRestore struct {
	Version         int    `json:"version"`
	Archive         string `json:"archive"`
	OriginalName    string `json:"original_name"`
	SHA256          string `json:"sha256"`
	ArchiveSize     int64  `json:"archive_size,omitempty"`
	ConfigPath      string `json:"config_path"`
	TargetWorkspace string `json:"target_workspace"`
	MemoryDBPath    string `json:"memory_db_path,omitempty"`
	Migrate         bool   `json:"migrate"`
	RequestedAt     string `json:"requested_at"`
}

type fullLock struct {
	path string
	stop chan struct{}
	done chan struct{}
	once sync.Once
}

func acquireLock(path string, timeout time.Duration) (*fullLock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(timeout)
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = fmt.Fprintf(f, "pid=%d started=%s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339))
			_ = f.Sync()
			_ = f.Close()
			lock := &fullLock{path: path, stop: make(chan struct{}), done: make(chan struct{})}
			go func() {
				defer close(lock.done)
				ticker := time.NewTicker(30 * time.Second)
				defer ticker.Stop()
				for {
					select {
					case <-lock.stop:
						return
					case now := <-ticker.C:
						_ = os.Chtimes(lock.path, now, now)
					}
				}
			}()
			return lock, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if stat, statErr := os.Stat(path); statErr == nil && time.Since(stat.ModTime()) > lockStaleDuration {
			_ = os.Remove(path)
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("statebackup: another full backup or restore is running")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (l *fullLock) Release() {
	if l == nil {
		return
	}
	l.once.Do(func() {
		close(l.stop)
		<-l.done
		_ = os.Remove(l.path)
	})
}

func backupDirFor(home string) string { return filepath.Join(home, backupDirName) }

func normalizeRetention(n int) int {
	if n < 1 || n > 20 {
		return 2
	}
	return n
}

func isExcluded(rel string, extra []string) bool {
	rel = filepath.ToSlash(rel)
	for _, entry := range extra {
		entry = filepath.ToSlash(entry)
		if rel == strings.TrimSuffix(entry, "/") || strings.HasPrefix(rel, entry) {
			return true
		}
		if strings.HasSuffix(entry, "*.bak-*") && strings.HasPrefix(rel, strings.TrimSuffix(entry, "*.bak-*")) && strings.Contains(filepath.Base(rel), ".bak-") {
			return true
		}
		if strings.HasSuffix(entry, "*.backup-*") && strings.HasPrefix(rel, strings.TrimSuffix(entry, "*.backup-*")) && strings.Contains(filepath.Base(rel), ".backup-") {
			return true
		}
	}
	for _, prefix := range []string{
		"logs/", "cache/", "runtime-user-env/", "backups/",
		"workspace/memory/backups/", "workspace/media/", "workspace/logs/",
		"workspace/.cache/", "workspace/.git/", "workspace/node_modules/",
	} {
		if rel == strings.TrimSuffix(prefix, "/") || strings.HasPrefix(rel, prefix) {
			return true
		}
	}
	base := filepath.Base(rel)
	if base == "-wal" || base == "-shm" || strings.HasSuffix(base, "-wal") || strings.HasSuffix(base, "-shm") {
		return true
	}
	if strings.HasSuffix(base, ".log") {
		return true
	}
	if strings.HasPrefix(rel, "workspace/memory/") {
		if strings.Contains(base, ".bak-") || strings.Contains(base, ".backup-") ||
			strings.HasPrefix(base, "restore-pending.json.tmp-") {
			return true
		}
	}
	return false
}

func isSQLiteName(rel string) bool {
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".db", ".sqlite", ".sqlite3":
		return true
	default:
		return false
	}
}
