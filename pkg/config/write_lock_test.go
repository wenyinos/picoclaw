package config

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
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
