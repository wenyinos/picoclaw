package launcherconfig

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/sipeed/picoclaw/pkg/resourcelock"
)

const (
	passwordBcryptCost  = 12
	passwordLockTimeout = 10 * time.Second
	passwordLockDirName = ".locks"
)

// PasswordStore keeps the dashboard bcrypt hash in launcher-config.json.
// It is used on platforms where the SQLite-backed dashboard auth store is not
// available.
type PasswordStore struct {
	path     string
	fallback Config
	mu       sync.Mutex
}

// NewPasswordStore returns a config-backed password store.
func NewPasswordStore(path string, fallback Config) *PasswordStore {
	return &PasswordStore{
		path:     path,
		fallback: fallback,
	}
}

// IsInitialized reports whether a valid dashboard password hash exists in
// config. Unreadable or corrupt config/hash state fails closed with an error.
func (s *PasswordStore) IsInitialized(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	cfg, err := s.load()
	if err != nil {
		return false, err
	}
	hash := strings.TrimSpace(cfg.DashboardPasswordHash)
	if hash == "" {
		return false, nil
	}
	if err := validateStoredPasswordHash(hash); err != nil {
		return false, err
	}
	return true, nil
}

// InitializePassword atomically stores plain only when no password exists.
// A cross-process exclusive lock serializes concurrent first setups, and the
// config file is replaced atomically; at most one caller can win.
func (s *PasswordStore) InitializePassword(ctx context.Context, plain string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if len([]rune(plain)) == 0 {
		return false, errors.New("password must not be empty")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), passwordBcryptCost)
	if err != nil {
		return false, err
	}

	created := false
	err = s.withLock(ctx, func() error {
		s.mu.Lock()
		defer s.mu.Unlock()

		cfg, err := Load(s.path, s.fallback)
		if err != nil {
			return err
		}
		existing := strings.TrimSpace(cfg.DashboardPasswordHash)
		if existing != "" {
			if err := validateStoredPasswordHash(existing); err != nil {
				return err
			}
			return nil
		}
		cfg.DashboardPasswordHash = string(hash)
		cfg.LegacyLauncherToken = ""
		if err := saveConfigAtomic(s.path, cfg); err != nil {
			return err
		}
		created = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return created, nil
}

// SetPassword hashes plain with bcrypt and writes it to launcher-config.json.
// Callers must already be authenticated; use InitializePassword for the
// unauthenticated first-setup flow.
func (s *PasswordStore) SetPassword(ctx context.Context, plain string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len([]rune(plain)) == 0 {
		return errors.New("password must not be empty")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), passwordBcryptCost)
	if err != nil {
		return err
	}

	return s.withLock(ctx, func() error {
		s.mu.Lock()
		defer s.mu.Unlock()

		cfg, err := Load(s.path, s.fallback)
		if err != nil {
			return err
		}
		cfg.DashboardPasswordHash = string(hash)
		cfg.LegacyLauncherToken = ""
		return saveConfigAtomic(s.path, cfg)
	})
}

// VerifyPassword returns true iff plain matches the stored bcrypt hash.
func (s *PasswordStore) VerifyPassword(ctx context.Context, plain string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	cfg, err := s.load()
	if err != nil {
		return false, err
	}
	hash := strings.TrimSpace(cfg.DashboardPasswordHash)
	if hash == "" {
		return false, nil
	}
	err = bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain))
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return false, nil
	}
	return err == nil, err
}

func (s *PasswordStore) load() (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Load(s.path, s.fallback)
}

func (s *PasswordStore) withLock(ctx context.Context, fn func() error) error {
	lockDir := filepath.Join(filepath.Dir(s.path), passwordLockDirName)
	handle, err := resourcelock.Acquire(
		ctx,
		lockDir,
		passwordLockTimeout,
		resourcelock.PathSpec(s.path, resourcelock.Exclusive),
	)
	if err != nil {
		return fmt.Errorf("lock launcher config password store: %w", err)
	}
	defer handle.Release()
	return fn()
}

func validateStoredPasswordHash(hash string) error {
	if _, err := bcrypt.Cost([]byte(hash)); err != nil {
		return fmt.Errorf("stored dashboard password hash is corrupt: %w", err)
	}
	return nil
}

// saveConfigAtomic writes the config to a temporary file in the same directory
// and renames it into place so readers never observe a partially written file.
func saveConfigAtomic(path string, cfg Config) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".launcher-config-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := Save(tmpPath, cfg); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
