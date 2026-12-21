package fstools

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/sipeed/picoclaw/pkg/fileutil"
)

// hostFs is an unrestricted fileReadWriter that operates directly on the host filesystem.
type hostFs struct{}

func (h *hostFs) ReadFile(path string) ([]byte, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("failed to read file: file not found: %w", err)
		}
		if os.IsPermission(err) {
			return nil, fmt.Errorf("failed to read file: access denied: %w", err)
		}
		return nil, fmt.Errorf("failed to read file: %w", err)
	}
	return content, nil
}

func (h *hostFs) ReadDir(path string) ([]os.DirEntry, error) {
	return os.ReadDir(path)
}

func isProtectedMemoryDBPath(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	clean := filepath.ToSlash(filepath.Clean(path))
	base := filepath.Base(clean)
	parent := filepath.Base(filepath.Dir(clean))
	if parent != "memory" {
		return false
	}
	return strings.HasPrefix(base, "memory.db") || strings.HasPrefix(base, "forget-ledger.db")
}

func protectedMemoryDBError(path string) error {
	return fmt.Errorf("access denied: refusing to directly modify protected memory database file %q", path)
}

func (h *hostFs) WriteFile(path string, data []byte) error {
	if isProtectedMemoryDBPath(path) {
		return protectedMemoryDBError(path)
	}
	// Use unified atomic write utility with explicit sync for flash storage reliability.
	// Using 0o600 (owner read/write only) for secure default permissions.
	return fileutil.WriteFileAtomic(path, data, 0o600)
}

func (h *hostFs) WriteFileNoReplace(path string, data []byte) error {
	if isProtectedMemoryDBPath(path) {
		return protectedMemoryDBError(path)
	}
	return fileutil.WriteFileAtomicNoReplace(path, data, 0o600)
}

func (h *hostFs) Open(path string) (fs.File, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("failed to open file: file not found: %w", err)
		}
		if os.IsPermission(err) {
			return nil, fmt.Errorf("failed to open file: access denied: %w", err)
		}
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	return f, nil
}
