package gateway

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/memstore"
)

const memoryAutoBackupCheckInterval = 30 * time.Minute

// startMemoryAutoBackup runs an opt-in periodic backup loop. The loop reloads
// config each tick so enabling/disabling or changing the interval in the
// dashboard takes effect without restarting the gateway.
func startMemoryAutoBackup(parent context.Context, configPath string) func() {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		timer := time.NewTimer(time.Minute)
		defer timer.Stop()
		ticker := time.NewTicker(memoryAutoBackupCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				runMemoryAutoBackupOnceWithContext(ctx, configPath)
			case <-ticker.C:
				runMemoryAutoBackupOnceWithContext(ctx, configPath)
			}
		}
	}()
	var stopOnce sync.Once
	return func() {
		stopOnce.Do(func() {
			cancel()
			wg.Wait()
		})
	}
}

func runMemoryAutoBackupOnce(configPath string) {
	runMemoryAutoBackupOnceWithContext(context.Background(), configPath)
}

func runMemoryAutoBackupOnceWithContext(ctx context.Context, configPath string) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return
	}
	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		logger.WarnCF(
			"memory",
			"automatic memory backup skipped: config unavailable",
			map[string]any{"error": err.Error()},
		)
		return
	}
	if !cfg.Memory.Enabled || !cfg.Memory.BackupAutoEnabled {
		return
	}
	workspace := cfg.Agents.Defaults.Workspace
	dbPath := cfg.Memory.DBPath
	pending, err := memstore.PendingRestoreFor(workspace, dbPath)
	if err != nil {
		logger.WarnCF(
			"memory",
			"automatic memory backup skipped: restore intent unreadable",
			map[string]any{"error": err.Error()},
		)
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

	// Use a private connection: OpenForWorkspace returns the process-wide
	// store used by the running agent, and closing it here would make memory
	// unavailable until the gateway restarts.
	store, err := memstore.Open(memstore.ResolveDBPath(workspace, dbPath))
	if err != nil {
		logger.WarnCF("memory", "automatic memory backup failed to open store", map[string]any{"error": err.Error()})
		return
	}
	store.SetBackupRetention(cfg.Memory.EffectiveBackupRetention())
	defer func() {
		_ = store.Close()
	}()
	info, err := store.CreateBackup(ctx)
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
