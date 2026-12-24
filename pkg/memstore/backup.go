package memstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/resourcelock"
)

// Memory backups are portable archives of the two files that make up the
// long-term memory state: the main SQLite database and the independent forget
// ledger. Sessions, media and logs are deliberately excluded: they are not
// long-term memory facts and may be much larger than the memory itself.
const (
	backupFormatVersion   = 1
	backupFilePrefix      = "memory-backup-"
	backupFileSuffix      = ".tar.gz"
	backupManifestName    = "manifest.json"
	backupMemoryName      = "memory.db"
	backupLedgerName      = "forget-ledger.db"
	restorePendingName    = "restore-pending.json"
	stagedRestorePrefix   = "restore-staged-"
	preRestorePrefix      = "pre-restore-"
	maxBackupEntrySize    = int64(2 << 30) // 2 GiB per database
	maxBackupManifestSize = int64(1 << 20) // 1 MiB
)

var (
	backupMu          sync.Mutex
	backupLockTimeout = 5 * time.Second
)

func normalizeBackupRetention(retention int) int {
	if retention < 1 || retention > 20 {
		return 2
	}
	return retention
}

// acquireBackupGuard takes the unified resource locks for backup/restore
// coordination. Snapshot/queue operations share the data resources (so they can
// run beside a live gateway) and serialize on the backup key; replacement
// operations require exclusive access to the installation resources.
func acquireBackupGuard(
	ctx context.Context,
	dbPath string,
	timeout time.Duration,
	exclusive bool,
) (*resourcelock.Handle, error) {
	home := resourcelock.DefaultHome()
	dataMode := resourcelock.Shared
	if exclusive {
		dataMode = resourcelock.Exclusive
	}
	specs := []resourcelock.Spec{
		resourcelock.PathSpec(filepath.Join(home, "backups"), resourcelock.Exclusive),
		resourcelock.PathSpec(home, dataMode),
		resourcelock.PathSpec(dbPath, dataMode),
	}
	if exclusive {
		specs = append(specs, resourcelock.PathSpec(filepath.Dir(dbPath), resourcelock.Exclusive))
	}
	handle, err := resourcelock.Acquire(ctx, resourcelock.LockDir(home), timeout, specs...)
	if err != nil {
		return nil, fmt.Errorf("memstore: another memory backup or restore is running: %w", err)
	}
	return handle, nil
}

// BackupManifest is stored inside every archive. It records provenance and
// checksums, never memory content or host paths.
type BackupManifest struct {
	FormatVersion          int    `json:"format_version"`
	PairingVersion         int    `json:"pairing_version,omitempty"`
	CreatedAt              string `json:"created_at"`
	SchemaVersion          int    `json:"schema_version"`
	MemoryRevision         int64  `json:"memory_revision,omitempty"`
	LedgerUUID             string `json:"ledger_uuid"`
	LedgerKeyID            string `json:"ledger_key_id"`
	LedgerMaxSeq           int64  `json:"ledger_max_seq,omitempty"`
	LedgerPending          int64  `json:"ledger_pending,omitempty"`
	LedgerBlocked          int64  `json:"ledger_blocked,omitempty"`
	LedgerApplied          int64  `json:"ledger_applied,omitempty"`
	LedgerObligationDigest string `json:"ledger_obligation_digest,omitempty"`
	MemorySHA256           string `json:"memory_sha256"`
	LedgerSHA256           string `json:"ledger_sha256"`
	MemorySize             int64  `json:"memory_size"`
	LedgerSize             int64  `json:"ledger_size"`
	WALBusy                bool   `json:"wal_checkpoint_busy,omitempty"`
}

// BackupInfo is the dashboard/tool view of an archive.
type BackupInfo struct {
	Name          string `json:"name"`
	Size          int64  `json:"size"`
	CreatedAt     string `json:"created_at"`
	SchemaVersion int    `json:"schema_version"`
	Error         string `json:"error,omitempty"`
	Warning       string `json:"warning,omitempty"`
}

// RestoreStatus describes a queued restore. Restores are never applied while
// the process holds an open store; the next startup applies them.
type RestoreStatus struct {
	Pending          bool   `json:"pending"`
	ArchiveName      string `json:"archive_name,omitempty"`
	ArchiveSize      int64  `json:"archive_size,omitempty"`
	SHA256           string `json:"sha256,omitempty"`
	SchemaVersion    int    `json:"schema_version,omitempty"`
	Migrate          bool   `json:"migrate"`
	UnverifiedLedger bool   `json:"unverified_ledger,omitempty"`
	RequestedAt      string `json:"requested_at,omitempty"`
	RestartRequired  bool   `json:"restart_required"`
}

// RestoreHealth is a post-restore readiness snapshot. It contains counts and
// reason codes only, never memory text.
type RestoreHealth struct {
	Ready             bool     `json:"ready"`
	SchemaReady       bool     `json:"schema_ready"`
	LedgerReady       bool     `json:"ledger_ready"`
	DomainRegistryOK  bool     `json:"domain_registry_ok"`
	AppliedUnverified int      `json:"applied_unverified,omitempty"`
	PendingIntents    int      `json:"pending_intents"`
	BlockedIntents    int      `json:"blocked_intents"`
	PendingCleanup    int      `json:"pending_cleanup"`
	BlockedCleanup    int      `json:"blocked_cleanup"`
	Issues            []string `json:"issues,omitempty"`
}

// RestoreReport is returned after a queued restore is applied at startup.
type RestoreReport struct {
	Applied                     bool           `json:"applied"`
	ArchiveName                 string         `json:"archive_name,omitempty"`
	SchemaVersion               int            `json:"schema_version,omitempty"`
	Migrated                    bool           `json:"migrated,omitempty"`
	LedgerReplaced              bool           `json:"ledger_replaced,omitempty"`
	UnverifiedLedgerReplacement bool           `json:"unverified_ledger_replacement,omitempty"`
	RollbackDir                 string         `json:"rollback_dir,omitempty"`
	RestoredAt                  string         `json:"restored_at,omitempty"`
	Warning                     string         `json:"warning,omitempty"`
	Health                      *RestoreHealth `json:"health,omitempty"`
}

type pendingRestore struct {
	Version               int    `json:"version"`
	Archive               string `json:"archive"`
	OriginalName          string `json:"original_name"`
	SHA256                string `json:"sha256"`
	ArchiveSize           int64  `json:"archive_size,omitempty"`
	SchemaVersion         int    `json:"schema_version"`
	Migrate               bool   `json:"migrate"`
	AllowUnverifiedLedger bool   `json:"allow_unverified_ledger,omitempty"`
	RequestedAt           string `json:"requested_at"`
}

// ResolveDBPath resolves a configured memory.db_path against the workspace.
// Relative paths are workspace-relative, matching OpenForWorkspace.
func ResolveDBPath(workspace, dbPath string) string {
	if strings.TrimSpace(dbPath) == "" {
		dbPath = "memory/memory.db"
	}
	if !filepath.IsAbs(dbPath) {
		dbPath = filepath.Join(workspace, dbPath)
	}
	return filepath.Clean(dbPath)
}

// BackupDirFor returns the directory that holds memory archives.
func BackupDirFor(dbPath string) string {
	return filepath.Join(filepath.Dir(dbPath), "backups")
}

// CreateBackup writes one consistent archive under <memory dir>/backups and
// rotates archives, keeping the newest two. The WAL is checkpointed first; the
// snapshot itself is taken with VACUUM INTO so a concurrent reader cannot make
// the archive inconsistent.
func (s *Store) CreateBackup(ctx context.Context) (BackupInfo, error) {
	if s == nil || s.db == nil {
		return BackupInfo{}, fmt.Errorf("memstore: memory store unavailable")
	}
	backupDir := BackupDirFor(s.path)
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return BackupInfo{}, fmt.Errorf("memstore: create backup dir: %w", err)
	}
	if err := os.Chmod(backupDir, 0o700); err != nil {
		return BackupInfo{}, fmt.Errorf("memstore: chmod backup dir: %w", err)
	}

	backupMu.Lock()
	defer backupMu.Unlock()
	lock, err := acquireBackupGuard(ctx, s.path, backupLockTimeout, false)
	if err != nil {
		return BackupInfo{}, err
	}
	defer lock.Release()

	if err := s.ensureLedger(); err != nil {
		return BackupInfo{}, fmt.Errorf("memstore: backup requires the forget ledger: %w", err)
	}

	walBusy := false
	var busy, logFrames, checkpointed int
	for attempt := 0; attempt < 3; attempt++ {
		if err := s.db.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).
			Scan(&busy, &logFrames, &checkpointed); err != nil {
			return BackupInfo{}, fmt.Errorf("memstore: checkpoint memory wal: %w", err)
		}
		walBusy = busy != 0
		if !walBusy {
			break
		}
		select {
		case <-ctx.Done():
			return BackupInfo{}, fmt.Errorf("memstore: checkpoint memory wal: %w", ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}

	pruneMemoryTempDirs(backupDir)
	tmpDir, err := os.MkdirTemp(backupDir, ".backup-")
	if err != nil {
		return BackupInfo{}, fmt.Errorf("memstore: backup temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	memorySnap := filepath.Join(tmpDir, backupMemoryName)
	ledgerSnap := filepath.Join(tmpDir, backupLedgerName)
	pair, err := SnapshotMemoryPair(ctx, s.path, memorySnap, ledgerSnap)
	if err != nil {
		return BackupInfo{}, err
	}

	memorySHA, memorySize, err := fileSHA256(memorySnap)
	if err != nil {
		return BackupInfo{}, err
	}
	ledgerSHA, ledgerSize, err := fileSHA256(ledgerSnap)
	if err != nil {
		return BackupInfo{}, err
	}
	manifest := BackupManifest{
		FormatVersion:          backupFormatVersion,
		PairingVersion:         1,
		CreatedAt:              time.Now().UTC().Format(time.RFC3339),
		SchemaVersion:          pair.SchemaVersion,
		MemoryRevision:         pair.MemoryRevision,
		LedgerUUID:             pair.Ledger.UUID,
		LedgerKeyID:            pair.Ledger.KeyID,
		LedgerMaxSeq:           pair.Ledger.MaxSeq,
		LedgerPending:          pair.Ledger.Pending,
		LedgerBlocked:          pair.Ledger.Blocked,
		LedgerApplied:          pair.Ledger.Applied,
		LedgerObligationDigest: pair.Ledger.ObligationDigest,
		MemorySHA256:           memorySHA,
		LedgerSHA256:           ledgerSHA,
		MemorySize:             memorySize,
		LedgerSize:             ledgerSize,
		WALBusy:                walBusy,
	}
	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return BackupInfo{}, fmt.Errorf("memstore: encode backup manifest: %w", err)
	}

	name := nextBackupName(backupDir)
	finalPath := filepath.Join(backupDir, name)
	tmpArchive := filepath.Join(
		backupDir,
		".backup-archive-"+strconv.FormatInt(time.Now().UnixNano(), 10)+backupFileSuffix,
	)
	if err := writeBackupArchive(tmpArchive, manifestJSON, []string{memorySnap, ledgerSnap}); err != nil {
		return BackupInfo{}, err
	}
	if err := os.Rename(tmpArchive, finalPath); err != nil {
		_ = os.Remove(tmpArchive)
		return BackupInfo{}, fmt.Errorf("memstore: publish backup: %w", err)
	}
	if err := os.Chmod(finalPath, 0o600); err != nil {
		return BackupInfo{}, fmt.Errorf("memstore: chmod backup: %w", err)
	}
	if _, _, err := s.verifyMemoryBackup(finalPath, true); err != nil {
		_ = os.Remove(finalPath)
		return BackupInfo{}, fmt.Errorf("memstore: verify new backup: %w", err)
	}
	if err := rotateBackups(backupDir, normalizeBackupRetention(int(s.backupRetention.Load()))); err != nil {
		return BackupInfo{}, err
	}
	info, err := inspectBackupArchive(finalPath)
	if err != nil {
		return BackupInfo{}, err
	}
	if walBusy {
		info.Warning = "wal_checkpoint_busy: the archive is consistent, but the live WAL was not truncated"
	}
	return info, nil
}

// SetBackupRetention overrides the archive count for this store. Values are
// clamped to 1-20; zero keeps the default of two.
func (s *Store) SetBackupRetention(retention int) {
	if s != nil {
		s.backupRetention.Store(int64(normalizeBackupRetention(retention)))
	}
}

// ListBackups returns archives from newest to oldest. A damaged archive is
// still listed, with Error set, so the user can see and remove it manually.
func (s *Store) ListBackups() ([]BackupInfo, error) {
	if s == nil || s.path == "" {
		return nil, fmt.Errorf("memstore: memory store unavailable")
	}
	return listBackupsIn(BackupDirFor(s.path))
}

// ListBackupsFor lists archives without opening the memory database.
func ListBackupsFor(workspace, dbPath string) ([]BackupInfo, error) {
	return listBackupsIn(BackupDirFor(ResolveDBPath(workspace, dbPath)))
}

func listBackupsIn(dir string) ([]BackupInfo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []BackupInfo{}, nil
		}
		return nil, fmt.Errorf("memstore: list backups: %w", err)
	}
	names := backupNamesNewestFirst(entries)
	out := make([]BackupInfo, 0, len(names))
	for _, name := range names {
		info, err := inspectBackupArchive(filepath.Join(dir, name))
		if err != nil {
			stat, statErr := os.Stat(filepath.Join(dir, name))
			size := int64(0)
			if statErr == nil {
				size = stat.Size()
			}
			info = BackupInfo{Name: name, Size: size, Error: err.Error()}
		}
		out = append(out, info)
	}
	return out, nil
}
