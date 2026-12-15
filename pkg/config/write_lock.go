package config

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/resourcelock"
)

const configWriteLockScope = "config-write"

// ConfigWriteLockSpec returns the namespaced lock spec used to serialize
// config writers. It is intentionally separate from PathSpec(path, ...) shared
// data locks held by a running gateway/backup.
func ConfigWriteLockSpec(path string, mode resourcelock.Mode) resourcelock.Spec {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	return resourcelock.ScopedPathSpec(configWriteLockScope, abs, mode)
}

// AcquireConfigLock acquires the config writer lock in the requested mode
// using the canonical PicoClaw lock directory.
func AcquireConfigLock(
	ctx context.Context,
	path string,
	mode resourcelock.Mode,
	timeout time.Duration,
) (*resourcelock.Handle, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	// Keep the lock beside the config pair so every process resolving the
	// same config path shares one lock directory even when PICOCLAW_HOME or
	// -home differs.
	lockDir := resourcelock.LockDir(filepath.Dir(abs))
	handle, err := resourcelock.Acquire(ctx, lockDir, timeout, ConfigWriteLockSpec(path, mode))
	if err != nil {
		return nil, fmt.Errorf("config: acquire write lock: %w", err)
	}
	return handle, nil
}

// AcquireConfigReadLock takes a short shared writer lock so snapshot code can
// read config.json and .security.yml without observing a mid-save pair.
func AcquireConfigReadLock(ctx context.Context, path string, timeout time.Duration) (*resourcelock.Handle, error) {
	return AcquireConfigLock(ctx, path, resourcelock.Shared, timeout)
}

// WithConfigWriteLock serializes all writers of a config file (and its paired
// .security.yml) across processes. Callers may perform load, validation and
// save inside fn; recursive SaveConfig calls from fn are not expected.
func WithConfigWriteLock(ctx context.Context, path string, fn func() error) error {
	handle, err := AcquireConfigLock(ctx, path, resourcelock.Exclusive, 15*time.Second)
	if err != nil {
		return err
	}
	defer handle.Release()
	return fn()
}

// UpdateConfig runs a locked load-modify-validate-save cycle. Legacy config
// migration is executed before the lock because LoadConfig may rewrite the
// file while migrating old schema versions.
func UpdateConfig(ctx context.Context, path string, mutate func(*Config) error) error {
	if _, err := LoadConfig(path); err != nil {
		return err
	}
	const maxAttempts = 3
	for attempt := 0; attempt < maxAttempts; attempt++ {
		err := WithConfigWriteLock(ctx, path, func() error {
			data, readErr := os.ReadFile(path)
			var cfg *Config
			if readErr != nil {
				if !os.IsNotExist(readErr) {
					return readErr
				}
				cfg = DefaultConfig()
			} else {
				var versionInfo struct {
					Version int `json:"version"`
				}
				if err := json.Unmarshal(data, &versionInfo); err != nil {
					return err
				}
				if versionInfo.Version != CurrentVersion {
					return errConfigChangedDuringUpdate
				}
				var loadErr error
				cfg, loadErr = loadCurrentConfig(path, data)
				if loadErr != nil {
					return loadErr
				}
			}
			if mutate != nil {
				if err := mutate(cfg); err != nil {
					if errors.Is(err, ErrNoConfigChange) {
						return nil
					}
					return err
				}
			}
			return saveConfigWithoutLock(path, cfg)
		})
		if errors.Is(err, errConfigChangedDuringUpdate) {
			if _, loadErr := LoadConfig(path); loadErr != nil {
				return loadErr
			}
			continue
		}
		return err
	}
	return errConfigChangedDuringUpdate
}

// ErrNoConfigChange lets a mutator skip writing when nothing changed.
var ErrNoConfigChange = errors.New("config: no change")

var errConfigChangedDuringUpdate = errors.New("config changed during update")

func writeTempFile0600(dir, pattern string, data []byte) (string, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	name := f.Name()
	cleanup := func() { _ = os.Remove(name) }
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		cleanup()
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		cleanup()
		return "", err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		cleanup()
		return "", err
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", err
	}
	return name, nil
}

func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}

// configRenameHook allows tests to inject a failure between the two renames.
var configRenameHook func(oldpath, newpath string) error

func renameConfigFile(oldpath, newpath string) error {
	if configRenameHook != nil {
		return configRenameHook(oldpath, newpath)
	}
	return os.Rename(oldpath, newpath)
}

// writeConfigPair stages .security.yml and config.json in the same directory,
// then publishes both with rename. If the second rename fails the first file is
// rolled back to its previous bytes/existence so metadata and secrets stay on
// the same generation.
func writeConfigPair(path string, securityData, configData []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	secPath := securityPath(path)
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return err
	}
	tag := hex.EncodeToString(suffix[:])
	cfgTmp, err := writeTempFile0600(dir, ".config-*.tmp", configData)
	if err != nil {
		return err
	}
	secTmp, err := writeTempFile0600(dir, ".security-*.tmp", securityData)
	if err != nil {
		_ = os.Remove(cfgTmp)
		return err
	}
	cleanupTemps := func() {
		_ = os.Remove(cfgTmp)
		_ = os.Remove(secTmp)
	}

	// Keep the committed files in place while publishing the new pair. Renaming
	// the old targets away first would create a visible missing-file window and
	// a half-published security/config generation for concurrent readers.
	backupCopy := func(src, dst string) error {
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o600)
	}
	cfgBak := path + ".bak-" + tag
	secBak := secPath + ".bak-" + tag
	cfgExisted := false
	secExisted := false
	cleanupBackups := func() {
		if cfgExisted {
			_ = os.Remove(cfgBak)
		}
		if secExisted {
			_ = os.Remove(secBak)
		}
	}
	if _, statErr := os.Stat(path); statErr == nil {
		if err := backupCopy(path, cfgBak); err != nil {
			cleanupTemps()
			return fmt.Errorf("config: backup current config: %w", err)
		}
		cfgExisted = true
	} else if !os.IsNotExist(statErr) {
		cleanupTemps()
		return statErr
	}
	if _, statErr := os.Stat(secPath); statErr == nil {
		if err := backupCopy(secPath, secBak); err != nil {
			cleanupBackups()
			cleanupTemps()
			return fmt.Errorf("config: backup current security config: %w", err)
		}
		secExisted = true
	} else if !os.IsNotExist(statErr) {
		cleanupBackups()
		cleanupTemps()
		return statErr
	}

	if err := renameConfigFile(secTmp, secPath); err != nil {
		cleanupBackups()
		cleanupTemps()
		return fmt.Errorf("config: publish security config: %w", err)
	}
	if err := renameConfigFile(cfgTmp, path); err != nil {
		if secExisted {
			_ = renameConfigFile(secBak, secPath)
		} else {
			_ = os.Remove(secPath)
		}
		if !cfgExisted {
			_ = os.Remove(path)
		}
		cleanupBackups()
		cleanupTemps()
		return fmt.Errorf("config: publish config: %w", err)
	}
	cleanupBackups()
	syncDir(dir)
	return nil
}

// ConfigWriteLockKey returns the canonical lock key used for a config path.
func ConfigWriteLockKey(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	return strings.TrimSpace(abs)
}
