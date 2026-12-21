package statebackup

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
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/memstore"
)

type sourceFile struct {
	rel  string
	path string
	mode int64
}

// CreateFullBackup writes a portable installation archive and keeps the
// configured number of full archives.
func CreateFullBackup(ctx context.Context, opts BackupOptions) (BackupInfo, error) {
	if strings.TrimSpace(opts.Home) == "" || strings.TrimSpace(opts.Workspace) == "" ||
		strings.TrimSpace(opts.ConfigPath) == "" {
		return BackupInfo{}, fmt.Errorf("statebackup: home, workspace and config path are required")
	}
	backupDir := backupDirFor(opts.Home)
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return BackupInfo{}, fmt.Errorf("statebackup: create backup dir: %w", err)
	}
	if err := os.Chmod(backupDir, 0o700); err != nil {
		logger.WarnCF("statebackup", "failed to restrict backup dir permissions", map[string]any{
			"path":  backupDir,
			"error": err.Error(),
		})
	}
	lock, err := acquireFullOperationLock(
		ctx,
		opts.Home,
		opts.ConfigPath,
		opts.Workspace,
		opts.MemoryDBPath,
		restoreLockWait,
		false,
	)
	if err != nil {
		return BackupInfo{}, err
	}
	defer lock.Release()

	pruneFullTempDirs(backupDir)
	tmpRoot, err := os.MkdirTemp(backupDir, ".full-tmp-")
	if err != nil {
		return BackupInfo{}, err
	}
	defer os.RemoveAll(tmpRoot)

	files, excluded, memoryProof, err := collectSources(ctx, opts, tmpRoot)
	if err != nil {
		return BackupInfo{}, err
	}
	if len(files) == 0 {
		return BackupInfo{}, fmt.Errorf("statebackup: no files to archive")
	}
	manifest := Manifest{
		FormatVersion: formatVersion,
		Scope:         "full",
		CreatedAt:     time.Now().UTC().Format(time.RFC3339),
		AppVersion:    config.Version,
		Files:         files,
		Excluded:      excluded,
		MemoryProof:   memoryProof,
	}
	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return BackupInfo{}, err
	}
	name := nextName(backupDir)
	finalPath := filepath.Join(backupDir, name)
	tmpArchive := finalPath + ".tmp-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if err := writeArchive(tmpArchive, manifestJSON, files, tmpRoot); err != nil {
		_ = os.Remove(tmpArchive)
		return BackupInfo{}, err
	}
	if err := os.Rename(tmpArchive, finalPath); err != nil {
		_ = os.Remove(tmpArchive)
		return BackupInfo{}, err
	}
	if err := os.Chmod(finalPath, 0o600); err != nil {
		logger.WarnCF("statebackup", "failed to restrict archive permissions", map[string]any{
			"path":  finalPath,
			"error": err.Error(),
		})
	}
	if _, err := VerifyArchive(finalPath); err != nil {
		_ = os.Remove(finalPath)
		return BackupInfo{}, fmt.Errorf("statebackup: verify new archive: %w", err)
	}
	if err := rotate(backupDir, normalizeRetention(opts.Retention)); err != nil {
		return BackupInfo{}, err
	}
	return InspectArchive(finalPath)
}

// ListFullBackups returns full archives newest first.
func ListFullBackups(home string) ([]BackupInfo, error) {
	entries, err := os.ReadDir(backupDirFor(home))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []BackupInfo{}, nil
		}
		return nil, err
	}
	names := archiveNames(entries)
	out := make([]BackupInfo, 0, len(names))
	for _, name := range names {
		info, err := InspectArchive(filepath.Join(backupDirFor(home), name))
		if err != nil {
			info = BackupInfo{Name: name, Scope: "full", Error: err.Error()}
		}
		out = append(out, info)
	}
	return out, nil
}

func pruneFullTempDirs(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && strings.Contains(name, backupSuffix+".tmp-") {
			_ = os.Remove(filepath.Join(dir, name))
			continue
		}
		if entry.IsDir() && (strings.HasPrefix(name, ".full-tmp-") || strings.HasPrefix(name, ".full-verify-")) {
			_ = os.RemoveAll(filepath.Join(dir, name))
		}
	}
}

func collectSources(
	ctx context.Context,
	opts BackupOptions,
	tmpRoot string,
) ([]ArchiveFile, []string, *memstore.MemoryPairProof, error) {
	home := filepath.Clean(opts.Home)
	workspace := filepath.Clean(opts.Workspace)
	if home == workspace {
		return nil, nil, nil, fmt.Errorf("statebackup: workspace must not equal PICOCLAW_HOME")
	}
	backupDir := backupDirFor(home)
	if workspace == backupDir || strings.HasPrefix(workspace, backupDir+string(os.PathSeparator)) {
		return nil, nil, nil, fmt.Errorf("statebackup: workspace must not be inside the backup directory")
	}
	if info, err := os.Stat(workspace); err != nil || !info.IsDir() {
		return nil, nil, nil, fmt.Errorf("statebackup: workspace is not a directory: %s", workspace)
	}
	if info, err := os.Lstat(workspace); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return nil, nil, nil, fmt.Errorf(
			"statebackup: workspace symlinks are not supported for full migration: %s",
			workspace,
		)
	}
	memoryDB := memstore.ResolveDBPath(workspace, opts.MemoryDBPath)
	if rel, relErr := filepath.Rel(
		workspace,
		memoryDB,
	); relErr != nil || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return nil, nil, nil, fmt.Errorf("statebackup: memory.db_path must be inside the workspace for full migration")
	}
	if info, err := os.Stat(opts.ConfigPath); err != nil || info.IsDir() {
		return nil, nil, nil, fmt.Errorf("statebackup: config file is missing: %s", opts.ConfigPath)
	}
	var sources []sourceFile
	excluded := []string{
		"logs/", "cache/", "runtime-user-env/", "backups/",
		"workspace/memory/backups/", "workspace/media/", "workspace/logs/",
		"workspace/.cache/", "workspace/.git/", "workspace/node_modules/",
		"workspace/cron/.locks/",
		"workspace/memory/restore-pending.json", "workspace/memory/restore-pending.json.tmp-*",
		"workspace/memory/last-restore.json", "workspace/memory/.backup.lock",
		"workspace/memory/*.bak-*", "workspace/memory/*.backup-*",
		"*.log", "*-wal", "*-shm",
	}
	add := func(rel, path string) {
		info, err := os.Lstat(path)
		if err != nil {
			excluded = append(excluded, rel+" (unreadable: "+err.Error()+")")
			return
		}
		if info.Mode()&os.ModeSymlink != 0 {
			excluded = append(excluded, rel+" (symlink)")
			return
		}
		if !info.Mode().IsRegular() {
			return
		}
		sources = append(sources, sourceFile{rel: filepath.ToSlash(rel), path: path, mode: int64(info.Mode().Perm())})
	}
	add("home/config.json", opts.ConfigPath)
	add("home/.security.yml", filepath.Join(filepath.Dir(opts.ConfigPath), ".security.yml"))
	add("home/launcher-auth.db", filepath.Join(home, "launcher-auth.db"))
	add("home/model_catalogs.json", filepath.Join(home, "model_catalogs.json"))
	for _, name := range []string{"skills", "state"} {
		root := filepath.Join(home, name)
		if err := walkSource(root, "home/"+name, add, &excluded, nil); err != nil {
			return nil, nil, nil, err
		}
	}
	extra := []string{}
	memoryDir := filepath.Dir(memoryDB)
	if rel, relErr := filepath.Rel(
		workspace,
		memoryDir,
	); relErr == nil && rel != ".." &&
		!strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		prefix := filepath.ToSlash(filepath.Join("workspace", rel))
		extra = append(extra,
			prefix+"/backups/",
			prefix+"/restore-pending.json",
			prefix+"/last-restore.json",
			prefix+"/.backup.lock",
			prefix+"/*.bak-*",
			prefix+"/*.backup-*",
		)
	}
	// The ledger is snapshotted together with memory.db under one write barrier;
	// exclude the raw file from the normal walk so it cannot be copied on its own.
	walkExtra := append([]string{}, extra...)
	ledgerPath := memstore.LedgerPathFor(memoryDB)
	if _, err := os.Stat(memoryDB); err == nil {
		if _, ledgerErr := os.Stat(ledgerPath); ledgerErr != nil {
			return nil, nil, nil, fmt.Errorf("statebackup: memory database has no forget ledger: %w", ledgerErr)
		}
	}
	if _, err := os.Stat(ledgerPath); err == nil {
		if _, dbErr := os.Stat(memoryDB); dbErr != nil {
			return nil, nil, nil, fmt.Errorf("statebackup: forget ledger has no memory database: %w", dbErr)
		}
	}
	if err := walkSource(workspace, "workspace", add, &excluded, walkExtra); err != nil {
		return nil, nil, nil, err
	}
	if len(sources) == 0 {
		return nil, excluded, nil, fmt.Errorf("statebackup: no source files found")
	}
	sort.Strings(excluded)
	var memoryRel, ledgerRel string
	for _, src := range sources {
		cleanPath := filepath.Clean(src.path)
		if cleanPath == filepath.Clean(memoryDB) {
			memoryRel = src.rel
		}
		if cleanPath == filepath.Clean(ledgerPath) {
			ledgerRel = src.rel
		}
	}
	if (memoryRel == "") != (ledgerRel == "") {
		return nil, nil, nil, fmt.Errorf("statebackup: memory database and forget ledger must be archived together")
	}
	snapshotted := map[string]bool{}
	configRels := map[string]bool{"home/config.json": true, "home/.security.yml": true}
	hasConfigSource := false
	for _, src := range sources {
		if configRels[src.rel] {
			hasConfigSource = true
			break
		}
	}
	if hasConfigSource {
		configLock, err := config.AcquireConfigReadLock(ctx, opts.ConfigPath, 5*time.Second)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("statebackup: lock config for snapshot: %w", err)
		}
		for _, src := range sources {
			if !configRels[src.rel] {
				continue
			}
			dst := filepath.Join(tmpRoot, filepath.FromSlash(src.rel))
			if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
				configLock.Release()
				return nil, nil, nil, err
			}
			if err := copyFile(src.path, dst, 0o600); err != nil {
				configLock.Release()
				return nil, nil, nil, fmt.Errorf("statebackup: copy %s: %w", src.rel, err)
			}
			snapshotted[src.rel] = true
		}
		configLock.Release()
	}
	var pairProof *memstore.MemoryPairProof
	if memoryRel != "" {
		dstMemory := filepath.Join(tmpRoot, filepath.FromSlash(memoryRel))
		dstLedger := filepath.Join(tmpRoot, filepath.FromSlash(ledgerRel))
		if err := os.MkdirAll(filepath.Dir(dstMemory), 0o700); err != nil {
			return nil, nil, nil, err
		}
		if err := os.MkdirAll(filepath.Dir(dstLedger), 0o700); err != nil {
			return nil, nil, nil, err
		}
		proof, err := memstore.SnapshotMemoryPair(ctx, memoryDB, dstMemory, dstLedger)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("statebackup: snapshot memory pair: %w", err)
		}
		pairProof = &proof
		snapshotted[memoryRel] = true
		snapshotted[ledgerRel] = true
	}
	files := make([]ArchiveFile, 0, len(sources))
	for _, src := range sources {
		dst := filepath.Join(tmpRoot, filepath.FromSlash(src.rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return nil, nil, nil, err
		}
		if !snapshotted[src.rel] {
			if isSQLiteName(src.rel) && isSQLiteFile(src.path) {
				if err := snapshotSQLite(src.path, dst); err != nil {
					return nil, nil, nil, fmt.Errorf("statebackup: snapshot %s: %w", src.rel, err)
				}
			} else if err := copyFile(src.path, dst, 0o600); err != nil {
				return nil, nil, nil, fmt.Errorf("statebackup: copy %s: %w", src.rel, err)
			}
		}
		hash, size, err := fileHash(dst)
		if err != nil {
			return nil, nil, nil, err
		}
		files = append(files, ArchiveFile{
			Path: src.rel, Size: size, Mode: src.mode, SHA256: hash,
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, excluded, pairProof, nil
}

func walkSource(root, relRoot string, add func(string, string), excluded *[]string, extra []string) error {
	if _, err := os.Stat(root); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		archiveRel := filepath.ToSlash(filepath.Join(relRoot, rel))
		if isExcluded(archiveRel, extra) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		add(archiveRel, path)
		return nil
	})
}

func snapshotSQLite(src, dst string) error {
	db, err := sql.Open("sqlite", src)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA busy_timeout=5000`); err != nil {
		return err
	}
	if _, err := db.Exec(`VACUUM INTO ?`, dst); err != nil {
		return err
	}
	return os.Chmod(dst, 0o600)
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func writeArchive(path string, manifest []byte, files []ArchiveFile, tmpRoot string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	fail := func(err error) error {
		_ = tw.Close()
		_ = gz.Close()
		_ = f.Close()
		return err
	}
	write := func(name string, size int64, r io.Reader, mode int64) error {
		hdr := &tar.Header{Name: name, Mode: mode, Size: size, Typeflag: tar.TypeReg, ModTime: time.Now().UTC()}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err := io.Copy(tw, r)
		return err
	}
	if err := write(manifestName, int64(len(manifest)), strings.NewReader(string(manifest)), 0o600); err != nil {
		return fail(err)
	}
	for _, file := range files {
		src, err := os.Open(filepath.Join(tmpRoot, filepath.FromSlash(file.Path)))
		if err != nil {
			return fail(err)
		}
		err = write(file.Path, file.Size, src, file.Mode)
		_ = src.Close()
		if err != nil {
			return fail(err)
		}
	}
	if err := tw.Close(); err != nil {
		return fail(err)
	}
	if err := gz.Close(); err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	return f.Close()
}

// VerifyArchive validates an archive and every file checksum, then checks the
// embedded SQLite databases before anything is staged for restore.
func VerifyArchive(path string) (Manifest, error) {
	tmp, err := os.MkdirTemp(filepath.Dir(path), ".full-verify-")
	if err != nil {
		return Manifest{}, err
	}
	defer os.RemoveAll(tmp)
	return extractAndVerify(context.Background(), path, tmp)
}

func extractAndVerify(ctx context.Context, path, dst string) (Manifest, error) {
	manifest, err := extractArchive(ctx, path, dst)
	if err != nil {
		return Manifest{}, err
	}
	for _, file := range manifest.Files {
		if isSQLiteName(file.Path) && file.Size > 0 && isSQLiteFile(filepath.Join(dst, filepath.FromSlash(file.Path))) {
			if err := checkSQLite(filepath.Join(dst, filepath.FromSlash(file.Path))); err != nil {
				return Manifest{}, fmt.Errorf("statebackup: %s: %w", file.Path, err)
			}
		}
	}
	return manifest, nil
}

func isSQLiteFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	header := make([]byte, 16)
	n, err := io.ReadFull(f, header)
	return err == nil && n == len(header) && string(header) == "SQLite format 3\x00"
}

func checkSQLite(path string) error {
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
		return fmt.Errorf("integrity_check returned %q", result)
	}
	return nil
}

func extractArchive(ctx context.Context, path, dstDir string) (Manifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return Manifest{}, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return Manifest{}, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var manifest Manifest
	seen := map[string]bool{}
	hashes := map[string]string{}
	sizes := map[string]int64{}
	entries := 0
	var totalExpanded int64
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Manifest{}, err
		}
		entries++
		if entries > maxArchiveEntries {
			return Manifest{}, fmt.Errorf("statebackup: archive has too many entries")
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			return Manifest{}, fmt.Errorf("statebackup: unsupported archive entry type for %q", hdr.Name)
		}
		name := filepath.ToSlash(filepath.Clean(hdr.Name))
		if name == "." || !safeArchivePath(name) {
			return Manifest{}, fmt.Errorf("statebackup: unsafe archive entry %q", hdr.Name)
		}
		if len(name) > maxArchivePathBytes || strings.Count(name, "/") > maxArchivePathDepth {
			return Manifest{}, fmt.Errorf("statebackup: archive entry path is too deep or long")
		}
		if seen[name] {
			return Manifest{}, fmt.Errorf("statebackup: duplicate archive entry %q", name)
		}
		seen[name] = true
		if hdr.Size < 0 || hdr.Size > maxEntrySize {
			return Manifest{}, fmt.Errorf("statebackup: entry %q is too large", name)
		}
		if hdr.Size > maxArchiveTotalBytes-totalExpanded {
			return Manifest{}, fmt.Errorf("statebackup: archive expanded size exceeds the limit")
		}
		limit := maxEntrySize
		if name == manifestName {
			limit = maxManifestSize
		} else if name == "home/config.json" {
			limit = maxArchiveConfigBytes
		}
		if hdr.Size > limit {
			return Manifest{}, fmt.Errorf("statebackup: entry %q is too large", name)
		}
		if name == manifestName {
			data, err := io.ReadAll(io.LimitReader(tr, limit+1))
			if err != nil {
				return Manifest{}, err
			}
			if int64(len(data)) > limit {
				return Manifest{}, fmt.Errorf("statebackup: manifest is too large")
			}
			totalExpanded += int64(len(data))
			if totalExpanded > maxArchiveTotalBytes {
				return Manifest{}, fmt.Errorf("statebackup: archive expanded size exceeds the limit")
			}
			if err := json.Unmarshal(data, &manifest); err != nil {
				return Manifest{}, err
			}
			continue
		}
		outPath := filepath.Join(dstDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(outPath), 0o700); err != nil {
			return Manifest{}, err
		}
		out, err := os.OpenFile(outPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return Manifest{}, err
		}
		hash := sha256.New()
		written, copyErr := io.Copy(io.MultiWriter(out, hash), io.LimitReader(tr, limit+1))
		closeErr := out.Close()
		if copyErr != nil {
			return Manifest{}, copyErr
		}
		if closeErr != nil {
			return Manifest{}, closeErr
		}
		if written > limit {
			return Manifest{}, fmt.Errorf("statebackup: entry %q is too large", name)
		}
		totalExpanded += written
		if totalExpanded > maxArchiveTotalBytes {
			return Manifest{}, fmt.Errorf("statebackup: archive expanded size exceeds the limit")
		}
		hashes[name] = hex.EncodeToString(hash.Sum(nil))
		sizes[name] = written
	}
	trailing, err := io.Copy(io.Discard, io.LimitReader(gz, maxArchiveTrailingBytes+1))
	if err != nil {
		return Manifest{}, err
	}
	if trailing > maxArchiveTrailingBytes {
		return Manifest{}, fmt.Errorf("statebackup: archive has too much trailing data")
	}
	if err := gz.Close(); err != nil {
		return Manifest{}, err
	}
	if manifest.FormatVersion != formatVersion || manifest.Scope != "full" {
		return Manifest{}, fmt.Errorf("statebackup: unsupported manifest")
	}
	if len(manifest.Files) == 0 {
		return Manifest{}, fmt.Errorf("statebackup: empty manifest")
	}
	if len(manifest.Files) > maxArchiveEntries {
		return Manifest{}, fmt.Errorf("statebackup: manifest lists too many files")
	}
	listed := make(map[string]ArchiveFile, len(manifest.Files))
	var declared int64
	for _, file := range manifest.Files {
		if !safeArchivePath(file.Path) || file.Path == manifestName ||
			len(file.Path) > maxArchivePathBytes || strings.Count(file.Path, "/") > maxArchivePathDepth {
			return Manifest{}, fmt.Errorf("statebackup: unsafe manifest path %q", file.Path)
		}
		if _, dup := listed[file.Path]; dup {
			return Manifest{}, fmt.Errorf("statebackup: duplicate manifest entry %q", file.Path)
		}
		if file.Size < 0 || file.Size > maxEntrySize {
			return Manifest{}, fmt.Errorf("statebackup: manifest entry %q is too large", file.Path)
		}
		if file.Size > maxArchiveTotalBytes-declared {
			return Manifest{}, fmt.Errorf("statebackup: manifest expanded size exceeds the limit")
		}
		declared += file.Size
		listed[file.Path] = file
	}
	for name := range hashes {
		if _, ok := listed[name]; !ok {
			return Manifest{}, fmt.Errorf("statebackup: archive contains unlisted entry %s", name)
		}
	}
	for _, file := range manifest.Files {
		if hashes[file.Path] != file.SHA256 || sizes[file.Path] != file.Size {
			return Manifest{}, fmt.Errorf("statebackup: checksum mismatch for %s", file.Path)
		}
	}
	if !seen["home/config.json"] {
		return Manifest{}, fmt.Errorf("statebackup: archive is missing home/config.json")
	}
	configData, err := os.ReadFile(filepath.Join(dstDir, "home", "config.json"))
	if err != nil {
		return Manifest{}, fmt.Errorf("statebackup: read config.json: %w", err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(configData, &cfg); err != nil {
		return Manifest{}, fmt.Errorf("statebackup: invalid config.json: %w", err)
	}
	dbPath, ledgerPath, hasMemory, err := archiveMemoryPaths(dstDir)
	if err != nil {
		return Manifest{}, err
	}
	dbExists := fileExists(dbPath)
	ledgerExists := fileExists(ledgerPath)
	if dbExists != ledgerExists {
		return Manifest{}, fmt.Errorf("statebackup: archive memory database and forget ledger must be paired")
	}
	if hasMemory && dbExists {
		if manifest.MemoryProof != nil {
			if err := memstore.VerifyMemoryPairProof(ctx, dbPath, *manifest.MemoryProof); err != nil {
				return Manifest{}, fmt.Errorf("statebackup: archive memory pair: %w", err)
			}
		}
		if err := memstore.ValidateMemorySnapshot(ctx, dbPath); err != nil {
			return Manifest{}, fmt.Errorf("statebackup: archive memory snapshot: %w", err)
		}
	}
	return manifest, nil
}

type archiveConfigShape struct {
	Agents struct {
		Defaults struct {
			Workspace string `json:"workspace"`
		} `json:"defaults"`
	} `json:"agents"`
	Memory struct {
		DBPath string `json:"db_path"`
	} `json:"memory"`
}

func archiveMemoryPaths(extractDir string) (dbPath, ledgerPath string, hasMemory bool, err error) {
	data, err := os.ReadFile(filepath.Join(extractDir, "home", "config.json"))
	if err != nil {
		return "", "", false, fmt.Errorf("statebackup: read archive config: %w", err)
	}
	var cfg archiveConfigShape
	if err := json.Unmarshal(data, &cfg); err != nil {
		return "", "", false, fmt.Errorf("statebackup: decode archive config: %w", err)
	}
	dbRel := strings.TrimSpace(cfg.Memory.DBPath)
	if dbRel == "" {
		dbRel = "memory/memory.db"
	}
	if filepath.IsAbs(dbRel) {
		oldWorkspace := strings.TrimSpace(cfg.Agents.Defaults.Workspace)
		if oldWorkspace == "" {
			return "", "", false, fmt.Errorf(
				"statebackup: archive memory.db_path is absolute without an archive workspace",
			)
		}
		rel, relErr := filepath.Rel(oldWorkspace, dbRel)
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return "", "", false, fmt.Errorf("statebackup: archive memory.db_path is outside the archived workspace")
		}
		dbRel = rel
	}
	workspaceRoot := filepath.Join(extractDir, "workspace")
	dbPath = filepath.Join(workspaceRoot, filepath.FromSlash(dbRel))
	rel, relErr := filepath.Rel(workspaceRoot, dbPath)
	if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", "", false, fmt.Errorf("statebackup: archive memory.db_path escapes the archived workspace")
	}
	ledgerPath = filepath.Join(filepath.Dir(dbPath), "forget-ledger.db")
	hasMemory = fileExists(dbPath) || fileExists(ledgerPath)
	return dbPath, ledgerPath, hasMemory, nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func safeRelative(name string) bool {
	if name == "" || filepath.IsAbs(name) || strings.HasPrefix(name, "/") ||
		strings.HasPrefix(name, `\`) || strings.HasPrefix(name, "../") || name == ".." {
		return false
	}
	return !strings.Contains(name, `\..\`) && !strings.HasPrefix(name, `..\`)
}

func safeArchivePath(name string) bool {
	if name == manifestName {
		return true
	}
	if !safeRelative(name) {
		return false
	}
	return strings.HasPrefix(name, "home/") || strings.HasPrefix(name, "workspace/")
}

func InspectArchive(path string) (BackupInfo, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return BackupInfo{}, err
	}
	manifest, err := readManifest(path)
	if err != nil {
		return BackupInfo{Name: filepath.Base(path), Scope: "full"}, err
	}
	return BackupInfo{
		Name: filepath.Base(path), Size: stat.Size(), CreatedAt: manifest.CreatedAt,
		Scope: "full", Files: len(manifest.Files), Excluded: manifest.Excluded,
	}, nil
}

func readManifest(path string) (Manifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return Manifest{}, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return Manifest{}, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil {
		return Manifest{}, err
	}
	if filepath.Clean(hdr.Name) != manifestName {
		return Manifest{}, fmt.Errorf("statebackup: manifest is not first")
	}
	data, err := io.ReadAll(io.LimitReader(tr, maxManifestSize+1))
	if err != nil {
		return Manifest{}, err
	}
	if int64(len(data)) > maxManifestSize {
		return Manifest{}, fmt.Errorf("statebackup: manifest is too large")
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Manifest{}, err
	}
	if manifest.FormatVersion != formatVersion || manifest.Scope != "full" {
		return Manifest{}, fmt.Errorf("statebackup: unsupported manifest")
	}
	if len(manifest.Files) > maxArchiveEntries {
		return Manifest{}, fmt.Errorf("statebackup: manifest lists too many files")
	}
	return manifest, nil
}

func nextName(dir string) string {
	base := backupPrefix + time.Now().UTC().Format("20060102-150405")
	name := base + backupSuffix
	for i := 1; ; i++ {
		if _, err := os.Stat(filepath.Join(dir, name)); errors.Is(err, os.ErrNotExist) {
			return name
		}
		name = base + "-" + strconv.Itoa(i) + backupSuffix
	}
}

func archiveNames(entries []os.DirEntry) []string {
	type timed struct {
		name string
		mod  int64
	}
	items := make([]timed, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, backupPrefix) || !strings.HasSuffix(name, backupSuffix) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		items = append(items, timed{name: name, mod: info.ModTime().UnixNano()})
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

func rotate(dir string, keep int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	names := archiveNames(entries)
	for len(names) > keep {
		oldest := names[len(names)-1]
		if err := os.Remove(filepath.Join(dir, oldest)); err != nil {
			return err
		}
		names = names[:len(names)-1]
	}
	return nil
}

func fileHash(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
