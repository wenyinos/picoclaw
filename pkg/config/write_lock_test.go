package config

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/resourcelock"
)

func TestUpdateConfigSerializesConcurrentWriters(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := DefaultConfig()
	cfg.Agents.Defaults.MaxParallelTurns = 0
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	const workers = 12
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- UpdateConfig(context.Background(), path, func(c *Config) error {
				c.Agents.Defaults.MaxParallelTurns++
				return nil
			})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("UpdateConfig: %v", err)
		}
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if got.Agents.Defaults.MaxParallelTurns != workers {
		t.Fatalf("MaxParallelTurns = %d, want %d (lost update)", got.Agents.Defaults.MaxParallelTurns, workers)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config mode = %o, want 600", info.Mode().Perm())
	}
	secPath := securityPath(path)
	secInfo, err := os.Stat(secPath)
	if err != nil {
		t.Fatal(err)
	}
	if secInfo.Mode().Perm() != 0o600 {
		t.Fatalf("security mode = %o, want 600", secInfo.Mode().Perm())
	}
}

func TestSaveConfigPairRollsBackWhenConfigRenameFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := DefaultConfig()
	cfg.Agents.Defaults.MaxParallelTurns = 2
	cfg.ModelList = nil
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	secPath := securityPath(path)
	if err := os.WriteFile(secPath, []byte("model_list: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldCfg, _ := os.ReadFile(path)
	oldSec, _ := os.ReadFile(secPath)

	cfg2 := *cfg
	cfg2.Agents.Defaults.MaxParallelTurns = 7
	failed := false
	configRenameHook = func(oldpath, newpath string) error {
		if newpath == path && !failed {
			failed = true
			return os.ErrPermission
		}
		return os.Rename(oldpath, newpath)
	}
	defer func() { configRenameHook = nil }()
	if err := SaveConfig(path, &cfg2); err == nil {
		t.Fatal("SaveConfig succeeded despite injected config rename failure")
	}
	gotCfg, _ := os.ReadFile(path)
	gotSec, _ := os.ReadFile(secPath)
	if string(gotCfg) != string(oldCfg) || string(gotSec) != string(oldSec) {
		t.Fatalf("partial commit: config changed=%v security changed=%v", string(gotCfg) != string(oldCfg), string(gotSec) != string(oldSec))
	}
	matches, _ := filepath.Glob(filepath.Join(dir, ".*tmp"))
	if len(matches) != 0 {
		t.Fatalf("temp files leaked: %v", matches)
	}
}

func TestConfigWriteLockDoesNotConflictWithSharedDataLock(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PICOCLAW_HOME", home)
	path := filepath.Join(home, "config.json")
	cfg := DefaultConfig()
	cfg.Agents.Defaults.MaxParallelTurns = 2
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	// Simulate a running gateway holding its long-lived shared data lock on
	// the config path while the dashboard updates settings.
	dataLock, err := resourcelock.Acquire(context.Background(), resourcelock.LockDir(home), time.Second,
		resourcelock.PathSpec(path, resourcelock.Shared))
	if err != nil {
		t.Fatalf("acquire data shared lock: %v", err)
	}
	defer dataLock.Release()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if updateErr := UpdateConfig(ctx, path, func(c *Config) error {
		c.Agents.Defaults.MaxParallelTurns = 5
		return nil
	}); updateErr != nil {
		t.Fatalf("UpdateConfig while gateway shared data lock held: %v", updateErr)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if got.Agents.Defaults.MaxParallelTurns != 5 {
		t.Fatalf("MaxParallelTurns = %d, want 5", got.Agents.Defaults.MaxParallelTurns)
	}
}

func TestSaveConfigPublishKeepsConfigReadableDuringSwap(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := DefaultConfig()
	cfg.Agents.Defaults.MaxParallelTurns = 2
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	secPath := securityPath(path)
	updated := *cfg
	updated.Agents.Defaults.MaxParallelTurns = 6

	secPublished := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	var pauseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	configRenameHook = func(oldpath, newpath string) error {
		if err := os.Rename(oldpath, newpath); err != nil {
			return err
		}
		if newpath == secPath {
			pauseOnce.Do(func() {
				close(secPublished)
				<-release
			})
		}
		return nil
	}
	defer func() { configRenameHook = nil }()

	saveErr := make(chan error, 1)
	go func() {
		saveErr <- SaveConfig(path, &updated)
	}()
	select {
	case <-secPublished:
	case err := <-saveErr:
		t.Fatalf("SaveConfig returned before second publish rename: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for security publish")
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("config.json missing during pair swap: %v", err)
	}
	readerStarted := make(chan struct{})
	readerDone := make(chan error, 1)
	go func() {
		close(readerStarted)
		got, err := LoadConfig(path)
		if err != nil {
			readerDone <- err
			return
		}
		if got.Agents.Defaults.MaxParallelTurns != 6 {
			readerDone <- fmt.Errorf("concurrent reader saw MaxParallelTurns=%d, want 6 after writer completes", got.Agents.Defaults.MaxParallelTurns)
			return
		}
		readerDone <- nil
	}()
	<-readerStarted
	select {
	case err := <-readerDone:
		t.Fatalf("LoadConfig bypassed the config writer lock: %v", err)
	case <-time.After(150 * time.Millisecond):
	}

	releaseOnce.Do(func() { close(release) })
	if err := <-saveErr; err != nil {
		t.Fatalf("SaveConfig update: %v", err)
	}
	if err := <-readerDone; err != nil {
		t.Fatalf("concurrent LoadConfig: %v", err)
	}
	final, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig final: %v", err)
	}
	if final.Agents.Defaults.MaxParallelTurns != 6 {
		t.Fatalf("final MaxParallelTurns = %d, want 6", final.Agents.Defaults.MaxParallelTurns)
	}
}
