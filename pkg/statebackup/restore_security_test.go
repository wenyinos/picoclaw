package statebackup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/memstore"
	"github.com/sipeed/picoclaw/pkg/resourcelock"
)

func copyFileForTest(t *testing.T, src, dst string) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFullRestoreRejectsStaleLedgerAtDifferentDBPath(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv(config.EnvHome, home)
	workspace := filepath.Join(home, "workspace")
	if err := os.MkdirAll(filepath.Join(workspace, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(home, "config.json")
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = workspace
	cfg.Memory.DBPath = "old/memory.db"
	if err := config.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	sessionPath := filepath.Join(workspace, "sessions", "chat.jsonl")
	if err := os.WriteFile(sessionPath, []byte("original-session\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldDB := memstore.ResolveDBPath(workspace, cfg.Memory.DBPath)
	store, err := memstore.Open(oldDB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add(ctx, memstore.AddInput{
		Text: "old-path-token", Realm: memstore.RealmReal, Layer: memstore.LayerProfile,
		Audience: "private", DomainID: memstore.DomainLegacyUnassigned, SourceType: "test",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := CreateFullBackup(ctx, BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace,
		MemoryDBPath: cfg.Memory.DBPath, Retention: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := VerifyArchive(filepath.Join(home, "backups", info.Name))
	if err != nil {
		t.Fatal(err)
	}
	if manifest.MemoryProof == nil {
		t.Fatal("full backup manifest is missing the memory pairing proof")
	}

	// Move the live installation to a different relative memory directory while
	// keeping the same ledger identity, then advance its ledger with a forget.
	newRel := "new/memory.db"
	newDB := memstore.ResolveDBPath(workspace, newRel)
	copyFileForTest(t, oldDB, newDB)
	copyFileForTest(t, memstore.LedgerPathFor(oldDB), memstore.LedgerPathFor(newDB))
	cfg.Memory.DBPath = newRel
	if err := config.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	store, err = memstore.Open(newDB)
	if err != nil {
		t.Fatal(err)
	}
	added, err := store.Add(ctx, memstore.AddInput{
		Text: "new-path-forget-token", Realm: memstore.RealmReal, Layer: memstore.LayerProfile,
		Audience: "private", DomainID: memstore.DomainLegacyUnassigned, SourceType: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Forget(ctx, added.Entry.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := RequestFullRestore(ctx, BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace, MemoryDBPath: newRel,
	}, info.Name, false); err == nil {
		t.Fatal("stale ledger at the old db_path must be rejected before staging")
	} else if !strings.Contains(err.Error(), "older than the active forget ledger") {
		t.Fatalf("unexpected stale ledger error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, stagedName)); !os.IsNotExist(err) {
		t.Fatalf("staged restore must not exist: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, pendingName)); !os.IsNotExist(err) {
		t.Fatalf("pending restore must not exist: %v", err)
	}
	if data, err := os.ReadFile(sessionPath); err != nil || string(data) != "original-session\n" {
		t.Fatalf("session changed before rejection: %q err=%v", data, err)
	}
}

func TestFullBackupFailsWhenMemoryDBHasNoLedger(t *testing.T) {
	home := t.TempDir()
	workspace := filepath.Join(home, "workspace")
	configPath := filepath.Join(home, "config.json")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = workspace
	if err := config.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	store, err := memstore.Open(memstore.ResolveDBPath(workspace, "memory/memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(memstore.LedgerPathFor(memstore.ResolveDBPath(workspace, "memory/memory.db"))); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateFullBackup(context.Background(), BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace, Retention: 2,
	}); err == nil {
		t.Fatal("full backup without a paired ledger must fail")
	}
}

func TestRollbackRestoresCustomExternalPaths(t *testing.T) {
	home := t.TempDir()
	outside := t.TempDir()
	configDir := filepath.Join(outside, "cfgdir")
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(configDir, "custom-config.json")
	if err := os.WriteFile(configPath, []byte(`{"old":"config"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	workspace := filepath.Join(outside, "custom-ws")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	sessionPath := filepath.Join(workspace, "session.jsonl")
	if err := os.WriteFile(sessionPath, []byte("old-session\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rollbackDir := filepath.Join(home, "backups", "pre-full-restore-test")
	if err := os.MkdirAll(rollbackDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := moveCurrentInstall(home, configPath, workspace, rollbackDir); err != nil {
		t.Fatal(err)
	}
	// Simulate a partially installed replacement.
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessionPath, []byte("new-session\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte(`{"new":"config"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rollbackFull(home, configPath, workspace, rollbackDir, []string{configPath, sessionPath}); err != nil {
		t.Fatalf("rollbackFull: %v", err)
	}
	if data, err := os.ReadFile(sessionPath); err != nil || string(data) != "old-session\n" {
		t.Fatalf("custom workspace not restored: %q err=%v", data, err)
	}
	if data, err := os.ReadFile(configPath); err != nil || string(data) != `{"old":"config"}` {
		t.Fatalf("custom config not restored: %q err=%v", data, err)
	}
	if _, err := os.Stat(filepath.Join(home, "custom-ws")); !os.IsNotExist(err) {
		t.Fatalf("rollback mislocated custom workspace under home: %v", err)
	}
}

func TestMoveCurrentInstallRejectsOverlappingPaths(t *testing.T) {
	home := t.TempDir()
	outside := t.TempDir()
	workspace := filepath.Join(outside, "custom-ws")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(workspace, "config.json")
	if err := os.WriteFile(configPath, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rollbackDir := filepath.Join(home, "backups", "pre-full-restore-overlap")
	if err := os.MkdirAll(rollbackDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := moveCurrentInstall(home, configPath, workspace, rollbackDir); err == nil {
		t.Fatal("overlapping restore paths must be rejected")
	}
	if _, err := os.Stat(configPath); err != nil {
		t.Fatalf("config was moved despite overlap rejection: %v", err)
	}
}

func TestFullRestoreMutualExclusionWithSharedRuntimeLock(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv(config.EnvHome, home)
	workspace := filepath.Join(home, "workspace")
	if err := os.MkdirAll(filepath.Join(workspace, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(home, "config.json")
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = workspace
	if err := config.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "sessions", "chat.jsonl"), []byte("original\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := CreateFullBackup(ctx, BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace, Retention: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	// A shared resource lock represents a live gateway holding its databases.
	gatewayLock, err := resourcelock.Acquire(ctx, resourcelock.LockDir(home), time.Second,
		resourcelock.PathSpec(home, resourcelock.Shared),
		resourcelock.PathSpec(filepath.Join(workspace, "sessions"), resourcelock.Shared),
		resourcelock.PathSpec(workspace, resourcelock.Shared))
	if err != nil {
		t.Fatal(err)
	}
	defer gatewayLock.Release()
	if _, err := RequestFullRestore(ctx, BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace,
	}, info.Name, false); err != nil {
		t.Fatalf("queuing restore beside a live gateway should be allowed: %v", err)
	}
	shortCtx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	if _, err := ApplyPendingFullRestore(shortCtx, home, configPath); err == nil {
		t.Fatal("apply must be rejected while shared runtime lock is held")
	}
	if data, err := os.ReadFile(filepath.Join(workspace, "sessions", "chat.jsonl")); err != nil || string(data) != "original\n" {
		t.Fatalf("workspace changed while apply was blocked: %q err=%v", data, err)
	}
	gatewayLock.Release()
	if report, err := ApplyPendingFullRestore(ctx, home, configPath); err != nil || !report.Applied {
		t.Fatalf("apply after lock release = %+v err=%v", report, err)
	}
}

func TestFullRestoreFailureRollsBackCustomPaths(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	outside := t.TempDir()
	workspace := filepath.Join(outside, "custom-ws")
	if err := os.MkdirAll(filepath.Join(workspace, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	configDir := filepath.Join(outside, "cfg")
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(configDir, "config.json")
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = workspace
	if err := config.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	originalConfig, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	sessionPath := filepath.Join(workspace, "sessions", "chat.jsonl")
	if err := os.WriteFile(sessionPath, []byte("original-content\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	backupDir := filepath.Join(home, "backups")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"home/config.json":              []byte(`{"agents":{"defaults":{"workspace":"workspace"}},"unknown_restore_failure_field":true}`),
		"workspace/sessions/chat.jsonl": []byte("restored-content\n"),
	}
	archiveName := backupPrefix + "20260102-000000" + backupSuffix
	buildTestArchive(t, filepath.Join(backupDir, archiveName), validTestManifest(files), files, nil)
	if _, err := RequestFullRestore(ctx, BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace, MemoryDBPath: "memory/memory.db",
	}, archiveName, false); err != nil {
		t.Fatalf("RequestFullRestore: %v", err)
	}
	if _, err := ApplyPendingFullRestore(ctx, home, configPath); err == nil {
		t.Fatal("restore with invalid config must fail and roll back")
	}
	if data, err := os.ReadFile(sessionPath); err != nil || string(data) != "original-content\n" {
		t.Fatalf("custom workspace not rolled back: %q err=%v", data, err)
	}
	restoredConfig, err := os.ReadFile(configPath)
	if err != nil || string(restoredConfig) != string(originalConfig) {
		t.Fatalf("custom config not rolled back: err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(home, filepath.Base(workspace))); !os.IsNotExist(err) {
		t.Fatalf("rollback misplaced custom workspace under home: %v", err)
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatal(err)
	}
	foundRollback := false
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), preRestorePrefix) {
			foundRollback = true
			if _, err := os.Stat(filepath.Join(backupDir, entry.Name(), rollbackManifestName)); err != nil {
				t.Fatalf("rollback manifest missing: %v", err)
			}
		}
	}
	if !foundRollback {
		t.Fatal("rollback directory missing after failed restore")
	}
}

func TestDisasterFullRestoreRequiresConfirmationAndIsolatesInstall(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv(config.EnvHome, home)
	workspace := filepath.Join(home, "workspace")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(home, "config.json")
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = workspace
	if err := config.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	dbPath := memstore.ResolveDBPath(workspace, "memory/memory.db")
	store, err := memstore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add(ctx, memstore.AddInput{
		Text: "disaster-full-token", Realm: memstore.RealmReal, Layer: memstore.LayerProfile,
		Audience: "private", DomainID: memstore.DomainLegacyUnassigned, SourceType: "test",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := CreateFullBackup(ctx, BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace, Retention: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Damage the active ledger so regular restore cannot compare it.
	ledgerPath := memstore.LedgerPathFor(dbPath)
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.Remove(ledgerPath + suffix)
	}
	if err := os.WriteFile(ledgerPath, []byte("corrupt-full-ledger"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := RequestFullRestore(ctx, BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace,
	}, info.Name, false); err == nil {
		t.Fatal("regular full restore must reject an unreadable active ledger")
	}
	if _, err := RequestDisasterFullRestore(ctx, BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace,
	}, info.Name, false, "wrong phrase"); err == nil {
		t.Fatal("disaster full restore requires the exact confirmation phrase")
	}
	status, err := RequestDisasterFullRestore(ctx, BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace,
	}, info.Name, false, DisasterRestoreConfirmation)
	if err != nil {
		t.Fatalf("disaster full restore request: %v", err)
	}
	if !status.Pending || !status.UnverifiedLedger {
		t.Fatalf("disaster status = %+v", status)
	}
	report, err := ApplyPendingFullRestore(ctx, home, configPath)
	if err != nil {
		t.Fatalf("disaster full apply: %v", err)
	}
	if !report.Applied || !report.UnverifiedLedgerReplacement {
		t.Fatalf("disaster full report = %+v", report)
	}
	rollbackLedger := filepath.Join(home, "backups", report.RollbackDir, "workspace", "memory", "forget-ledger.db")
	if data, err := os.ReadFile(rollbackLedger); err != nil || string(data) != "corrupt-full-ledger" {
		t.Fatalf("old install ledger not isolated: %q err=%v", data, err)
	}
	reopened, err := memstore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	statusCheck, err := reopened.RecoveryStatus(ctx)
	if err != nil || !statusCheck.LedgerReady {
		t.Fatalf("restored memory status = %+v err=%v", statusCheck, err)
	}
}
