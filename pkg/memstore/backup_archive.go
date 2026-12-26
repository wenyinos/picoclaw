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
	"time"
)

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
		return LedgerSnapshotProof{}, fmt.Errorf(
			"memstore: backup schema %d does not match manifest %d",
			schemaVersion,
			manifest.SchemaVersion,
		)
	}
	if schemaVersion != 3 && schemaVersion != CurrentSchemaVersion {
		return LedgerSnapshotProof{}, fmt.Errorf("memstore: unsupported backup schema version %d", schemaVersion)
	}
	if schemaVersion == 3 && !migrate {
		return LedgerSnapshotProof{}, fmt.Errorf(
			"memstore: backup uses schema v3; retry with migrate enabled to upgrade it during restore",
		)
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
	if ledgerSnap.UUID != manifest.LedgerUUID ||
		!keySetContains(effectiveKeyIDs(ledgerSnap.KeyID, ledgerSnap.KeyIDs), manifest.LedgerKeyID) {
		return LedgerSnapshotProof{}, fmt.Errorf("memstore: backup ledger identity does not match its manifest")
	}
	if manifest.PairingVersion > 0 {
		revision, err := readMemoryRevision(memoryPath)
		if err != nil {
			return LedgerSnapshotProof{}, fmt.Errorf("memstore: read backup memory revision: %w", err)
		}
		if revision != manifest.MemoryRevision {
			return LedgerSnapshotProof{}, fmt.Errorf(
				"memstore: backup memory revision %d does not match manifest %d",
				revision,
				manifest.MemoryRevision,
			)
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
	if filepath.Base(name) != name || !strings.HasPrefix(name, backupFilePrefix) ||
		!strings.HasSuffix(name, backupFileSuffix) {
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

// VerifyBackupArchiveFile validates an archive at an arbitrary path (such as a
// staged upload temp file) against the store's schema, checksums and ledger
// freshness requirements without adding it to the backup listing.
func (s *Store) VerifyBackupArchiveFile(ctx context.Context, archivePath string, migrate bool) (BackupInfo, error) {
	if s == nil || s.path == "" {
		return BackupInfo{}, fmt.Errorf("memstore: memory store unavailable")
	}
	stat, err := os.Stat(archivePath)
	if err != nil {
		return BackupInfo{}, fmt.Errorf("memstore: stat backup archive: %w", err)
	}
	if !stat.Mode().IsRegular() {
		return BackupInfo{}, fmt.Errorf("memstore: backup archive must be a regular file")
	}
	manifest, proof, err := s.verifyMemoryBackup(archivePath, migrate)
	if err != nil {
		return BackupInfo{}, err
	}
	if err := s.checkRestoreLedgerFreshness(ctx, proof); err != nil {
		return BackupInfo{}, err
	}
	info := BackupInfo{
		Name:          filepath.Base(archivePath),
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
