// Package statebackup implements whole-installation migration archives. It
// complements the memory-only backups in pkg/memstore: a full archive contains
// the configuration, secrets, workspace data and consistent SQLite snapshots.
package statebackup

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/memstore"
	"github.com/sipeed/picoclaw/pkg/resourcelock"
)

const (
	formatVersion    = 1
	backupPrefix     = "full-backup-"
	backupSuffix     = ".tar.gz"
	manifestName     = "manifest.json"
	pendingName      = "full-restore-pending.json"
	stagedName       = ".full-restore-staged.tar.gz"
	lastReportName   = "last-full-restore.json"
	backupDirName    = "backups"
	preRestorePrefix = "pre-full-restore-"
	maxEntrySize     = int64(8 << 30) // 8 GiB per file
	maxManifestSize  = int64(2 << 20)
	restoreLockWait  = 30 * time.Second
)

// Archive extraction budgets. These are variables so tests can lower them
// without constructing multi-gigabyte fixtures.
var (
	maxArchiveEntries       = 50000
	maxArchiveTotalBytes    = int64(16 << 30)
	maxArchivePathBytes     = 4096
	maxArchivePathDepth     = 64
	maxArchiveConfigBytes   = int64(32 << 20)
	maxArchiveTrailingBytes = int64(1 << 20)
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
	FormatVersion int                       `json:"format_version"`
	Scope         string                    `json:"scope"`
	CreatedAt     string                    `json:"created_at"`
	AppVersion    string                    `json:"app_version,omitempty"`
	Files         []ArchiveFile             `json:"files"`
	Excluded      []string                  `json:"excluded,omitempty"`
	MemoryProof   *memstore.MemoryPairProof `json:"memory_pair,omitempty"`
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
	Pending          bool   `json:"pending"`
	ArchiveName      string `json:"archive_name,omitempty"`
	ArchiveSize      int64  `json:"archive_size,omitempty"`
	SHA256           string `json:"sha256,omitempty"`
	RequestedAt      string `json:"requested_at,omitempty"`
	TargetWorkspace  string `json:"target_workspace,omitempty"`
	Migrate          bool   `json:"migrate"`
	UnverifiedLedger bool   `json:"unverified_ledger,omitempty"`
	RestartRequired  bool   `json:"restart_required"`
}

// RestoreReport is returned after a queued full restore is applied.
type RestoreReport struct {
	Applied                     bool                    `json:"applied"`
	ArchiveName                 string                  `json:"archive_name,omitempty"`
	RestoredAt                  string                  `json:"restored_at,omitempty"`
	RollbackDir                 string                  `json:"rollback_dir,omitempty"`
	ConfigPath                  string                  `json:"config_path,omitempty"`
	Workspace                   string                  `json:"workspace,omitempty"`
	Migrated                    bool                    `json:"migrated,omitempty"`
	UnverifiedLedgerReplacement bool                    `json:"unverified_ledger_replacement,omitempty"`
	Warning                     string                  `json:"warning,omitempty"`
	Health                      *memstore.RestoreHealth `json:"health,omitempty"`
}

type pendingRestore struct {
	Version               int    `json:"version"`
	Archive               string `json:"archive"`
	OriginalName          string `json:"original_name"`
	SHA256                string `json:"sha256"`
	ArchiveSize           int64  `json:"archive_size,omitempty"`
	ConfigPath            string `json:"config_path"`
	TargetWorkspace       string `json:"target_workspace"`
	MemoryDBPath          string `json:"memory_db_path,omitempty"`
	Migrate               bool   `json:"migrate"`
	AllowUnverifiedLedger bool   `json:"allow_unverified_ledger,omitempty"`
	RequestedAt           string `json:"requested_at"`
}

func fullLockDir(home string) string { return resourcelock.LockDir(home) }

func fullDataSpecs(home, configPath, workspace, memoryDBPath string, mode resourcelock.Mode) []resourcelock.Spec {
	paths := []string{home, configPath, workspace}
	if strings.TrimSpace(workspace) != "" {
		paths = append(paths, memstore.ResolveDBPath(workspace, memoryDBPath))
	}
	specs := make([]resourcelock.Spec, 0, len(paths)+1)
	for _, path := range paths {
		if strings.TrimSpace(path) != "" {
			specs = append(specs, resourcelock.PathSpec(path, mode))
		}
	}
	return specs
}

func acquireFullOperationLock(ctx context.Context, home, configPath, workspace, memoryDBPath string, timeout time.Duration, exclusive bool) (*resourcelock.Handle, error) {
	mode := resourcelock.Shared
	if exclusive {
		mode = resourcelock.Exclusive
	}
	specs := []resourcelock.Spec{
		resourcelock.PathSpec(filepath.Join(home, backupDirName), resourcelock.Exclusive),
	}
	specs = append(specs, fullDataSpecs(home, configPath, workspace, memoryDBPath, mode)...)
	handle, err := resourcelock.Acquire(ctx, fullLockDir(home), timeout, specs...)
	if err != nil {
		return nil, fmt.Errorf("statebackup: another full backup or restore is running: %w", err)
	}
	return handle, nil
}

func acquireFullRestoreBaseLock(ctx context.Context, home string, timeout time.Duration) (*resourcelock.Handle, error) {
	handle, err := resourcelock.Acquire(ctx, fullLockDir(home), timeout,
		resourcelock.PathSpec(home, resourcelock.Exclusive),
		resourcelock.PathSpec(filepath.Join(home, backupDirName), resourcelock.Exclusive),
	)
	if err != nil {
		return nil, fmt.Errorf("statebackup: another full backup or restore is running: %w", err)
	}
	return handle, nil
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
		"workspace/cron/.locks/",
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
