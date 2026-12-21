package statebackup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/fileutil"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/memstore"
	"github.com/sipeed/picoclaw/pkg/resourcelock"
)

// DisasterRestoreConfirmation is the explicit owner phrase required to replace
// an installation whose active ledger cannot be compared with the archive.
const DisasterRestoreConfirmation = "REPLACE-UNVERIFIED-FULL-INSTALL"

// RequestFullRestore validates an archive, stages a private copy and records a
// pending full restore. Nothing in the live installation is replaced here.
func RequestFullRestore(
	ctx context.Context,
	opts BackupOptions,
	archiveName string,
	migrate bool,
) (RestoreStatus, error) {
	return requestFullRestore(ctx, opts, archiveName, migrate, false)
}

// RequestDisasterFullRestore is the explicit owner-only disaster path. It
// requires the exact confirmation phrase, still verifies the archive itself,
// and isolates the old installation in the pre-restore rollback directory.
func RequestDisasterFullRestore(
	ctx context.Context,
	opts BackupOptions,
	archiveName string,
	migrate bool,
	confirm string,
) (RestoreStatus, error) {
	if strings.TrimSpace(confirm) != DisasterRestoreConfirmation {
		return RestoreStatus{}, fmt.Errorf("statebackup: disaster restore requires the exact confirmation phrase")
	}
	return requestFullRestore(ctx, opts, archiveName, migrate, true)
}

func requestFullRestore(
	ctx context.Context,
	opts BackupOptions,
	archiveName string,
	migrate, allowUnverified bool,
) (RestoreStatus, error) {
	if strings.TrimSpace(opts.Home) == "" || strings.TrimSpace(opts.ConfigPath) == "" ||
		strings.TrimSpace(opts.Workspace) == "" {
		return RestoreStatus{}, fmt.Errorf("statebackup: home, config path and workspace are required")
	}
	home := filepath.Clean(opts.Home)
	name := strings.TrimSpace(archiveName)
	if filepath.Base(name) != name || !strings.HasPrefix(name, backupPrefix) || !strings.HasSuffix(name, backupSuffix) {
		return RestoreStatus{}, fmt.Errorf("statebackup: invalid archive name")
	}
	backupDir := backupDirFor(home)
	lock, err := acquireFullOperationLock(
		ctx,
		home,
		opts.ConfigPath,
		opts.Workspace,
		opts.MemoryDBPath,
		restoreLockWait,
		false,
	)
	if err != nil {
		return RestoreStatus{}, err
	}
	defer lock.Release()
	archivePath := filepath.Join(backupDir, name)
	if _, err := os.Stat(archivePath); err != nil {
		return RestoreStatus{}, fmt.Errorf("statebackup: archive not found: %w", err)
	}
	if pending, err := readMemoryPending(opts.Workspace, opts.MemoryDBPath); err != nil {
		return RestoreStatus{}, err
	} else if pending {
		return RestoreStatus{}, fmt.Errorf(
			"statebackup: cancel the pending memory restore before queuing a full restore",
		)
	}
	verifyDir, err := os.MkdirTemp(backupDir, ".full-verify-")
	if err != nil {
		return RestoreStatus{}, err
	}
	defer os.RemoveAll(verifyDir)
	if _, err := extractAndVerify(ctx, archivePath, verifyDir); err != nil {
		return RestoreStatus{}, err
	}
	if !allowUnverified {
		if err := checkFullLedgerFreshness(ctx, verifyDir, opts.Workspace, opts.MemoryDBPath); err != nil {
			return RestoreStatus{}, err
		}
	}
	sha, size, err := fileHash(archivePath)
	if err != nil {
		return RestoreStatus{}, err
	}
	staged := filepath.Join(home, stagedName)
	if err := copyFileAtomic(archivePath, staged); err != nil {
		return RestoreStatus{}, err
	}
	pending := pendingRestore{
		Version:               formatVersion,
		Archive:               stagedName,
		OriginalName:          name,
		SHA256:                sha,
		ArchiveSize:           size,
		ConfigPath:            opts.ConfigPath,
		TargetWorkspace:       opts.Workspace,
		MemoryDBPath:          portableMemoryDBPath(opts.Workspace, opts.MemoryDBPath),
		Migrate:               migrate,
		AllowUnverifiedLedger: allowUnverified,
		RequestedAt:           time.Now().UTC().Format(time.RFC3339),
	}
	if err := writePending(home, pending); err != nil {
		return RestoreStatus{}, err
	}
	return RestoreStatus{
		Pending:          true,
		ArchiveName:      name,
		ArchiveSize:      size,
		SHA256:           sha,
		RequestedAt:      pending.RequestedAt,
		TargetWorkspace:  opts.Workspace,
		Migrate:          migrate,
		UnverifiedLedger: allowUnverified,
		RestartRequired:  true,
	}, nil
}

// FullRestoreStatusFor reports a queued full restore without touching the
// installation.
func FullRestoreStatusFor(home string) (RestoreStatus, error) {
	pending, err := readPending(home)
	if err != nil || pending == nil {
		return RestoreStatus{}, err
	}
	size := pending.ArchiveSize
	if size == 0 {
		if stat, statErr := os.Stat(filepath.Join(home, pending.Archive)); statErr == nil {
			size = stat.Size()
		}
	}
	return RestoreStatus{
		Pending:          true,
		ArchiveName:      pending.OriginalName,
		ArchiveSize:      size,
		SHA256:           pending.SHA256,
		RequestedAt:      pending.RequestedAt,
		TargetWorkspace:  pending.TargetWorkspace,
		Migrate:          pending.Migrate,
		UnverifiedLedger: pending.AllowUnverifiedLedger,
		RestartRequired:  true,
	}, nil
}

// CancelFullRestore removes a queued full restore and its staged archive.
func CancelFullRestore(home string) error {
	lock, err := resourcelock.Acquire(context.Background(), fullLockDir(home), 5*time.Second,
		resourcelock.PathSpec(filepath.Join(home, backupDirName), resourcelock.Exclusive),
		resourcelock.PathSpec(home, resourcelock.Shared))
	if err != nil {
		return fmt.Errorf("statebackup: another full backup or restore is running: %w", err)
	}
	defer lock.Release()
	if err := os.Remove(filepath.Join(home, pendingName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	_ = os.Remove(filepath.Join(home, stagedName))
	return nil
}

// ApplyPendingFullRestore installs a queued full archive. Call it before the
// configuration is loaded: the archive may replace config.json and .security.yml.
func ApplyPendingFullRestore(ctx context.Context, home, configPath string) (RestoreReport, error) {
	home = filepath.Clean(home)
	if strings.TrimSpace(configPath) == "" {
		configPath = filepath.Join(home, "config.json")
	}
	pending, err := readPending(home)
	if err != nil {
		return RestoreReport{}, err
	}
	if pending == nil {
		return RestoreReport{}, nil
	}
	targetWorkspace := resolveTargetWorkspace(home, pending.TargetWorkspace)
	restoreDBPath := memstore.ResolveDBPath(targetWorkspace, pending.MemoryDBPath)
	acquireRestoreLock := func(workspace, dbPath string) (*resourcelock.Handle, error) {
		handle, lockErr := resourcelock.Acquire(ctx, fullLockDir(home), restoreLockWait,
			resourcelock.PathSpec(home, resourcelock.Exclusive),
			resourcelock.PathSpec(filepath.Join(home, backupDirName), resourcelock.Exclusive),
			resourcelock.PathSpec(configPath, resourcelock.Exclusive),
			resourcelock.PathSpec(workspace, resourcelock.Exclusive),
			resourcelock.PathSpec(filepath.Dir(dbPath), resourcelock.Exclusive),
			resourcelock.PathSpec(dbPath, resourcelock.Exclusive),
		)
		if lockErr != nil {
			return nil, fmt.Errorf("statebackup: another full backup or restore is running: %w", lockErr)
		}
		return handle, nil
	}
	restoreLock, err := acquireRestoreLock(targetWorkspace, restoreDBPath)
	if err != nil {
		return RestoreReport{}, err
	}
	defer func() {
		if restoreLock != nil {
			restoreLock.Release()
		}
	}()
	// Re-read under the lock: another process may have consumed or updated the request.
	pending, err = readPending(home)
	if err != nil {
		return RestoreReport{}, err
	}
	if pending == nil {
		return RestoreReport{}, nil
	}
	nextWorkspace := resolveTargetWorkspace(home, pending.TargetWorkspace)
	nextDBPath := memstore.ResolveDBPath(nextWorkspace, pending.MemoryDBPath)
	if nextWorkspace != targetWorkspace || nextDBPath != restoreDBPath {
		restoreLock.Release()
		restoreLock = nil
		targetWorkspace, restoreDBPath = nextWorkspace, nextDBPath
		restoreLock, err = acquireRestoreLock(targetWorkspace, restoreDBPath)
		if err != nil {
			return RestoreReport{}, err
		}
		pending, err = readPending(home)
		if err != nil {
			return RestoreReport{}, err
		}
		if pending == nil {
			return RestoreReport{}, nil
		}
	}
	configWriteLock, err := config.AcquireConfigLock(ctx, configPath, resourcelock.Exclusive, restoreLockWait)
	if err != nil {
		return RestoreReport{}, fmt.Errorf("statebackup: wait for config writer before restore: %w", err)
	}
	defer configWriteLock.Release()
	removeApplyTempDirs(home)
	staged := filepath.Join(home, filepath.Base(pending.Archive))
	if filepath.Base(pending.Archive) != pending.Archive || pending.Archive != stagedName {
		return RestoreReport{}, fmt.Errorf("statebackup: invalid staged archive")
	}
	sha, _, err := fileHash(staged)
	if err != nil {
		return RestoreReport{}, fmt.Errorf("statebackup: read staged archive: %w", err)
	}
	if sha != pending.SHA256 {
		return RestoreReport{}, fmt.Errorf("statebackup: staged archive checksum mismatch")
	}
	tmpDir, err := os.MkdirTemp(home, ".full-restore-apply-")
	if err != nil {
		return RestoreReport{}, err
	}
	defer os.RemoveAll(tmpDir)
	manifest, err := extractAndVerify(ctx, staged, tmpDir)
	if err != nil {
		return RestoreReport{}, err
	}
	unverifiedReplacement := pending.AllowUnverifiedLedger
	if !unverifiedReplacement {
		if err := checkFullLedgerFreshness(ctx, tmpDir, targetWorkspace, pending.MemoryDBPath); err != nil {
			return RestoreReport{}, err
		}
	}
	if err := validateExtractedConfig(tmpDir, manifest); err != nil {
		return RestoreReport{}, err
	}

	stamp := time.Now().UTC().Format("20060102-150405")
	rollbackDir := filepath.Join(backupDirFor(home), preRestorePrefix+stamp)
	for i := 1; ; i++ {
		if _, statErr := os.Stat(rollbackDir); errors.Is(statErr, os.ErrNotExist) {
			break
		}
		rollbackDir = filepath.Join(backupDirFor(home), preRestorePrefix+stamp+"-"+strconv.Itoa(i))
	}
	if err := os.MkdirAll(rollbackDir, 0o700); err != nil {
		return RestoreReport{}, err
	}
	if err := moveCurrentInstall(home, configPath, targetWorkspace, rollbackDir); err != nil {
		return RestoreReport{}, err
	}
	installed, err := installExtracted(home, configPath, targetWorkspace, tmpDir, manifest)
	if err != nil {
		if rbErr := rollbackFull(home, configPath, targetWorkspace, rollbackDir, installed); rbErr != nil {
			return RestoreReport{}, fmt.Errorf("%w; rollback failed: %v", err, rbErr)
		}
		return RestoreReport{}, err
	}
	if err := rewriteWorkspaceConfig(configPath, home, targetWorkspace, pending.TargetWorkspace); err != nil {
		if rbErr := rollbackFull(home, configPath, targetWorkspace, rollbackDir, installed); rbErr != nil {
			return RestoreReport{}, fmt.Errorf("%w; rollback failed: %v", err, rbErr)
		}
		return RestoreReport{}, err
	}
	cfg, err := config.LoadConfigUnlocked(configPath)
	if err != nil {
		restoreErr := fmt.Errorf("statebackup: restored config is invalid: %w", err)
		if rbErr := rollbackFull(home, configPath, targetWorkspace, rollbackDir, installed); rbErr != nil {
			return RestoreReport{}, fmt.Errorf("%w; rollback failed: %v", restoreErr, rbErr)
		}
		return RestoreReport{}, restoreErr
	}
	if filepath.Clean(cfg.Agents.Defaults.Workspace) != filepath.Clean(targetWorkspace) {
		restoreErr := fmt.Errorf(
			"statebackup: restored config workspace = %q, want %q (check PICOCLAW_HOME)",
			cfg.Agents.Defaults.Workspace,
			targetWorkspace,
		)
		if rbErr := rollbackFull(home, configPath, targetWorkspace, rollbackDir, installed); rbErr != nil {
			return RestoreReport{}, fmt.Errorf("%w; rollback failed: %v", restoreErr, rbErr)
		}
		return RestoreReport{}, restoreErr
	}
	health, migrated, err := validateRestoredMemory(ctx, cfg, targetWorkspace, pending.Migrate)
	if err != nil {
		if rbErr := rollbackFull(home, configPath, targetWorkspace, rollbackDir, installed); rbErr != nil {
			return RestoreReport{}, fmt.Errorf("%w; rollback failed: %v", err, rbErr)
		}
		return RestoreReport{}, err
	}
	if err := os.Remove(filepath.Join(home, pendingName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return RestoreReport{}, err
	}
	_ = os.Remove(staged)
	removeApplyTempDirs(home)
	pruneRollbacks(backupDirFor(home), filepath.Base(rollbackDir))
	report := RestoreReport{
		Applied:                     true,
		ArchiveName:                 pending.OriginalName,
		RestoredAt:                  time.Now().UTC().Format(time.RFC3339),
		RollbackDir:                 filepath.Base(rollbackDir),
		ConfigPath:                  configPath,
		Workspace:                   targetWorkspace,
		Migrated:                    migrated,
		UnverifiedLedgerReplacement: unverifiedReplacement,
		Health:                      health,
	}
	if err := writeLastReport(home, report); err != nil {
		report.Warning = "write last restore report failed: " + err.Error()
		logger.WarnCF("statebackup", "failed to write last full restore report", map[string]any{
			"error": err.Error(),
		})
	}
	return report, nil
}

func portableMemoryDBPath(workspace, dbPath string) string {
	if !filepath.IsAbs(dbPath) {
		return dbPath
	}
	if rel, err := filepath.Rel(
		workspace,
		dbPath,
	); err == nil && rel != ".." &&
		!strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return filepath.ToSlash(rel)
	}
	return dbPath
}

func resolveTargetWorkspace(home, requested string) string {
	requested = filepath.Clean(requested)
	backupDir := backupDirFor(home)
	volumeRoot := filepath.VolumeName(requested) + string(os.PathSeparator)
	if requested == home || requested == backupDir || requested == string(os.PathSeparator) ||
		requested == volumeRoot ||
		strings.HasPrefix(requested, backupDir+string(os.PathSeparator)) {
		return filepath.Join(home, "workspace")
	}
	if rel, err := filepath.Rel(
		home,
		requested,
	); err == nil && rel != ".." &&
		!strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		first := strings.SplitN(filepath.ToSlash(rel), "/", 2)[0]
		switch first {
		case "logs", "cache", "runtime-user-env", "backups", "skills", "state":
			return filepath.Join(home, "workspace")
		}
	}
	if requested != "" && requested != "." {
		// Same-machine restores keep a custom workspace path. A path that no
		// longer exists is assumed to belong to the old machine, so the archive
		// is relocated under the new PICOCLAW_HOME.
		if info, err := os.Stat(requested); err == nil && info.IsDir() {
			if link, linkErr := os.Lstat(requested); linkErr == nil && link.Mode()&os.ModeSymlink != 0 {
				return filepath.Join(home, "workspace")
			}
			return requested
		}
		if rel, err := filepath.Rel(
			home,
			requested,
		); err == nil && rel != ".." &&
			!strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return requested
		}
	}
	return filepath.Join(home, "workspace")
}

// checkFullLedgerFreshness resolves the ledger from the archive's own config
// and compares it with the active installation. A full restore replaces the
// entire installation, so an older or unprovable ledger must be rejected before
// any file is moved.
func checkFullLedgerFreshness(ctx context.Context, tmpDir, targetWorkspace, memoryDBPath string) error {
	dbPath, ledgerPath, hasMemory, err := archiveMemoryPaths(tmpDir)
	if err != nil {
		return err
	}
	if !hasMemory {
		return nil
	}
	if !fileExists(dbPath) || !fileExists(ledgerPath) {
		return fmt.Errorf("statebackup: archive memory database and forget ledger must be paired")
	}
	archiveSnap, err := memstore.ReadLedgerSnapshotFile(ctx, ledgerPath)
	if err != nil {
		return fmt.Errorf("statebackup: archive forget ledger: %w", err)
	}
	targetDB := memstore.ResolveDBPath(targetWorkspace, memoryDBPath)
	if _, err := memstore.ValidateRestoreLedgerAgainstActive(ctx, targetDB, archiveSnap); err != nil {
		return fmt.Errorf("statebackup: %w", err)
	}
	return nil
}

func validateExtractedConfig(tmpDir string, _ Manifest) error {
	path := filepath.Join(tmpDir, "home", "config.json")
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("statebackup: archive is missing home/config.json")
	}
	return nil
}

const rollbackManifestName = "rollback-manifest.json"

type rollbackMove struct {
	OriginalPath string `json:"original_path"`
	RollbackPath string `json:"rollback_path"`
	Kind         string `json:"kind"`
}

type rollbackManifest struct {
	Version int            `json:"version"`
	Moves   []rollbackMove `json:"moves"`
}

func writeRollbackManifest(dir string, manifest rollbackManifest) error {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteFileAtomic(filepath.Join(dir, rollbackManifestName), data, 0o600)
}

func readRollbackManifest(dir string) (rollbackManifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, rollbackManifestName))
	if err != nil {
		return rollbackManifest{}, err
	}
	var manifest rollbackManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return rollbackManifest{}, err
	}
	if manifest.Version != 1 {
		return rollbackManifest{}, fmt.Errorf("statebackup: unsupported rollback manifest version %d", manifest.Version)
	}
	return manifest, nil
}

func pathWithin(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}

func moveCurrentInstall(home, configPath, workspace, rollbackDir string) error {
	paths := []string{
		configPath,
		filepath.Join(filepath.Dir(configPath), ".security.yml"),
		filepath.Join(home, "launcher-auth.db"),
		filepath.Join(home, "model_catalogs.json"),
		filepath.Join(home, "skills"),
		filepath.Join(home, "state"),
		workspace,
	}
	existing := make([]string, 0, len(paths))
	for _, path := range paths {
		path = filepath.Clean(path)
		if _, err := os.Lstat(path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return err
		}
		existing = append(existing, path)
	}
	for i := 0; i < len(existing); i++ {
		for j := i + 1; j < len(existing); j++ {
			if existing[i] == existing[j] || pathWithin(existing[i], existing[j]) ||
				pathWithin(existing[j], existing[i]) {
				return fmt.Errorf("statebackup: restore paths overlap: %s and %s", existing[i], existing[j])
			}
		}
		if pathWithin(existing[i], rollbackDir) || pathWithin(rollbackDir, existing[i]) {
			return fmt.Errorf("statebackup: rollback directory overlaps restore target %s", existing[i])
		}
		same, err := sameFilesystem(existing[i], rollbackDir)
		if err != nil {
			return err
		}
		if !same {
			return fmt.Errorf("statebackup: cannot move %s to rollback across filesystems", existing[i])
		}
	}
	manifest := rollbackManifest{Version: 1}
	if err := writeRollbackManifest(rollbackDir, manifest); err != nil {
		return fmt.Errorf("statebackup: write rollback manifest: %w", err)
	}
	undo := func() error {
		var firstErr error
		for i := len(manifest.Moves) - 1; i >= 0; i-- {
			move := manifest.Moves[i]
			if err := os.MkdirAll(filepath.Dir(move.OriginalPath), 0o700); err != nil && firstErr == nil {
				firstErr = err
				continue
			}
			if err := os.Rename(move.RollbackPath, move.OriginalPath); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if firstErr == nil {
			_ = os.Remove(filepath.Join(rollbackDir, rollbackManifestName))
		}
		return firstErr
	}
	for i, path := range existing {
		info, err := os.Lstat(path)
		if err != nil {
			if rbErr := undo(); rbErr != nil {
				return fmt.Errorf("%w; rollback failed: %v", err, rbErr)
			}
			return err
		}
		rel, err := filepath.Rel(home, path)
		var dst string
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			dst = filepath.Join(rollbackDir, rel)
		} else {
			dst = filepath.Join(rollbackDir, "external", fmt.Sprintf("%d-%s", i, filepath.Base(path)))
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			if rbErr := undo(); rbErr != nil {
				return fmt.Errorf("%w; rollback failed: %v", err, rbErr)
			}
			return err
		}
		if err := os.Rename(path, dst); err != nil {
			if rbErr := undo(); rbErr != nil {
				return fmt.Errorf("statebackup: move %s to rollback: %w; rollback failed: %v", path, err, rbErr)
			}
			return fmt.Errorf("statebackup: move %s to rollback: %w", path, err)
		}
		kind := "file"
		if info.IsDir() {
			kind = "dir"
		}
		manifest.Moves = append(manifest.Moves, rollbackMove{OriginalPath: path, RollbackPath: dst, Kind: kind})
		if err := writeRollbackManifest(rollbackDir, manifest); err != nil {
			if rbErr := undo(); rbErr != nil {
				return fmt.Errorf("statebackup: record rollback move: %w; rollback failed: %v", err, rbErr)
			}
			return fmt.Errorf("statebackup: record rollback move: %w", err)
		}
	}
	return nil
}

func installExtracted(home, configPath, workspace, tmpDir string, manifest Manifest) ([]string, error) {
	installed := make([]string, 0, len(manifest.Files))
	for _, file := range manifest.Files {
		src := filepath.Join(tmpDir, filepath.FromSlash(file.Path))
		var dst string
		switch {
		case file.Path == "home/config.json":
			dst = configPath
		case file.Path == "home/.security.yml":
			dst = filepath.Join(filepath.Dir(configPath), ".security.yml")
		case strings.HasPrefix(file.Path, "home/"):
			dst = filepath.Join(home, filepath.FromSlash(strings.TrimPrefix(file.Path, "home/")))
		case strings.HasPrefix(file.Path, "workspace/"):
			dst = filepath.Join(workspace, filepath.FromSlash(strings.TrimPrefix(file.Path, "workspace/")))
		default:
			return installed, fmt.Errorf("statebackup: unexpected path %q", file.Path)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return installed, err
		}
		mode := os.FileMode(file.Mode).Perm()
		if mode == 0 || file.Path == "home/config.json" || file.Path == "home/.security.yml" ||
			strings.HasSuffix(strings.ToLower(file.Path), ".db") {
			mode = 0o600
		}
		if err := copyFile(src, dst, mode); err != nil {
			return installed, err
		}
		installed = append(installed, dst)
	}
	return installed, nil
}

func rewriteWorkspaceConfig(configPath, home, workspace, sourceWorkspace string) error {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return err
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return err
	}
	agents, _ := root["agents"].(map[string]any)
	defaults, _ := agents["defaults"].(map[string]any)
	if defaults == nil {
		defaults = map[string]any{}
		if agents == nil {
			agents = map[string]any{}
			root["agents"] = agents
		}
		agents["defaults"] = defaults
	}
	oldWorkspace := sourceWorkspace
	if raw, ok := defaults["workspace"].(string); ok && filepath.IsAbs(raw) {
		oldWorkspace = raw
	}
	value := workspace
	if rel, relErr := filepath.Rel(
		home,
		workspace,
	); relErr == nil && rel != ".." &&
		!strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		value = filepath.ToSlash(rel)
	}
	defaults["workspace"] = value
	if memory, ok := root["memory"].(map[string]any); ok && oldWorkspace != "" {
		for _, key := range []string{"db_path", "ledger_path"} {
			if raw, ok := memory[key].(string); ok && filepath.IsAbs(raw) {
				if rel, relErr := filepath.Rel(
					oldWorkspace,
					raw,
				); relErr == nil && rel != ".." &&
					!strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
					memory[key] = filepath.ToSlash(rel)
				}
			}
		}
	}
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteFileAtomic(configPath, append(out, '\n'), 0o600)
}

func validateRestoredMemory(
	ctx context.Context,
	cfg *config.Config,
	targetWorkspace string,
	migrate bool,
) (*memstore.RestoreHealth, bool, error) {
	dbPath := memstore.ResolveDBPath(targetWorkspace, cfg.Memory.DBPath)
	if _, err := os.Stat(dbPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	schema, err := memstore.SchemaVersionAt(dbPath)
	if err != nil {
		return nil, false, fmt.Errorf("statebackup: inspect restored memory schema: %w", err)
	}
	migrated := false
	if schema == 3 {
		if !migrate {
			return nil, false, fmt.Errorf("statebackup: restored memory uses schema v3; retry with migrate enabled")
		}
		store, err := memstore.Open(dbPath)
		if err != nil {
			return nil, false, fmt.Errorf("statebackup: open restored memory database: %w", err)
		}
		_, migrateErr := store.ApplyMigration(ctx)
		closeErr := store.Close()
		if migrateErr != nil {
			return nil, false, fmt.Errorf("statebackup: migrate restored memory: %w", migrateErr)
		}
		if closeErr != nil {
			return nil, false, fmt.Errorf("statebackup: close restored memory: %w", closeErr)
		}
		migrated = true
	}
	health, err := memstore.InspectRestoredMemory(ctx, dbPath)
	if err != nil {
		return health, migrated, err
	}
	return health, migrated, nil
}

func rollbackFull(home, configPath, workspace, rollbackDir string, installed []string) error {
	manifest, manifestErr := readRollbackManifest(rollbackDir)
	if manifestErr != nil {
		return fmt.Errorf(
			"statebackup: rollback aborted because manifest is unreadable (originals preserved in %s): %w",
			rollbackDir,
			manifestErr,
		)
	}
	var firstErr error
	for i := len(installed) - 1; i >= 0; i-- {
		if err := os.Remove(installed[i]); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	if err := os.RemoveAll(workspace); err != nil && firstErr == nil {
		firstErr = err
	}
	if err := os.Remove(configPath); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
		firstErr = err
	}
	if err := os.Remove(
		filepath.Join(filepath.Dir(configPath), ".security.yml"),
	); err != nil && !errors.Is(err, os.ErrNotExist) &&
		firstErr == nil {
		firstErr = err
	}
	for _, name := range []string{"launcher-auth.db", "model_catalogs.json", "skills", "state"} {
		if err := os.RemoveAll(filepath.Join(home, name)); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	for i := len(manifest.Moves) - 1; i >= 0; i-- {
		move := manifest.Moves[i]
		if err := os.MkdirAll(filepath.Dir(move.OriginalPath), 0o700); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if err := os.Rename(move.RollbackPath, move.OriginalPath); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if _, err := os.Lstat(move.OriginalPath); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return fmt.Errorf("statebackup: rollback incomplete (originals preserved in %s): %w", rollbackDir, firstErr)
	}
	return nil
}

func pruneRollbacks(dir, keep string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	names := make([]string, 0)
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), preRestorePrefix) && entry.Name() != keep {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		_ = os.RemoveAll(filepath.Join(dir, name))
	}
}

func writePending(home string, pending pendingRestore) error {
	data, err := json.MarshalIndent(pending, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteFileAtomic(filepath.Join(home, pendingName), data, 0o600)
}

func readPending(home string) (*pendingRestore, error) {
	data, err := os.ReadFile(filepath.Join(home, pendingName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var pending pendingRestore
	if err := json.Unmarshal(data, &pending); err != nil {
		return nil, err
	}
	if pending.Version != formatVersion {
		return nil, fmt.Errorf("statebackup: unsupported pending version %d", pending.Version)
	}
	return &pending, nil
}

func writeLastReport(home string, report RestoreReport) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteFileAtomic(filepath.Join(home, lastReportName), data, 0o600)
}

// LastReport returns the most recent applied full restore.
func LastReport(home string) (*RestoreReport, error) {
	data, err := os.ReadFile(filepath.Join(home, lastReportName))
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

func removeApplyTempDirs(home string) {
	entries, err := os.ReadDir(home)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), ".full-restore-apply-") {
			_ = os.RemoveAll(filepath.Join(home, entry.Name()))
		}
	}
}

func readMemoryPending(workspace, memoryDBPath string) (bool, error) {
	path := filepath.Join(filepath.Dir(memstore.ResolveDBPath(workspace, memoryDBPath)), "restore-pending.json")
	if _, err := os.Stat(path); err == nil {
		return true, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	return false, nil
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
