package gateway

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/memstore"
)

func TestRunMemoryAutoBackupOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv(config.EnvHome, home)
	workspace := filepath.Join(home, "workspace")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = workspace
	cfg.Memory.Enabled = true
	cfg.Memory.BackupAutoEnabled = true
	cfg.Memory.BackupIntervalHours = 24
	cfg.Memory.BackupRetention = 2
	configPath := filepath.Join(home, "config.json")
	if err := config.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		memstore.CloseCachedStore(memstore.ResolveDBPath(workspace, cfg.Memory.DBPath))
	})

	cached, err := memstore.OpenForWorkspace(workspace, memstore.DefaultConfig(workspace))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cached.Overview(context.Background()); err != nil {
		t.Fatal(err)
	}

	runMemoryAutoBackupOnce(configPath)
	if _, err := cached.Overview(context.Background()); err != nil {
		t.Fatalf("auto backup closed the cached store: %v", err)
	}
	backups, err := memstore.ListBackupsFor(workspace, cfg.Memory.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 1 {
		t.Fatalf("auto backup count = %d, want 1", len(backups))
	}
	runMemoryAutoBackupOnce(configPath)
	backups, err = memstore.ListBackupsFor(workspace, cfg.Memory.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 1 {
		t.Fatalf("auto backup ran before the interval: %d", len(backups))
	}
}
