package utils

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	defaultZipMaxEntries    = 1024
	defaultZipMaxTotalBytes = 64 * 1024 * 1024
	defaultZipMaxEntryBytes = 5 * 1024 * 1024
	defaultZipMaxPathLength = 512
	defaultZipMaxPathDepth  = 32
)

// ZipExtractOptions bounds the resources consumed while extracting an archive.
// Zero values fall back to the defaults.
type ZipExtractOptions struct {
	MaxEntries    int
	MaxTotalBytes int64
	MaxEntryBytes int64
	MaxPathLength int
	MaxPathDepth  int
}

// DefaultZipExtractOptions returns the default extraction bounds.
func DefaultZipExtractOptions() ZipExtractOptions {
	return ZipExtractOptions{
		MaxEntries:    defaultZipMaxEntries,
		MaxTotalBytes: defaultZipMaxTotalBytes,
		MaxEntryBytes: defaultZipMaxEntryBytes,
		MaxPathLength: defaultZipMaxPathLength,
		MaxPathDepth:  defaultZipMaxPathDepth,
	}
}

func (o ZipExtractOptions) withDefaults() ZipExtractOptions {
	if o.MaxEntries <= 0 {
		o.MaxEntries = defaultZipMaxEntries
	}
	if o.MaxTotalBytes <= 0 {
		o.MaxTotalBytes = defaultZipMaxTotalBytes
	}
	if o.MaxEntryBytes <= 0 {
		o.MaxEntryBytes = defaultZipMaxEntryBytes
	}
	if o.MaxPathLength <= 0 {
		o.MaxPathLength = defaultZipMaxPathLength
	}
	if o.MaxPathDepth <= 0 {
		o.MaxPathDepth = defaultZipMaxPathDepth
	}
	return o
}

var zipExtractLocks sync.Map // map[string]*sync.Mutex

func lockZipExtractTarget(targetDir string) func() {
	key := filepath.Clean(targetDir)
	if abs, err := filepath.Abs(key); err == nil {
		key = abs
	}
	muAny, _ := zipExtractLocks.LoadOrStore(key, &sync.Mutex{})
	mu := muAny.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// ExtractZipFile extracts a ZIP archive from disk to targetDir using the
// default resource bounds. The archive is extracted into a staging directory
// and atomically swapped into place so failures leave any previous target
// untouched.
//
// Security: rejects path traversal attempts and symlinks.
func ExtractZipFile(zipPath string, targetDir string) error {
	return ExtractZipFileContext(context.Background(), zipPath, targetDir, DefaultZipExtractOptions())
}

// ExtractZipFileContext extracts a ZIP archive from disk to targetDir with
// explicit context cancellation and resource budgets. The extraction happens
// in a staging directory next to targetDir; after validation the old target
// directory is moved aside as a backup and the staged directory is renamed
// into place. Failures and cancellation remove the staging directory and keep
// the previous target intact.
func ExtractZipFileContext(
	ctx context.Context,
	zipPath string,
	targetDir string,
	opts ZipExtractOptions,
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	opts = opts.withDefaults()
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("zip extraction canceled: %w", err)
	}

	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("invalid ZIP: %w", err)
	}
	defer reader.Close()

	logger.DebugCF("zip", "Extracting ZIP", map[string]any{
		"zip_path":   zipPath,
		"target_dir": targetDir,
		"entries":    len(reader.File),
	})

	manifest, err := validateZipManifest(reader.File, opts)
	if err != nil {
		return err
	}

	unlock := lockZipExtractTarget(targetDir)
	defer unlock()

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("zip extraction canceled: %w", err)
	}

	parentDir := filepath.Dir(filepath.Clean(targetDir))
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return fmt.Errorf("failed to create target parent dir: %w", err)
	}
	stagingDir, err := os.MkdirTemp(parentDir, "."+filepath.Base(filepath.Clean(targetDir))+".staging-*")
	if err != nil {
		return fmt.Errorf("failed to create staging dir: %w", err)
	}
	cleanupStaging := true
	defer func() {
		if cleanupStaging {
			_ = os.RemoveAll(stagingDir)
		}
	}()
	if err := os.Chmod(stagingDir, 0o755); err != nil {
		return fmt.Errorf("failed to prepare staging dir: %w", err)
	}

	var totalWritten int64
	for i, f := range reader.File {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("zip extraction canceled: %w", err)
		}
		info := manifest[i]
		destPath := filepath.Join(stagingDir, info.cleanName)
		if err := ensureZipPathWithin(stagingDir, destPath); err != nil {
			return err
		}

		if info.isDir {
			if err := os.MkdirAll(destPath, 0o755); err != nil {
				return fmt.Errorf("failed to create directory %q: %w", f.Name, err)
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return fmt.Errorf("failed to create parent directory for %q: %w", f.Name, err)
		}
		if err := extractZipEntry(ctx, f, destPath, opts, &totalWritten); err != nil {
			return err
		}
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("zip extraction canceled: %w", err)
	}

	if err := publishExtractedDir(stagingDir, targetDir); err != nil {
		return err
	}
	cleanupStaging = false
	return nil
}

type zipEntryManifest struct {
	cleanName string
	isDir     bool
}

func validateZipManifest(files []*zip.File, opts ZipExtractOptions) ([]zipEntryManifest, error) {
	if len(files) > opts.MaxEntries {
		return nil, fmt.Errorf("zip contains too many entries (%d, max %d)", len(files), opts.MaxEntries)
	}
	manifest := make([]zipEntryManifest, len(files))
	var declaredTotal uint64
	for i, f := range files {
		cleanName, err := validateZipEntryPath(f.Name, opts)
		if err != nil {
			return nil, err
		}
		mode := f.FileInfo().Mode()
		if mode&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("zip contains symlink %q; symlinks are not allowed", f.Name)
		}
		isDir := mode.IsDir()
		if !isDir && !mode.IsRegular() {
			return nil, fmt.Errorf("zip entry %q has unsupported file type", f.Name)
		}
		if !isDir {
			if f.UncompressedSize64 > uint64(opts.MaxEntryBytes) {
				return nil, fmt.Errorf(
					"zip entry %q is too large (%d bytes, max %d)",
					f.Name, f.UncompressedSize64, opts.MaxEntryBytes,
				)
			}
			if uint64(opts.MaxTotalBytes) < declaredTotal ||
				f.UncompressedSize64 > uint64(opts.MaxTotalBytes)-declaredTotal {
				return nil, fmt.Errorf(
					"zip declared total uncompressed size exceeds limit (%d bytes)",
					opts.MaxTotalBytes,
				)
			}
			declaredTotal += f.UncompressedSize64
		}
		manifest[i] = zipEntryManifest{cleanName: cleanName, isDir: isDir}
	}
	return manifest, nil
}

func validateZipEntryPath(name string, opts ZipExtractOptions) (string, error) {
	if name == "" {
		return "", fmt.Errorf("zip entry has unsafe path: %q", name)
	}
	if len(name) > opts.MaxPathLength {
		return "", fmt.Errorf("zip entry path is too long (%d bytes, max %d)", len(name), opts.MaxPathLength)
	}
	if strings.ContainsRune(name, 0) {
		return "", fmt.Errorf("zip entry has unsafe path: %q", name)
	}

	normalized := strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(normalized, "/") {
		return "", fmt.Errorf("zip entry has unsafe path: %q", name)
	}
	if len(normalized) >= 2 && normalized[1] == ':' &&
		((normalized[0] >= 'a' && normalized[0] <= 'z') || (normalized[0] >= 'A' && normalized[0] <= 'Z')) {
		return "", fmt.Errorf("zip entry has unsafe path: %q", name)
	}

	parts := strings.Split(normalized, "/")
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			return "", fmt.Errorf("zip entry has unsafe path: %q", name)
		}
		cleaned = append(cleaned, part)
		if len(cleaned) > opts.MaxPathDepth {
			return "", fmt.Errorf("zip entry path is too deep (%d components, max %d)", len(cleaned), opts.MaxPathDepth)
		}
	}
	if len(cleaned) == 0 {
		return "", fmt.Errorf("zip entry has unsafe path: %q", name)
	}

	cleanName := filepath.Join(cleaned...)
	if filepath.IsAbs(cleanName) || cleanName == ".." || strings.HasPrefix(cleanName, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("zip entry has unsafe path: %q", name)
	}
	return cleanName, nil
}

func ensureZipPathWithin(baseDir, destPath string) error {
	baseClean := filepath.Clean(baseDir)
	destClean := filepath.Clean(destPath)
	if !strings.HasPrefix(destClean, baseClean+string(filepath.Separator)) && destClean != baseClean {
		return fmt.Errorf("zip entry escapes target dir: %q", destPath)
	}
	return nil
}

func extractZipEntry(
	ctx context.Context,
	f *zip.File,
	destPath string,
	opts ZipExtractOptions,
	totalWritten *int64,
) error {
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("failed to open zip entry %q: %w", f.Name, err)
	}

	outFile, err := os.OpenFile(destPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
	if err != nil {
		_ = rc.Close()
		return fmt.Errorf("failed to create file %q: %w", destPath, err)
	}

	removePartial := true
	defer func() {
		if removePartial {
			_ = os.Remove(destPath)
		}
	}()

	buf := make([]byte, 32*1024)
	var entryWritten int64
	for {
		if err := ctx.Err(); err != nil {
			_ = outFile.Close()
			_ = rc.Close()
			return fmt.Errorf("zip extraction canceled: %w", err)
		}
		n, readErr := rc.Read(buf)
		if n > 0 {
			if int64(n) > opts.MaxEntryBytes-entryWritten {
				_ = outFile.Close()
				_ = rc.Close()
				return fmt.Errorf("zip entry %q exceeds max size (%d bytes)", f.Name, opts.MaxEntryBytes)
			}
			if int64(n) > opts.MaxTotalBytes-*totalWritten {
				_ = outFile.Close()
				_ = rc.Close()
				return fmt.Errorf("zip total extracted size exceeds limit (%d bytes)", opts.MaxTotalBytes)
			}
			if _, writeErr := outFile.Write(buf[:n]); writeErr != nil {
				_ = outFile.Close()
				_ = rc.Close()
				return fmt.Errorf("failed to write %q: %w", f.Name, writeErr)
			}
			entryWritten += int64(n)
			*totalWritten += int64(n)
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			_ = outFile.Close()
			_ = rc.Close()
			return fmt.Errorf("failed to extract %q: %w", f.Name, readErr)
		}
	}

	if err := outFile.Sync(); err != nil {
		_ = outFile.Close()
		_ = rc.Close()
		return fmt.Errorf("failed to sync %q: %w", f.Name, err)
	}
	if err := outFile.Close(); err != nil {
		_ = rc.Close()
		return fmt.Errorf("failed to close %q: %w", f.Name, err)
	}
	if err := rc.Close(); err != nil {
		return fmt.Errorf("failed to close zip entry %q: %w", f.Name, err)
	}
	removePartial = false
	return nil
}

func publishExtractedDir(stagingDir, targetDir string) error {
	parentDir := filepath.Dir(filepath.Clean(targetDir))
	backupDir := ""
	if _, err := os.Lstat(targetDir); err == nil {
		var mkErr error
		backupDir, mkErr = os.MkdirTemp(parentDir, "."+filepath.Base(filepath.Clean(targetDir))+".backup-*")
		if mkErr != nil {
			return fmt.Errorf("failed to prepare backup dir: %w", mkErr)
		}
		if rmErr := os.Remove(backupDir); rmErr != nil {
			return fmt.Errorf("failed to prepare backup path: %w", rmErr)
		}
		if renameErr := os.Rename(targetDir, backupDir); renameErr != nil {
			return fmt.Errorf("failed to move previous target aside: %w", renameErr)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("failed to inspect target dir: %w", err)
	}

	if err := os.Rename(stagingDir, targetDir); err != nil {
		if backupDir != "" {
			if restoreErr := os.Rename(backupDir, targetDir); restoreErr != nil {
				logger.ErrorCF("zip", "Failed to restore previous target after publish failure", map[string]any{
					"backup_dir": backupDir,
					"target_dir": targetDir,
					"error":      restoreErr.Error(),
				})
			}
		}
		return fmt.Errorf("failed to publish extracted directory: %w", err)
	}

	if backupDir != "" {
		if err := os.RemoveAll(backupDir); err != nil {
			logger.WarnCF("zip", "Failed to remove extraction backup", map[string]any{
				"backup_dir": backupDir,
				"error":      err.Error(),
			})
		}
	}
	syncDir(parentDir)
	return nil
}

func syncDir(dir string) {
	if dirFile, err := os.Open(dir); err == nil {
		_ = dirFile.Sync()
		_ = dirFile.Close()
	}
}
