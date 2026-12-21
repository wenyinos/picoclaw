package memstore

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/logger"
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
func acquireBackupGuard(ctx context.Context, dbPath string, timeout time.Duration, exclusive bool) (*resourcelock.Handle, error) {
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
		time.Sleep(100 * time.Millisecond)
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
	tmpArchive := filepath.Join(backupDir, ".backup-archive-"+strconv.FormatInt(time.Now().UnixNano(), 10)+backupFileSuffix)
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

// DisasterRestoreConfirmation is the explicit owner phrase required to replace
// a live memory database/ledger pair that cannot be verified against the
// archive. Regular restores never accept this path.
const DisasterRestoreConfirmation = "REPLACE-UNVERIFIED-MEMORY-LEDGER"

// RequestRestore validates an archive, stages it next to the memory database
// and writes restore-pending.json. The live store is not touched: the next
// process startup (or gateway restart) applies the archive before opening it.
func (s *Store) RequestRestore(ctx context.Context, archiveName string, migrate bool) (RestoreStatus, error) {
	return s.requestRestore(ctx, archiveName, migrate, false)
}

// RequestDisasterRestore is the explicit owner-only disaster path. It requires
// the exact confirmation phrase and records that the live ledger could not be
// compared; the old files are moved to an isolated pre-restore rollback
// directory before installation.
func (s *Store) RequestDisasterRestore(ctx context.Context, archiveName string, migrate bool, confirm string) (RestoreStatus, error) {
	if strings.TrimSpace(confirm) != DisasterRestoreConfirmation {
		return RestoreStatus{}, fmt.Errorf("memstore: disaster restore requires the exact confirmation phrase")
	}
	return s.requestRestore(ctx, archiveName, migrate, true)
}

func (s *Store) requestRestore(ctx context.Context, archiveName string, migrate, allowUnverified bool) (RestoreStatus, error) {
	if s == nil || s.path == "" {
		return RestoreStatus{}, fmt.Errorf("memstore: memory store unavailable")
	}
	backupMu.Lock()
	defer backupMu.Unlock()

	name := strings.TrimSpace(archiveName)
	if filepath.Base(name) != name || !strings.HasPrefix(name, backupFilePrefix) || !strings.HasSuffix(name, backupFileSuffix) {
		return RestoreStatus{}, fmt.Errorf("memstore: invalid backup file name")
	}
	backupDir := BackupDirFor(s.path)
	archivePath := filepath.Join(backupDir, name)
	if _, err := os.Stat(archivePath); err != nil {
		return RestoreStatus{}, fmt.Errorf("memstore: backup archive not found: %w", err)
	}
	lock, err := acquireBackupGuard(ctx, s.path, backupLockTimeout, false)
	if err != nil {
		return RestoreStatus{}, err
	}
	defer lock.Release()

	verifyDir, err := os.MkdirTemp(backupDir, ".restore-verify-")
	if err != nil {
		return RestoreStatus{}, fmt.Errorf("memstore: restore temp dir: %w", err)
	}
	extracted, err := extractBackupArchive(archivePath, verifyDir)
	var proof LedgerSnapshotProof
	if err == nil {
		proof, err = verifyBackupContents(verifyDir, extracted, migrate)
	}
	_ = os.RemoveAll(verifyDir)
	if err != nil {
		return RestoreStatus{}, err
	}
	if !allowUnverified {
		if err := s.checkRestoreLedgerFreshness(ctx, proof); err != nil {
			return RestoreStatus{}, err
		}
	}
	manifest := extracted.Manifest

	sha, size, err := fileSHA256(archivePath)
	if err != nil {
		return RestoreStatus{}, err
	}
	stagedName := stagedRestorePrefix + sha[:16] + backupFileSuffix
	stagedPath := filepath.Join(backupDir, stagedName)
	if err := copyFileAtomic(archivePath, stagedPath); err != nil {
		return RestoreStatus{}, err
	}
	pruneStagedRestores(backupDir, stagedName)

	pending := pendingRestore{
		Version:               backupFormatVersion,
		Archive:               stagedName,
		OriginalName:          name,
		SHA256:                sha,
		ArchiveSize:           size,
		SchemaVersion:         manifest.SchemaVersion,
		Migrate:               migrate,
		AllowUnverifiedLedger: allowUnverified,
		RequestedAt:           time.Now().UTC().Format(time.RFC3339),
	}
	if err := writePendingRestore(filepath.Dir(s.path), pending); err != nil {
		return RestoreStatus{}, err
	}
	return RestoreStatus{
		Pending:          true,
		ArchiveName:      name,
		ArchiveSize:      size,
		SHA256:           sha,
		SchemaVersion:    manifest.SchemaVersion,
		Migrate:          migrate,
		UnverifiedLedger: allowUnverified,
		RequestedAt:      pending.RequestedAt,
		RestartRequired:  true,
	}, nil
}

// PendingRestoreFor reports a queued restore without opening the database.
func PendingRestoreFor(workspace, dbPath string) (RestoreStatus, error) {
	dbPath = ResolveDBPath(workspace, dbPath)
	pending, err := readPendingRestore(filepath.Dir(dbPath))
	if err != nil {
		return RestoreStatus{}, err
	}
	if pending == nil {
		return RestoreStatus{}, nil
	}
	size := pending.ArchiveSize
	if size == 0 {
		if stat, statErr := os.Stat(filepath.Join(BackupDirFor(dbPath), pending.Archive)); statErr == nil {
			size = stat.Size()
		}
	}
	return RestoreStatus{
		Pending:          true,
		ArchiveName:      pending.OriginalName,
		ArchiveSize:      size,
		SHA256:           pending.SHA256,
		SchemaVersion:    pending.SchemaVersion,
		Migrate:          pending.Migrate,
		UnverifiedLedger: pending.AllowUnverifiedLedger,
		RequestedAt:      pending.RequestedAt,
		RestartRequired:  true,
	}, nil
}

// ApplyPendingRestore installs a queued archive. It must run before any Store
// is opened in the process; otherwise replacing the database under an open
// SQLite connection is unsafe. The current files are moved to backups/
// pre-restore-<stamp> so a failed migration or bad archive can be rolled back.
func ApplyPendingRestore(ctx context.Context, workspace, dbPath string) (RestoreReport, error) {
	dbPath = ResolveDBPath(workspace, dbPath)
	backupMu.Lock()
	defer backupMu.Unlock()

	if _, ok := stores.Load(dbPath); ok {
		return RestoreReport{}, fmt.Errorf("memstore: cannot restore while the memory store is open; restart the process first")
	}
	memoryDir := filepath.Dir(dbPath)
	pending, err := readPendingRestore(memoryDir)
	if err != nil {
		return RestoreReport{}, err
	}
	if pending == nil {
		return RestoreReport{}, nil
	}
	backupDir := BackupDirFor(dbPath)
	lock, lockErr := acquireBackupGuard(ctx, dbPath, 30*time.Second, true)
	if lockErr != nil {
		return RestoreReport{}, lockErr
	}
	defer lock.Release()
	// A second process may have consumed the same intent while we waited for
	// the lock; re-read before touching any file.
	pending, err = readPendingRestore(memoryDir)
	if err != nil {
		return RestoreReport{}, err
	}
	if pending == nil {
		return RestoreReport{}, nil
	}
	stagedPath := filepath.Join(backupDir, filepath.Base(pending.Archive))
	if filepath.Base(pending.Archive) != pending.Archive || !strings.HasPrefix(pending.Archive, stagedRestorePrefix) {
		return RestoreReport{}, fmt.Errorf("memstore: invalid staged restore name")
	}
	sha, _, err := fileSHA256(stagedPath)
	if err != nil {
		return RestoreReport{}, fmt.Errorf("memstore: read staged restore: %w", err)
	}
	if sha != pending.SHA256 {
		return RestoreReport{}, fmt.Errorf("memstore: staged restore checksum mismatch")
	}

	tmpDir, err := os.MkdirTemp(memoryDir, ".restore-apply-")
	if err != nil {
		return RestoreReport{}, fmt.Errorf("memstore: restore apply temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)
	extracted, err := extractBackupArchive(stagedPath, tmpDir)
	if err != nil {
		return RestoreReport{}, err
	}
	proof, err := verifyBackupContents(tmpDir, extracted, pending.Migrate)
	if err != nil {
		return RestoreReport{}, err
	}
	ledgerReplaced := false
	unverifiedReplacement := false
	if pending.AllowUnverifiedLedger {
		ledgerReplaced = true
		unverifiedReplacement = true
	} else {
		ledgerReplaced, err = checkRestoreLedgerAgainstDisk(dbPath, proof)
		if err != nil {
			return RestoreReport{}, err
		}
	}

	stamp := time.Now().UTC().Format("20060102-150405")
	rollbackDir := filepath.Join(backupDir, preRestorePrefix+stamp)
	for i := 1; ; i++ {
		if _, statErr := os.Stat(rollbackDir); errors.Is(statErr, os.ErrNotExist) {
			break
		}
		rollbackDir = filepath.Join(backupDir, preRestorePrefix+stamp+"-"+strconv.Itoa(i))
	}
	if err := os.MkdirAll(rollbackDir, 0o700); err != nil {
		return RestoreReport{}, fmt.Errorf("memstore: create restore rollback dir: %w", err)
	}
	if err := moveRestoreTargetsToRollback(dbPath, rollbackDir); err != nil {
		return RestoreReport{}, err
	}
	if err := installRestoreFiles(dbPath, tmpDir); err != nil {
		if rbErr := rollbackInstall(dbPath, rollbackDir); rbErr != nil {
			return RestoreReport{}, fmt.Errorf("%w; rollback failed: %v", err, rbErr)
		}
		return RestoreReport{}, err
	}

	migrated := false
	if pending.Migrate && extracted.Manifest.SchemaVersion == 3 {
		st, openErr := Open(dbPath)
		if openErr != nil {
			if rbErr := rollbackInstall(dbPath, rollbackDir); rbErr != nil {
				return RestoreReport{}, fmt.Errorf("memstore: open restored v3 database: %w; rollback failed: %v", openErr, rbErr)
			}
			return RestoreReport{}, fmt.Errorf("memstore: open restored v3 database: %w", openErr)
		}
		_, migrateErr := st.ApplyMigration(ctx)
		closeErr := st.Close()
		if migrateErr != nil || closeErr != nil {
			rbErr := rollbackInstall(dbPath, rollbackDir)
			if migrateErr != nil {
				if rbErr != nil {
					return RestoreReport{}, fmt.Errorf("memstore: migrate restored database: %w; rollback failed: %v", migrateErr, rbErr)
				}
				return RestoreReport{}, fmt.Errorf("memstore: migrate restored database: %w", migrateErr)
			}
			if rbErr != nil {
				return RestoreReport{}, fmt.Errorf("memstore: close restored database: %w; rollback failed: %v", closeErr, rbErr)
			}
			return RestoreReport{}, fmt.Errorf("memstore: close restored database: %w", closeErr)
		}
		migrated = true
	}
	health, healthErr := InspectRestoredMemory(ctx, dbPath)
	if healthErr != nil {
		if rbErr := rollbackInstall(dbPath, rollbackDir); rbErr != nil {
			return RestoreReport{}, fmt.Errorf("%w; rollback failed: %v", healthErr, rbErr)
		}
		return RestoreReport{}, healthErr
	}

	restoredSchema := extracted.Manifest.SchemaVersion
	if migrated {
		restoredSchema = CurrentSchemaVersion
	}
	if err := os.Remove(filepath.Join(memoryDir, restorePendingName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return RestoreReport{}, fmt.Errorf("memstore: clear restore intent: %w", err)
	}
	_ = os.Remove(stagedPath)
	prunePreRestoreDirs(backupDir, filepath.Base(rollbackDir))
	report := RestoreReport{
		Applied:                     true,
		ArchiveName:                 pending.OriginalName,
		SchemaVersion:               restoredSchema,
		Migrated:                    migrated,
		LedgerReplaced:              ledgerReplaced,
		UnverifiedLedgerReplacement: unverifiedReplacement,
		RollbackDir:                 filepath.Base(rollbackDir),
		RestoredAt:                  time.Now().UTC().Format(time.RFC3339),
		Health:                      health,
	}
	// The report is informational; a failed report write must not fail an
	// otherwise successful restore, but must be surfaced via Warning and logs.
	if err := writeLastRestoreReport(memoryDir, report); err != nil {
		report.Warning = "write last restore report failed: " + err.Error()
		logger.WarnCF("memstore", "failed to write last restore report", map[string]any{
			"error": err.Error(),
		})
	}
	return report, nil
}

func writeLastRestoreReport(memoryDir string, report RestoreReport) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(memoryDir, "last-restore.json")
	tmp := path + ".tmp-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	_ = os.Remove(path)
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// LastRestoreReport returns the last applied memory restore, if any.
func LastRestoreReport(workspace, dbPath string) (*RestoreReport, error) {
	path := filepath.Join(filepath.Dir(ResolveDBPath(workspace, dbPath)), "last-restore.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var report RestoreReport
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, err
	}
	return &report, nil
}

// CancelPendingRestore removes a queued restore and its staged archive. It is
// owner-only and never touches the live database.
func CancelPendingRestore(workspace, dbPath string) (RestoreStatus, error) {
	dbPath = ResolveDBPath(workspace, dbPath)
	backupMu.Lock()
	defer backupMu.Unlock()
	memoryDir := filepath.Dir(dbPath)
	backupDir := BackupDirFor(dbPath)
	lock, err := acquireBackupGuard(context.Background(), dbPath, backupLockTimeout, false)
	if err != nil {
		return RestoreStatus{}, err
	}
	defer lock.Release()
	pending, err := readPendingRestore(memoryDir)
	if err != nil {
		return RestoreStatus{}, err
	}
	if pending == nil {
		return RestoreStatus{}, nil
	}
	if err := os.Remove(filepath.Join(memoryDir, restorePendingName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return RestoreStatus{}, err
	}
	_ = os.Remove(filepath.Join(backupDir, filepath.Base(pending.Archive)))
	removeRestoreTempDirs(backupDir)
	return RestoreStatus{}, nil
}

func pruneMemoryTempDirs(backupDir string) {
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".backup-archive-") {
			_ = os.Remove(filepath.Join(backupDir, name))
			continue
		}
		if entry.IsDir() && (strings.HasPrefix(name, ".backup-") || strings.HasPrefix(name, ".verify-")) {
			_ = os.RemoveAll(filepath.Join(backupDir, name))
		}
	}
}

func removeRestoreTempDirs(backupDir string) {
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() && (strings.HasPrefix(name, ".restore-verify-") || strings.HasPrefix(name, ".restore-apply-") || strings.HasPrefix(name, ".verify-")) {
			_ = os.RemoveAll(filepath.Join(backupDir, name))
		}
	}
}

type extractedBackup struct {
	Manifest BackupManifest
}

// checkRestoreLedgerFreshness refuses an archive whose forget ledger is older
// than the live one: restoring it would resurrect memories forgotten after the
// backup. A different ledger identity is only allowed into a truly
// uninitialized workspace.
func (s *Store) checkRestoreLedgerFreshness(ctx context.Context, proof LedgerSnapshotProof) error {
	_, err := ValidateRestoreLedgerAgainstActive(ctx, s.path, proof)
	return err
}

func checkRestoreLedgerAgainstDisk(dbPath string, proof LedgerSnapshotProof) (bool, error) {
	return ValidateRestoreLedgerAgainstActive(context.Background(), dbPath, proof)
}

func countSQLiteEntries(path string) (int, error) {
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM entries`).Scan(&n); err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return 0, nil
		}
		return 0, err
	}
	return n, nil
}

func extractBackupArchive(archivePath, dstDir string) (extractedBackup, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return extractedBackup{}, fmt.Errorf("memstore: open backup archive: %w", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return extractedBackup{}, fmt.Errorf("memstore: read backup gzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)

	var manifest BackupManifest
	seen := map[string]bool{}
	hashes := map[string]string{}
	sizes := map[string]int64{}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return extractedBackup{}, fmt.Errorf("memstore: read backup tar: %w", err)
		}
		name := filepath.Clean(hdr.Name)
		if filepath.Base(name) != name || name == "." {
			return extractedBackup{}, fmt.Errorf("memstore: unsafe backup entry %q", hdr.Name)
		}
		if seen[name] {
			return extractedBackup{}, fmt.Errorf("memstore: duplicate backup entry %q", name)
		}
		seen[name] = true
		limit := maxBackupEntrySize
		if name == backupManifestName {
			limit = maxBackupManifestSize
		}
		if hdr.Size < 0 || hdr.Size > limit {
			return extractedBackup{}, fmt.Errorf("memstore: backup entry %q is too large", name)
		}
		switch name {
		case backupManifestName:
			data, err := io.ReadAll(io.LimitReader(tr, maxBackupManifestSize+1))
			if err != nil {
				return extractedBackup{}, fmt.Errorf("memstore: read backup manifest: %w", err)
			}
			if int64(len(data)) > maxBackupManifestSize {
				return extractedBackup{}, fmt.Errorf("memstore: backup manifest is too large")
			}
			if err := json.Unmarshal(data, &manifest); err != nil {
				return extractedBackup{}, fmt.Errorf("memstore: decode backup manifest: %w", err)
			}
		case backupMemoryName, backupLedgerName:
			path := filepath.Join(dstDir, name)
			out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return extractedBackup{}, fmt.Errorf("memstore: create %s: %w", name, err)
			}
			hash := sha256.New()
			written, copyErr := io.Copy(io.MultiWriter(out, hash), io.LimitReader(tr, limit+1))
			closeErr := out.Close()
			if copyErr != nil {
				return extractedBackup{}, fmt.Errorf("memstore: extract %s: %w", name, copyErr)
			}
			if closeErr != nil {
				return extractedBackup{}, fmt.Errorf("memstore: close %s: %w", name, closeErr)
			}
			if written > limit {
				return extractedBackup{}, fmt.Errorf("memstore: backup entry %q is too large", name)
			}
			hashes[name] = hex.EncodeToString(hash.Sum(nil))
			sizes[name] = written
		default:
			return extractedBackup{}, fmt.Errorf("memstore: unexpected backup entry %q", name)
		}
	}
	tail, err := io.Copy(io.Discard, io.LimitReader(gz, (1<<20)+1))
	if err != nil {
		return extractedBackup{}, fmt.Errorf("memstore: verify backup gzip checksum: %w", err)
	}
	if tail > 1<<20 {
		return extractedBackup{}, fmt.Errorf("memstore: backup gzip trailing data exceeds limit")
	}
	if err := gz.Close(); err != nil {
		return extractedBackup{}, fmt.Errorf("memstore: close backup gzip: %w", err)
	}
	if !seen[backupManifestName] || !seen[backupMemoryName] || !seen[backupLedgerName] {
		return extractedBackup{}, fmt.Errorf("memstore: backup archive is incomplete")
	}
	if manifest.FormatVersion != backupFormatVersion {
		return extractedBackup{}, fmt.Errorf("memstore: unsupported backup format %d", manifest.FormatVersion)
	}
	if hashes[backupMemoryName] != manifest.MemorySHA256 || sizes[backupMemoryName] != manifest.MemorySize {
		return extractedBackup{}, fmt.Errorf("memstore: memory database checksum mismatch")
	}
	if hashes[backupLedgerName] != manifest.LedgerSHA256 || sizes[backupLedgerName] != manifest.LedgerSize {
		return extractedBackup{}, fmt.Errorf("memstore: forget ledger checksum mismatch")
	}
	return extractedBackup{Manifest: manifest}, nil
}

func verifyBackupContents(dir string, extracted extractedBackup, migrate bool) (LedgerSnapshotProof, error) {
	manifest := extracted.Manifest
	memoryPath := filepath.Join(dir, backupMemoryName)
	schemaVersion, err := inspectSQLiteSchema(memoryPath)
	if err != nil {
		return LedgerSnapshotProof{}, fmt.Errorf("memstore: backup memory db: %w", err)
	}
	if schemaVersion != manifest.SchemaVersion {
		return LedgerSnapshotProof{}, fmt.Errorf("memstore: backup schema %d does not match manifest %d", schemaVersion, manifest.SchemaVersion)
	}
	if schemaVersion != 3 && schemaVersion != CurrentSchemaVersion {
		return LedgerSnapshotProof{}, fmt.Errorf("memstore: unsupported backup schema version %d", schemaVersion)
	}
	if schemaVersion == 3 && !migrate {
		return LedgerSnapshotProof{}, fmt.Errorf("memstore: backup uses schema v3; retry with migrate enabled to upgrade it during restore")
	}
	if err := checkSQLiteIntegrity(memoryPath); err != nil {
		return LedgerSnapshotProof{}, fmt.Errorf("memstore: backup memory db integrity: %w", err)
	}
	ledgerPath := filepath.Join(dir, backupLedgerName)
	if err := checkSQLiteIntegrity(ledgerPath); err != nil {
		return LedgerSnapshotProof{}, fmt.Errorf("memstore: backup ledger integrity: %w", err)
	}
	ledgerSnap, err := ReadLedgerSnapshotFile(context.Background(), ledgerPath)
	if err != nil {
		return LedgerSnapshotProof{}, fmt.Errorf("memstore: backup ledger: %w", err)
	}
	if ledgerSnap.UUID != manifest.LedgerUUID || ledgerSnap.KeyID != manifest.LedgerKeyID {
		return LedgerSnapshotProof{}, fmt.Errorf("memstore: backup ledger identity does not match its manifest")
	}
	if manifest.PairingVersion > 0 {
		revision, err := readMemoryRevision(memoryPath)
		if err != nil {
			return LedgerSnapshotProof{}, fmt.Errorf("memstore: read backup memory revision: %w", err)
		}
		if revision != manifest.MemoryRevision {
			return LedgerSnapshotProof{}, fmt.Errorf("memstore: backup memory revision %d does not match manifest %d", revision, manifest.MemoryRevision)
		}
		if manifest.LedgerMaxSeq != ledgerSnap.MaxSeq || manifest.LedgerPending != ledgerSnap.Pending ||
			manifest.LedgerBlocked != ledgerSnap.Blocked || manifest.LedgerApplied != ledgerSnap.Applied ||
			manifest.LedgerObligationDigest != ledgerSnap.ObligationDigest {
			return LedgerSnapshotProof{}, fmt.Errorf("memstore: backup ledger does not match its pairing proof")
		}
	}
	if schemaVersion == CurrentSchemaVersion {
		if err := ValidateMemorySnapshot(context.Background(), memoryPath); err != nil {
			return LedgerSnapshotProof{}, err
		}
	}
	return ledgerSnap, nil
}

// verifyMemoryBackup reads a just-written archive back and verifies every
// checksum and database page before the file is reported as a usable backup.
func (s *Store) verifyMemoryBackup(archivePath string, migrate bool) (BackupManifest, LedgerSnapshotProof, error) {
	dir, err := os.MkdirTemp(BackupDirFor(s.path), ".verify-")
	if err != nil {
		return BackupManifest{}, LedgerSnapshotProof{}, err
	}
	defer os.RemoveAll(dir)
	extracted, err := extractBackupArchive(archivePath, dir)
	if err != nil {
		return BackupManifest{}, LedgerSnapshotProof{}, err
	}
	proof, err := verifyBackupContents(dir, extracted, migrate)
	if err != nil {
		return BackupManifest{}, LedgerSnapshotProof{}, err
	}
	return extracted.Manifest, proof, nil
}

// VerifyBackup fully validates one archive for the model tool's preview. It
// never stages or applies anything.
func (s *Store) VerifyBackup(ctx context.Context, archiveName string, migrate bool) (BackupInfo, error) {
	if s == nil || s.path == "" {
		return BackupInfo{}, fmt.Errorf("memstore: memory store unavailable")
	}
	backupDir := BackupDirFor(s.path)
	lock, err := acquireBackupGuard(ctx, s.path, backupLockTimeout, false)
	if err != nil {
		return BackupInfo{}, err
	}
	defer lock.Release()
	name := strings.TrimSpace(archiveName)
	if filepath.Base(name) != name || !strings.HasPrefix(name, backupFilePrefix) || !strings.HasSuffix(name, backupFileSuffix) {
		return BackupInfo{}, fmt.Errorf("memstore: invalid backup file name")
	}
	archivePath := filepath.Join(backupDir, name)
	stat, err := os.Stat(archivePath)
	if err != nil {
		return BackupInfo{}, fmt.Errorf("memstore: backup archive not found: %w", err)
	}
	manifest, proof, err := s.verifyMemoryBackup(archivePath, migrate)
	if err != nil {
		return BackupInfo{}, err
	}
	if err := s.checkRestoreLedgerFreshness(ctx, proof); err != nil {
		return BackupInfo{}, err
	}
	info := BackupInfo{
		Name:          name,
		Size:          stat.Size(),
		CreatedAt:     manifest.CreatedAt,
		SchemaVersion: manifest.SchemaVersion,
	}
	if manifest.WALBusy {
		info.Warning = "wal_checkpoint_busy: the archive is consistent, but the live WAL was not truncated"
	}
	return info, nil
}

func inspectSQLiteSchema(path string) (int, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var raw string
	if err := db.QueryRow(`SELECT value FROM meta WHERE key='schema_version'`).Scan(&raw); err != nil {
		return 0, err
	}
	var version int
	if _, err := fmt.Sscanf(raw, "%d", &version); err != nil {
		return 0, fmt.Errorf("memstore: invalid schema_version %q", raw)
	}
	return version, nil
}

func checkSQLiteIntegrity(path string) error {
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var result string
	if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("memstore: integrity_check returned %q", result)
	}
	return nil
}

func inspectBackupArchive(path string) (BackupInfo, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return BackupInfo{}, err
	}
	manifest, err := readBackupManifest(path)
	if err != nil {
		return BackupInfo{Name: filepath.Base(path), Size: stat.Size()}, err
	}
	info := BackupInfo{
		Name:          filepath.Base(path),
		Size:          stat.Size(),
		CreatedAt:     manifest.CreatedAt,
		SchemaVersion: manifest.SchemaVersion,
	}
	if manifest.WALBusy {
		info.Warning = "wal_checkpoint_busy: the archive is consistent, but the live WAL was not truncated"
	}
	return info, nil
}

func readBackupManifest(path string) (BackupManifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return BackupManifest{}, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return BackupManifest{}, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil {
		return BackupManifest{}, err
	}
	if filepath.Clean(hdr.Name) != backupManifestName {
		return BackupManifest{}, fmt.Errorf("memstore: backup manifest is not the first entry")
	}
	data, err := io.ReadAll(io.LimitReader(tr, maxBackupManifestSize+1))
	if err != nil {
		return BackupManifest{}, err
	}
	if int64(len(data)) > maxBackupManifestSize {
		return BackupManifest{}, fmt.Errorf("memstore: backup manifest is too large")
	}
	var manifest BackupManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return BackupManifest{}, err
	}
	if manifest.FormatVersion != backupFormatVersion {
		return BackupManifest{}, fmt.Errorf("memstore: unsupported backup format %d", manifest.FormatVersion)
	}
	return manifest, nil
}

func writeBackupArchive(path string, manifest []byte, files []string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("memstore: create backup archive: %w", err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	closeWithError := func(cause error) error {
		_ = tw.Close()
		_ = gz.Close()
		_ = f.Close()
		_ = os.Remove(path)
		return cause
	}
	writeEntry := func(name string, size int64, r io.Reader) error {
		hdr := &tar.Header{
			Name:     name,
			Mode:     0o600,
			Size:     size,
			Typeflag: tar.TypeReg,
			ModTime:  time.Now().UTC(),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err := io.Copy(tw, r)
		return err
	}
	if err := writeEntry(backupManifestName, int64(len(manifest)), strings.NewReader(string(manifest))); err != nil {
		return closeWithError(fmt.Errorf("memstore: write backup manifest: %w", err))
	}
	for _, file := range files {
		src, err := os.Open(file)
		if err != nil {
			return closeWithError(fmt.Errorf("memstore: open backup source: %w", err))
		}
		stat, err := src.Stat()
		if err != nil {
			_ = src.Close()
			return closeWithError(fmt.Errorf("memstore: stat backup source: %w", err))
		}
		err = writeEntry(filepath.Base(file), stat.Size(), src)
		_ = src.Close()
		if err != nil {
			return closeWithError(fmt.Errorf("memstore: write %s: %w", filepath.Base(file), err))
		}
	}
	if err := tw.Close(); err != nil {
		return closeWithError(fmt.Errorf("memstore: finalize backup tar: %w", err))
	}
	if err := gz.Close(); err != nil {
		return closeWithError(fmt.Errorf("memstore: finalize backup gzip: %w", err))
	}
	if err := f.Sync(); err != nil {
		return closeWithError(fmt.Errorf("memstore: sync backup archive: %w", err))
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("memstore: close backup archive: %w", err)
	}
	return nil
}

func nextBackupName(dir string) string {
	base := backupFilePrefix + time.Now().UTC().Format("20060102-150405")
	name := base + backupFileSuffix
	for i := 1; ; i++ {
		if _, err := os.Stat(filepath.Join(dir, name)); errors.Is(err, os.ErrNotExist) {
			return name
		}
		name = base + "-" + strconv.Itoa(i) + backupFileSuffix
	}
}

func rotateBackups(dir string, keep int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("memstore: rotate backups: %w", err)
	}
	names := backupNamesNewestFirst(entries)
	for len(names) > keep {
		oldest := names[len(names)-1]
		if err := os.Remove(filepath.Join(dir, oldest)); err != nil {
			return fmt.Errorf("memstore: rotate old backup %s: %w", oldest, err)
		}
		names = names[:len(names)-1]
	}
	return nil
}

// backupNamesNewestFirst sorts by modification time rather than by name:
// successive archives can share a one-second timestamp, and their disambiguating
// suffix does not sort chronologically.
func backupNamesNewestFirst(entries []os.DirEntry) []string {
	type timedName struct {
		name string
		mod  int64
	}
	items := make([]timedName, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, backupFilePrefix) || !strings.HasSuffix(name, backupFileSuffix) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		items = append(items, timedName{name: name, mod: info.ModTime().UnixNano()})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].mod == items[j].mod {
			return items[i].name > items[j].name
		}
		return items[i].mod > items[j].mod
	})
	names := make([]string, len(items))
	for i, item := range items {
		names[i] = item.name
	}
	return names
}

func fileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, fmt.Errorf("memstore: open %s: %w", filepath.Base(path), err)
	}
	defer f.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, f)
	if err != nil {
		return "", 0, fmt.Errorf("memstore: hash %s: %w", filepath.Base(path), err)
	}
	return hex.EncodeToString(hash.Sum(nil)), size, nil
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("memstore: open restore archive: %w", err)
	}
	defer in.Close()
	tmp := dst + ".tmp-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("memstore: create staged restore: %w", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("memstore: stage restore archive: %w", err)
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("memstore: sync staged restore: %w", err)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("memstore: close staged restore: %w", err)
	}
	// Windows cannot rename over an existing file; the staged name is derived
	// from the archive checksum, so replacing a previous request is expected.
	_ = os.Remove(dst)
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("memstore: publish staged restore: %w", err)
	}
	return nil
}

func writePendingRestore(memoryDir string, pending pendingRestore) error {
	data, err := json.MarshalIndent(pending, "", "  ")
	if err != nil {
		return fmt.Errorf("memstore: encode restore intent: %w", err)
	}
	finalPath := filepath.Join(memoryDir, restorePendingName)
	tmp := finalPath + ".tmp-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("memstore: write restore intent: %w", err)
	}
	_ = os.Remove(finalPath)
	if err := os.Rename(tmp, finalPath); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("memstore: publish restore intent: %w", err)
	}
	return nil
}

func readPendingRestore(memoryDir string) (*pendingRestore, error) {
	data, err := os.ReadFile(filepath.Join(memoryDir, restorePendingName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("memstore: read restore intent: %w", err)
	}
	var pending pendingRestore
	if err := json.Unmarshal(data, &pending); err != nil {
		return nil, fmt.Errorf("memstore: decode restore intent: %w", err)
	}
	if pending.Version != backupFormatVersion {
		return nil, fmt.Errorf("memstore: unsupported restore intent version %d", pending.Version)
	}
	return &pending, nil
}

func pruneStagedRestores(dir, keep string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || name == keep || !strings.HasPrefix(name, stagedRestorePrefix) || !strings.HasSuffix(name, backupFileSuffix) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, name))
	}
}

func prunePreRestoreDirs(dir, keep string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() && strings.HasPrefix(name, preRestorePrefix) && name != keep {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		_ = os.RemoveAll(filepath.Join(dir, name))
	}
}

func restoreTargets(dbPath string) []string {
	targets := []string{dbPath, dbPath + "-wal", dbPath + "-shm"}
	ledgerPath := LedgerPathFor(dbPath)
	targets = append(targets, ledgerPath, ledgerPath+"-wal", ledgerPath+"-shm")
	return targets
}

func moveRestoreTargetsToRollback(dbPath, rollbackDir string) error {
	type movedFile struct{ src, dst string }
	moved := make([]movedFile, 0, 6)
	undo := func() {
		for i := len(moved) - 1; i >= 0; i-- {
			_ = os.Rename(moved[i].dst, moved[i].src)
		}
	}
	for _, path := range restoreTargets(dbPath) {
		if _, err := os.Stat(path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			undo()
			return fmt.Errorf("memstore: inspect restore target: %w", err)
		}
		dst := filepath.Join(rollbackDir, filepath.Base(path))
		if err := os.Rename(path, dst); err != nil {
			undo()
			return fmt.Errorf("memstore: move restore target to rollback: %w", err)
		}
		moved = append(moved, movedFile{src: path, dst: dst})
	}
	return nil
}

func installRestoreFiles(dbPath, srcDir string) error {
	dbDst := dbPath
	ledgerDst := LedgerPathFor(dbPath)
	if err := os.Rename(filepath.Join(srcDir, backupMemoryName), dbDst); err != nil {
		return fmt.Errorf("memstore: install memory database: %w", err)
	}
	if err := os.Rename(filepath.Join(srcDir, backupLedgerName), ledgerDst); err != nil {
		return fmt.Errorf("memstore: install forget ledger: %w", err)
	}
	for _, path := range []string{dbDst, ledgerDst} {
		if err := os.Chmod(path, 0o600); err != nil {
			return fmt.Errorf("memstore: chmod restored file: %w", err)
		}
	}
	return nil
}

// rollbackInstall restores the pre-restore files after a failed install or
// migration. It is deliberately best-effort per file but reports any failure so
// the caller never claims a safe rollback that did not happen.
func rollbackInstall(dbPath, rollbackDir string) error {
	var firstErr error
	for _, path := range restoreTargets(dbPath) {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	for _, path := range restoreTargets(dbPath) {
		src := filepath.Join(rollbackDir, filepath.Base(path))
		if _, err := os.Stat(src); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if err := os.Rename(src, path); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
