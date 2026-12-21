package memstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/logger"
)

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
func (s *Store) RequestDisasterRestore(
	ctx context.Context,
	archiveName string,
	migrate bool,
	confirm string,
) (RestoreStatus, error) {
	if strings.TrimSpace(confirm) != DisasterRestoreConfirmation {
		return RestoreStatus{}, fmt.Errorf("memstore: disaster restore requires the exact confirmation phrase")
	}
	return s.requestRestore(ctx, archiveName, migrate, true)
}

func (s *Store) requestRestore(
	ctx context.Context,
	archiveName string,
	migrate, allowUnverified bool,
) (RestoreStatus, error) {
	if s == nil || s.path == "" {
		return RestoreStatus{}, fmt.Errorf("memstore: memory store unavailable")
	}
	backupMu.Lock()
	defer backupMu.Unlock()

	name := strings.TrimSpace(archiveName)
	if filepath.Base(name) != name || !strings.HasPrefix(name, backupFilePrefix) ||
		!strings.HasSuffix(name, backupFileSuffix) {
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
		return RestoreReport{}, fmt.Errorf(
			"memstore: cannot restore while the memory store is open; restart the process first",
		)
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
	var ledgerReplaced bool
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
				return RestoreReport{}, fmt.Errorf(
					"memstore: open restored v3 database: %w; rollback failed: %v",
					openErr,
					rbErr,
				)
			}
			return RestoreReport{}, fmt.Errorf("memstore: open restored v3 database: %w", openErr)
		}
		_, migrateErr := st.ApplyMigration(ctx)
		closeErr := st.Close()
		if migrateErr != nil || closeErr != nil {
			rbErr := rollbackInstall(dbPath, rollbackDir)
			if migrateErr != nil {
				if rbErr != nil {
					return RestoreReport{}, fmt.Errorf(
						"memstore: migrate restored database: %w; rollback failed: %v",
						migrateErr,
						rbErr,
					)
				}
				return RestoreReport{}, fmt.Errorf("memstore: migrate restored database: %w", migrateErr)
			}
			if rbErr != nil {
				return RestoreReport{}, fmt.Errorf(
					"memstore: close restored database: %w; rollback failed: %v",
					closeErr,
					rbErr,
				)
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
		if entry.IsDir() &&
			(strings.HasPrefix(name, ".restore-verify-") || strings.HasPrefix(name, ".restore-apply-") || strings.HasPrefix(name, ".verify-")) {
			_ = os.RemoveAll(filepath.Join(backupDir, name))
		}
	}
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
		if entry.IsDir() || name == keep || !strings.HasPrefix(name, stagedRestorePrefix) ||
			!strings.HasSuffix(name, backupFileSuffix) {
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
	targets := make([]string, 0, 6)
	targets = append(targets, dbPath, dbPath+"-wal", dbPath+"-shm")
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
