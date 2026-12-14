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

// WithConfigWriteLock serializes all writers of a config file (and its paired
// .security.yml) across processes. Callers may perform load, validation and
// save inside fn; recursive SaveConfig calls from fn are not expected.
func WithConfigWriteLock(ctx context.Context, path string, fn func() error) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	lockDir := resourcelock.LockDir(resourcelock.DefaultHome())
	handle, err := resourcelock.Acquire(ctx, lockDir, 15*time.Second,
		resourcelock.PathSpec(abs, resourcelock.Exclusive))
	if err != nil {
		return fmt.Errorf("config: acquire write lock: %w", err)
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

	cfgBak := path + ".bak-" + tag
	secBak := secPath + ".bak-" + tag
	cfgExisted := false
	secExisted := false
	if _, statErr := os.Stat(path); statErr == nil {
		if err := renameConfigFile(path, cfgBak); err != nil {
			cleanupTemps()
			return fmt.Errorf("config: stage current config: %w", err)
		}
		cfgExisted = true
	} else if !os.IsNotExist(statErr) {
		cleanupTemps()
		return statErr
	}
	if _, statErr := os.Stat(secPath); statErr == nil {
		if err := renameConfigFile(secPath, secBak); err != nil {
			if cfgExisted {
				_ = renameConfigFile(cfgBak, path)
			}
			cleanupTemps()
			return fmt.Errorf("config: stage current security config: %w", err)
		}
		secExisted = true
	} else if !os.IsNotExist(statErr) {
		if cfgExisted {
			_ = renameConfigFile(cfgBak, path)
		}
		cleanupTemps()
		return statErr
	}

	restoreOld := func() {
		if secExisted {
			_ = renameConfigFile(secBak, secPath)
		} else {
			_ = os.Remove(secPath)
		}
		if cfgExisted {
			_ = renameConfigFile(cfgBak, path)
		} else {
			_ = os.Remove(path)
		}
		cleanupTemps()
	}

	if err := renameConfigFile(secTmp, secPath); err != nil {
		restoreOld()
		return fmt.Errorf("config: publish security config: %w", err)
	}
	if err := renameConfigFile(cfgTmp, path); err != nil {
		restoreOld()
		return fmt.Errorf("config: publish config: %w", err)
	}
	if cfgExisted {
		_ = os.Remove(cfgBak)
	}
	if secExisted {
		_ = os.Remove(secBak)
	}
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
