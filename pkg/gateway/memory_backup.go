package gateway

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/memstore"
)

const memoryAutoBackupCheckInterval = 30 * time.Minute

// startMemoryAutoBackup runs an opt-in periodic backup loop. The loop reloads
// config each tick so enabling/disabling or changing the interval in the
// dashboard takes effect without restarting the gateway.
func startMemoryAutoBackup(configPath string) func() {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		timer := time.NewTimer(time.Minute)
		defer timer.Stop()
		ticker := time.NewTicker(memoryAutoBackupCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				runMemoryAutoBackupOnce(configPath)
			case <-ticker.C:
				runMemoryAutoBackupOnce(configPath)
			}
		}
	}()
	return cancel
}

func runMemoryAutoBackupOnce(configPath string) {
	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		logger.WarnCF("memory", "automatic memory backup skipped: config unavailable", map[string]any{"error": err.Error()})
		return
	}
	if !cfg.Memory.Enabled || !cfg.Memory.BackupAutoEnabled {
		return
	}
	workspace := cfg.Agents.Defaults.Workspace
	dbPath := cfg.Memory.DBPath
	pending, err := memstore.PendingRestoreFor(workspace, dbPath)
	if err != nil {
		logger.WarnCF("memory", "automatic memory backup skipped: restore intent unreadable", map[string]any{"error": err.Error()})
		return
	}
	if pending.Pending {
		return
	}
	backups, err := memstore.ListBackupsFor(workspace, dbPath)
	if err != nil {
		logger.WarnCF("memory", "automatic memory backup skipped: list failed", map[string]any{"error": err.Error()})
		return
	}
	interval := time.Duration(cfg.Memory.EffectiveBackupIntervalHours()) * time.Hour
	if len(backups) > 0 && backups[0].Error == "" {
		path := filepath.Join(memstore.BackupDirFor(memstore.ResolveDBPath(workspace, dbPath)), backups[0].Name)
		if stat, statErr := os.Stat(path); statErr == nil && time.Since(stat.ModTime()) < interval {
			return
		}
	}

	storeCfg := memstore.DefaultConfig(workspace)
	storeCfg.DBPath = dbPath
	storeCfg.BackupRetention = cfg.Memory.EffectiveBackupRetention()
	store, err := memstore.OpenForWorkspace(workspace, storeCfg)
	if err != nil {
		logger.WarnCF("memory", "automatic memory backup failed to open store", map[string]any{"error": err.Error()})
		return
	}
	info, err := store.CreateBackup(context.Background())
	if err != nil {
		logger.WarnCF("memory", "automatic memory backup failed", map[string]any{"error": err.Error()})
		return
	}
	logger.InfoCF("memory", "automatic memory backup created", map[string]any{
		"name":           info.Name,
		"schema_version": info.SchemaVersion,
		"size":           info.Size,
	})
}
