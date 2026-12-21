package fstools

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// sandboxFs is a sandboxed fileSystem that operates within a strictly defined workspace using os.Root.
type sandboxFs struct {
	workspace string
}

func (r *sandboxFs) execute(path string, fn func(root *os.Root, relPath string) error) error {
	if r.workspace == "" {
		return fmt.Errorf("workspace is not defined")
	}

	root, err := os.OpenRoot(r.workspace)
	if err != nil {
		return fmt.Errorf("failed to open workspace: %w", err)
	}
	defer root.Close()

	relPath, err := getSafeRelPath(r.workspace, path)
	if err != nil {
		return err
	}

	// os.Root API on Windows only accepts forward slashes (/).
	relPath = normalizeRootRelPath(relPath)

	return fn(root, relPath)
}

func (r *sandboxFs) ReadFile(path string) ([]byte, error) {
	var content []byte
	err := r.execute(path, func(root *os.Root, relPath string) error {
		fileContent, err := root.ReadFile(relPath)
		if err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("failed to read file: file not found: %w", err)
			}
			// os.Root returns "escapes from parent" for paths outside the root
			if os.IsPermission(err) || strings.Contains(err.Error(), "escapes from parent") ||
				strings.Contains(err.Error(), "permission denied") {
				return fmt.Errorf("failed to read file: access denied: %w", err)
			}
			return fmt.Errorf("failed to read file: %w", err)
		}
		content = fileContent
		return nil
	})
	return content, err
}

func writeTempInRoot(root *os.Root, data []byte) (string, error) {
	// Use atomic write pattern with explicit sync for flash storage reliability.
	// Using 0o600 (owner read/write only) for secure default permissions.
	var tmpRelPath string
	var tmpFile *os.File
	for attempt := 0; attempt < 8; attempt++ {
		var suffix [8]byte
		if _, err := rand.Read(suffix[:]); err != nil {
			tmpRelPath = fmt.Sprintf(".tmp-%d-%d-%d", os.Getpid(), time.Now().UnixNano(), attempt)
		} else {
			tmpRelPath = fmt.Sprintf(".tmp-%d-%s", os.Getpid(), hex.EncodeToString(suffix[:]))
		}
		var err error
		tmpFile, err = root.OpenFile(tmpRelPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			break
		}
		if errors.Is(err, fs.ErrExist) {
			// Do NOT remove the colliding file: it may belong to a concurrent writer.
			continue
		}
		return "", fmt.Errorf("failed to open temp file: %w", err)
	}
	if tmpFile == nil {
		return "", fmt.Errorf("failed to open unique temp file after retries")
	}
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		root.Remove(tmpRelPath)
		return "", fmt.Errorf("failed to write temp file: %w", err)
	}
	// CRITICAL: Force sync to storage medium before publishing.
	// This ensures data is physically written to disk, not just cached.
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		root.Remove(tmpRelPath)
		return "", fmt.Errorf("failed to sync temp file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		root.Remove(tmpRelPath)
		return "", fmt.Errorf("failed to close temp file: %w", err)
	}
	return tmpRelPath, nil
}

func syncRootDir(root *os.Root) {
	if dirFile, err := root.Open("."); err == nil {
		_ = dirFile.Sync()
		_ = dirFile.Close()
	}
}

func (r *sandboxFs) WriteFile(path string, data []byte) error {
	return r.execute(path, func(root *os.Root, relPath string) error {
		if isProtectedMemoryDBPath(relPath) {
			return protectedMemoryDBError(path)
		}
		dir := filepath.Dir(relPath)
		if dir != "." && dir != "/" {
			if err := root.MkdirAll(dir, 0o755); err != nil {
				return fmt.Errorf("failed to create parent directories: %w", err)
			}
		}

		tmpRelPath, err := writeTempInRoot(root, data)
		if err != nil {
			return err
		}
		if err := root.Rename(tmpRelPath, relPath); err != nil {
			root.Remove(tmpRelPath)
			return fmt.Errorf("failed to rename temp file over target: %w", err)
		}
		syncRootDir(root)
		return nil
	})
}

func (r *sandboxFs) WriteFileNoReplace(path string, data []byte) error {
	return r.execute(path, func(root *os.Root, relPath string) error {
		if isProtectedMemoryDBPath(relPath) {
			return protectedMemoryDBError(path)
		}
		dir := filepath.Dir(relPath)
		if dir != "." && dir != "/" {
			if err := root.MkdirAll(dir, 0o755); err != nil {
				return fmt.Errorf("failed to create parent directories: %w", err)
			}
		}

		tmpRelPath, err := writeTempInRoot(root, data)
		if err != nil {
			return err
		}
		defer root.Remove(tmpRelPath)

		linkErr := root.Link(tmpRelPath, relPath)
		if linkErr == nil {
			syncRootDir(root)
			return nil
		}
		if errors.Is(linkErr, fs.ErrExist) {
			return fmt.Errorf("target file already exists: %w", linkErr)
		}

		outFile, openErr := root.OpenFile(relPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if openErr != nil {
			if errors.Is(openErr, fs.ErrExist) {
				return fmt.Errorf("target file already exists: %w", openErr)
			}
			return fmt.Errorf(
				"failed to create target file without replace: %w (link error: %v)",
				openErr,
				linkErr,
			)
		}
		created := true
		cleanup := func() {
			if created {
				_ = outFile.Close()
				root.Remove(relPath)
			}
		}
		if _, err := outFile.Write(data); err != nil {
			cleanup()
			return fmt.Errorf("failed to write target file: %w", err)
		}
		if err := outFile.Sync(); err != nil {
			cleanup()
			return fmt.Errorf("failed to sync target file: %w", err)
		}
		if err := outFile.Close(); err != nil {
			_ = root.Remove(relPath)
			created = false
			return fmt.Errorf("failed to close target file: %w", err)
		}
		created = false
		syncRootDir(root)
		return nil
	})
}

func (r *sandboxFs) ReadDir(path string) ([]os.DirEntry, error) {
	var entries []os.DirEntry
	err := r.execute(path, func(root *os.Root, relPath string) error {
		dirEntries, err := fs.ReadDir(root.FS(), relPath)
		if err != nil {
			return err
		}
		entries = dirEntries
		return nil
	})
	return entries, err
}

func (r *sandboxFs) Open(path string) (fs.File, error) {
	var f fs.File
	err := r.execute(path, func(root *os.Root, relPath string) error {
		file, err := root.Open(relPath)
		if err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("failed to open file: file not found: %w", err)
			}
			if os.IsPermission(err) || strings.Contains(err.Error(), "escapes from parent") ||
				strings.Contains(err.Error(), "permission denied") {
				return fmt.Errorf("failed to open file: access denied: %w", err)
			}
			return fmt.Errorf("failed to open file: %w", err)
		}
		f = file
		return nil
	})
	return f, err
}

// whitelistFs wraps a sandboxFs and allows access to specific paths outside
// the workspace when they match any of the provided patterns.
type whitelistFs struct {
	sandbox  *sandboxFs
	host     hostFs
	patterns []*regexp.Regexp
}

func (w *whitelistFs) matches(path string) bool {
	return isAllowedPath(path, w.patterns)
}

func (w *whitelistFs) ReadFile(path string) ([]byte, error) {
	if w.matches(path) {
		return w.host.ReadFile(path)
	}
	return w.sandbox.ReadFile(path)
}

func (w *whitelistFs) WriteFile(path string, data []byte) error {
	if w.matches(path) {
		return w.host.WriteFile(path, data)
	}
	return w.sandbox.WriteFile(path, data)
}

func (w *whitelistFs) WriteFileNoReplace(path string, data []byte) error {
	if w.matches(path) {
		return w.host.WriteFileNoReplace(path, data)
	}
	return w.sandbox.WriteFileNoReplace(path, data)
}

func (w *whitelistFs) ReadDir(path string) ([]os.DirEntry, error) {
	if w.matches(path) {
		return w.host.ReadDir(path)
	}
	return w.sandbox.ReadDir(path)
}

func (w *whitelistFs) Open(path string) (fs.File, error) {
	if w.matches(path) {
		return w.host.Open(path)
	}
	return w.sandbox.Open(path)
}
