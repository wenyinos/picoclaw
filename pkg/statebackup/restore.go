package statebackup

import (
	"context"
	"database/sql"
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
	"github.com/sipeed/picoclaw/pkg/memstore"
)

// RequestFullRestore validates an archive, stages a private copy and records a
// pending full restore. Nothing in the live installation is replaced here.
func RequestFullRestore(ctx context.Context, opts BackupOptions, archiveName string, migrate bool) (RestoreStatus, error) {
	if strings.TrimSpace(opts.Home) == "" || strings.TrimSpace(opts.ConfigPath) == "" || strings.TrimSpace(opts.Workspace) == "" {
		return RestoreStatus{}, fmt.Errorf("statebackup: home, config path and workspace are required")
	}
	home := filepath.Clean(opts.Home)
	name := strings.TrimSpace(archiveName)
	if filepath.Base(name) != name || !strings.HasPrefix(name, backupPrefix) || !strings.HasSuffix(name, backupSuffix) {
		return RestoreStatus{}, fmt.Errorf("statebackup: invalid archive name")
	}
	backupDir := backupDirFor(home)
	lock, err := acquireLock(filepath.Join(backupDir, lockName), restoreLockWait)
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
		return RestoreStatus{}, fmt.Errorf("statebackup: cancel the pending memory restore before queuing a full restore")
	}
	if _, err := VerifyArchive(archivePath); err != nil {
		return RestoreStatus{}, err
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
		Version:         formatVersion,
		Archive:         stagedName,
		OriginalName:    name,
		SHA256:          sha,
		ArchiveSize:     size,
		ConfigPath:      opts.ConfigPath,
		TargetWorkspace: opts.Workspace,
		MemoryDBPath:    portableMemoryDBPath(opts.Workspace, opts.MemoryDBPath),
		Migrate:         migrate,
		RequestedAt:     time.Now().UTC().Format(time.RFC3339),
	}
	if err := writePending(home, pending); err != nil {
		return RestoreStatus{}, err
	}
	return RestoreStatus{
		Pending:         true,
		ArchiveName:     name,
		ArchiveSize:     size,
		SHA256:          sha,
		RequestedAt:     pending.RequestedAt,
		TargetWorkspace: opts.Workspace,
		Migrate:         migrate,
		RestartRequired: true,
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
		Pending:         true,
		ArchiveName:     pending.OriginalName,
		ArchiveSize:     size,
		SHA256:          pending.SHA256,
		RequestedAt:     pending.RequestedAt,
		TargetWorkspace: pending.TargetWorkspace,
		Migrate:         pending.Migrate,
		RestartRequired: true,
	}, nil
}

// CancelFullRestore removes a queued full restore and its staged archive.
func CancelFullRestore(home string) error {
	lock, err := acquireLock(filepath.Join(backupDirFor(home), lockName), 5*time.Second)
	if err != nil {
		return err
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
	lock, err := acquireLock(filepath.Join(backupDirFor(home), lockName), restoreLockWait)
	if err != nil {
		return RestoreReport{}, err
	}
	defer lock.Release()
	pending, err := readPending(home)
	if err != nil {
		return RestoreReport{}, err
	}
	if pending == nil {
		return RestoreReport{}, nil
	}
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
	manifest, err := extractArchive(staged, tmpDir)
	if err != nil {
		return RestoreReport{}, err
	}
	targetWorkspace := resolveTargetWorkspace(home, pending.TargetWorkspace)
	memoryLock, err := acquireWorkspaceMemoryLock(targetWorkspace, pending.MemoryDBPath)
	if err != nil {
		return RestoreReport{}, err
	}
	if memoryLock != nil {
		defer memoryLock.Release()
	}
	if err := checkFullLedgerFreshness(tmpDir, targetWorkspace, pending.MemoryDBPath); err != nil {
		return RestoreReport{}, err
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
	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		restoreErr := fmt.Errorf("statebackup: restored config is invalid: %w", err)
		if rbErr := rollbackFull(home, configPath, targetWorkspace, rollbackDir, installed); rbErr != nil {
			return RestoreReport{}, fmt.Errorf("%w; rollback failed: %v", restoreErr, rbErr)
		}
		return RestoreReport{}, restoreErr
	}
	if filepath.Clean(cfg.Agents.Defaults.Workspace) != filepath.Clean(targetWorkspace) {
		restoreErr := fmt.Errorf("statebackup: restored config workspace = %q, want %q (check PICOCLAW_HOME)", cfg.Agents.Defaults.Workspace, targetWorkspace)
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
		Applied:     true,
		ArchiveName: pending.OriginalName,
		RestoredAt:  time.Now().UTC().Format(time.RFC3339),
		RollbackDir: filepath.Base(rollbackDir),
		ConfigPath:  configPath,
		Workspace:   targetWorkspace,
		Migrated:    migrated,
		Health:      health,
	}
	_ = writeLastReport(home, report)
	return report, nil
}

func portableMemoryDBPath(workspace, dbPath string) string {
	if !filepath.IsAbs(dbPath) {
		return dbPath
	}
	if rel, err := filepath.Rel(workspace, dbPath); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return filepath.ToSlash(rel)
	}
	return dbPath
}

func resolveTargetWorkspace(home, requested string) string {
	requested = filepath.Clean(requested)
	backupDir := backupDirFor(home)
	volumeRoot := filepath.VolumeName(requested) + string(os.PathSeparator)
	if requested == home || requested == backupDir || requested == string(os.PathSeparator) || requested == volumeRoot ||
		strings.HasPrefix(requested, backupDir+string(os.PathSeparator)) {
		return filepath.Join(home, "workspace")
	}
	if rel, err := filepath.Rel(home, requested); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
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
		if rel, err := filepath.Rel(home, requested); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return requested
		}
	}
	return filepath.Join(home, "workspace")
}

// checkFullLedgerFreshness refuses a full archive whose forget ledger is
// older than the live one. Full restores replace the entire installation, so
// without this check an old archive could resurrect forgotten content.
func checkFullLedgerFreshness(tmpDir, targetWorkspace, memoryDBPath string) error {
	memoryDir := filepath.Dir(memstore.ResolveDBPath(targetWorkspace, memoryDBPath))
	relMemoryDir, relErr := filepath.Rel(targetWorkspace, memoryDir)
	if relErr != nil || relMemoryDir == ".." || strings.HasPrefix(relMemoryDir, ".."+string(os.PathSeparator)) {
		return nil
	}
	archiveLedger := filepath.Join(tmpDir, "workspace", relMemoryDir, "forget-ledger.db")
	if _, err := os.Stat(archiveLedger); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	activeLedger := filepath.Join(memoryDir, "forget-ledger.db")
	if _, err := os.Stat(activeLedger); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	backupUUID, backupSeq, backupPending, err := ledgerWatermark(archiveLedger)
	if err != nil {
		return fmt.Errorf("statebackup: archive forget ledger: %w", err)
	}
	activeUUID, activeSeq, activePending, err := ledgerWatermark(activeLedger)
	if err != nil {
		// A damaged active ledger cannot be compared; the verified archive is
		// the explicit recovery source.
		return nil
	}
	if backupUUID == activeUUID {
		if backupSeq < activeSeq || backupPending < activePending {
			return fmt.Errorf("statebackup: archive forget ledger is older than the active ledger; restoring it could resurrect forgotten memories")
		}
		return nil
	}
	entries, err := countFullMemoryEntries(targetWorkspace, memoryDBPath)
	if err != nil {
		return nil
	}
	if entries > 0 {
		return fmt.Errorf("statebackup: archive forget ledger identity differs from the active installation")
	}
	return nil
}

func ledgerWatermark(path string) (string, int64, int64, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return "", 0, 0, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var uuid string
	if err := db.QueryRow(`SELECT value FROM ledger_meta WHERE key='ledger_uuid'`).Scan(&uuid); err != nil {
		return "", 0, 0, err
	}
	var seq, pending int64
	if err := db.QueryRow(`SELECT COALESCE(MAX(seq),0), COALESCE(SUM(CASE WHEN status='pending' THEN 1 ELSE 0 END),0) FROM forget_journal`).Scan(&seq, &pending); err != nil {
		return "", 0, 0, err
	}
	return uuid, seq, pending, nil
}

func countFullMemoryEntries(workspace, memoryDBPath string) (int, error) {
	path := memstore.ResolveDBPath(workspace, memoryDBPath)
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
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM entries`).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func validateExtractedConfig(tmpDir string, _ Manifest) error {
	path := filepath.Join(tmpDir, "home", "config.json")
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("statebackup: archive is missing home/config.json")
	}
	return nil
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
	type moved struct{ src, dst string }
	movedList := make([]moved, 0, len(paths))
	undo := func() error {
		var firstErr error
		for i := len(movedList) - 1; i >= 0; i-- {
			if err := os.Rename(movedList[i].dst, movedList[i].src); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return firstErr
	}
	for _, path := range paths {
		if _, err := os.Lstat(path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if rbErr := undo(); rbErr != nil {
				return fmt.Errorf("%w; rollback failed: %v", err, rbErr)
			}
			return err
		}
		rel, err := filepath.Rel(home, path)
		if err != nil || strings.HasPrefix(rel, "..") {
			rel = filepath.Base(path)
		}
		dst := filepath.Join(rollbackDir, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			if rbErr := undo(); rbErr != nil {
				return fmt.Errorf("%w; rollback failed: %v", err, rbErr)
			}
			return err
		}
		if err := os.Rename(path, dst); err != nil {
			if rbErr := undo(); rbErr != nil {
				return fmt.Errorf("%w; rollback failed: %v", err, rbErr)
			}
			return fmt.Errorf("statebackup: move %s to rollback: %w", path, err)
		}
		movedList = append(movedList, moved{src: path, dst: dst})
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
	if rel, relErr := filepath.Rel(home, workspace); relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		value = filepath.ToSlash(rel)
	}
	defaults["workspace"] = value
	if memory, ok := root["memory"].(map[string]any); ok && oldWorkspace != "" {
		for _, key := range []string{"db_path", "ledger_path"} {
			if raw, ok := memory[key].(string); ok && filepath.IsAbs(raw) {
				if rel, relErr := filepath.Rel(oldWorkspace, raw); relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
					memory[key] = filepath.ToSlash(rel)
				}
			}
		}
	}
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(configPath, append(out, '\n'), 0o600)
}

func validateRestoredMemory(ctx context.Context, cfg *config.Config, targetWorkspace string, migrate bool) (*memstore.RestoreHealth, bool, error) {
	dbPath := memstore.ResolveDBPath(targetWorkspace, cfg.Memory.DBPath)
	if _, err := os.Stat(dbPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	store, err := memstore.Open(dbPath)
	if err != nil {
		return nil, false, fmt.Errorf("statebackup: restored memory database is invalid: %w", err)
	}
	defer store.Close()
	migrated := false
	if store.PendingMigration() {
		if !migrate {
			return nil, false, fmt.Errorf("statebackup: restored memory uses schema v3; retry with migrate enabled")
		}
		if _, err := store.ApplyMigration(ctx); err != nil {
			return nil, false, fmt.Errorf("statebackup: migrate restored memory: %w", err)
		}
		migrated = true
	}
	status, err := store.RecoveryStatus(ctx)
	if err != nil {
		return nil, migrated, err
	}
	health := &memstore.RestoreHealth{
		Ready: status.Ready, SchemaReady: status.SchemaReady, LedgerReady: status.LedgerReady,
		PendingIntents: status.PendingIntents, BlockedIntents: status.BlockedIntents,
		PendingCleanup: status.PendingCleanup, BlockedCleanup: status.BlockedCleanup,
		Issues: append([]string(nil), status.Issues...),
	}
	return health, migrated, nil
}

func rollbackFull(home, configPath, workspace, rollbackDir string, installed []string) error {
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
	if err := os.Remove(filepath.Join(filepath.Dir(configPath), ".security.yml")); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
		firstErr = err
	}
	for _, name := range []string{"launcher-auth.db", "model_catalogs.json", "skills", "state"} {
		if err := os.RemoveAll(filepath.Join(home, name)); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if err := restoreRollback(home, rollbackDir, configPath, workspace); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

func restoreRollback(home, rollbackDir, configPath, workspace string) error {
	entries, err := os.ReadDir(rollbackDir)
	if err != nil {
		return err
	}
	var firstErr error
	for _, entry := range entries {
		src := filepath.Join(rollbackDir, entry.Name())
		var dst string
		switch entry.Name() {
		case "config.json":
			dst = configPath
		case ".security.yml":
			dst = filepath.Join(filepath.Dir(configPath), ".security.yml")
		case "workspace":
			dst = workspace
		default:
			dst = filepath.Join(home, entry.Name())
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if err := os.Rename(src, dst); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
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
	path := filepath.Join(home, pendingName)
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
	path := filepath.Join(home, lastReportName)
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
	_ = os.Remove(dst)
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
