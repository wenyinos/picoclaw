package statebackup

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/memstore"
)

func TestFullBackupRestoreRoundTrip(t *testing.T) {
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
		t.Fatalf("SaveConfig: %v", err)
	}
	// A valid .security.yml uses a known top-level section; the round trip
	// asserts the restored file differs from the later live value.
	if err := os.WriteFile(
		filepath.Join(home, ".security.yml"),
		[]byte("voice:\n  tts:\n    providers: {}\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "state"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "state", "outbound.json"), []byte(`{"state":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "skills", "custom"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(home, "skills", "custom", "SKILL.md"),
		[]byte("custom-skill"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	sessionPath := filepath.Join(workspace, "sessions", "chat.jsonl")
	if err := os.WriteFile(sessionPath, []byte(`{"role":"user","content":"hello"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := memstore.Open(memstore.ResolveDBPath(workspace, "memory/memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add(context.Background(), memstore.AddInput{
		Text: "full-migration-token", Realm: memstore.RealmReal, Layer: memstore.LayerProfile,
		Audience: "private", DomainID: memstore.DomainLegacyUnassigned, SourceType: "test",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	// A nested memory backup must never be packed into a full archive.
	if err := os.MkdirAll(filepath.Join(workspace, "memory", "backups"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(workspace, "memory", "backups", "memory-backup-old.tar.gz"),
		[]byte("old"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	info, err := CreateFullBackup(context.Background(), BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace, Retention: 2,
	})
	if err != nil {
		t.Fatalf("CreateFullBackup: %v", err)
	}
	if info.Scope != "full" || info.Files == 0 {
		t.Fatalf("unexpected backup info: %+v", info)
	}
	manifest, err := VerifyArchive(filepath.Join(home, "backups", info.Name))
	if err != nil {
		t.Fatalf("VerifyArchive: %v", err)
	}
	for _, file := range manifest.Files {
		if strings.Contains(file.Path, "memory/backups") {
			t.Fatalf("nested backup included: %s", file.Path)
		}
	}

	// Change live state so a successful restore is observable.
	if err := os.WriteFile(sessionPath, []byte(`{"role":"user","content":"changed"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(home, ".security.yml"),
		[]byte("voice:\n  tts:\n    providers: {}\n  changed: true\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	status, err := RequestFullRestore(context.Background(), BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace,
	}, info.Name, false)
	if err != nil {
		t.Fatalf("RequestFullRestore: %v", err)
	}
	if !status.Pending || !status.RestartRequired {
		t.Fatalf("unexpected status: %+v", status)
	}
	report, err := ApplyPendingFullRestore(context.Background(), home, configPath)
	if err != nil {
		t.Fatalf("ApplyPendingFullRestore: %v", err)
	}
	if !report.Applied || report.Health == nil || !report.Health.SchemaReady {
		t.Fatalf("unexpected report: %+v", report)
	}
	data, err := os.ReadFile(sessionPath)
	if err != nil {
		t.Fatalf("read restored session: %v", err)
	}
	if !strings.Contains(string(data), "hello") || strings.Contains(string(data), "changed") {
		t.Fatalf("session was not restored: %s", data)
	}
	security, err := os.ReadFile(filepath.Join(home, ".security.yml"))
	if err != nil {
		t.Fatalf("read restored security: %v", err)
	}
	if strings.Contains(string(security), "changed") {
		t.Fatalf("security file was not restored: %s", security)
	}
	loaded, err := config.LoadConfig(configPath)
	if err != nil {
		t.Fatalf("LoadConfig after restore: %v", err)
	}
	if filepath.Clean(loaded.Agents.Defaults.Workspace) != workspace {
		t.Fatalf("workspace = %q, want %q", loaded.Agents.Defaults.Workspace, workspace)
	}
	restored, err := memstore.Open(memstore.ResolveDBPath(workspace, "memory/memory.db"))
	if err != nil {
		t.Fatalf("open restored memory: %v", err)
	}
	defer restored.Close()
	db, err := sql.Open("sqlite", memstore.ResolveDBPath(workspace, "memory/memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM entries WHERE text LIKE '%full-migration-token%'`).
		Scan(&count); err != nil {
		t.Fatalf("count restored memory: %v", err)
	}
	if count != 1 {
		t.Fatalf("restored memory count = %d, want 1", count)
	}
	if _, err := os.Stat(filepath.Join(home, "backups", report.RollbackDir)); err != nil {
		t.Fatalf("rollback dir missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "state", "outbound.json")); err != nil {
		t.Fatalf("home state not restored: %v", err)
	}
	if data, err := os.ReadFile(
		filepath.Join(home, "skills", "custom", "SKILL.md"),
	); err != nil ||
		string(data) != "custom-skill" {
		t.Fatalf("home skill not restored: %v %q", err, data)
	}
}

func TestFullRestoreRelocatesToNewHome(t *testing.T) {
	oldHome := t.TempDir()
	oldWorkspace := filepath.Join(oldHome, "workspace")
	if err := os.MkdirAll(filepath.Join(oldWorkspace, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	oldConfig := filepath.Join(oldHome, "config.json")
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = oldWorkspace
	if err := config.SaveConfig(oldConfig, cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(oldWorkspace, "sessions", "relocate.jsonl"),
		[]byte("relocate-token\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	info, err := CreateFullBackup(context.Background(), BackupOptions{
		Home: oldHome, ConfigPath: oldConfig, Workspace: oldWorkspace, Retention: 2,
	})
	if err != nil {
		t.Fatal(err)
	}

	newHome := t.TempDir()
	t.Setenv(config.EnvHome, newHome)
	newWorkspace := filepath.Join(newHome, "workspace")
	newConfig := filepath.Join(newHome, "config.json")
	backupDir := filepath.Join(newHome, "backups")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(filepath.Join(oldHome, "backups", info.Name))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backupDir, info.Name), source, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := RequestFullRestore(context.Background(), BackupOptions{
		Home: newHome, ConfigPath: newConfig, Workspace: newWorkspace,
	}, info.Name, false); err != nil {
		t.Fatal(err)
	}
	report, err := ApplyPendingFullRestore(context.Background(), newHome, newConfig)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(report.Workspace) != newWorkspace {
		t.Fatalf("target workspace = %q, want %q", report.Workspace, newWorkspace)
	}
	if _, err := os.Stat(filepath.Join(newWorkspace, "sessions", "relocate.jsonl")); err != nil {
		t.Fatalf("relocated session missing: %v", err)
	}
	loaded, err := config.LoadConfig(newConfig)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(loaded.Agents.Defaults.Workspace) != newWorkspace {
		t.Fatalf("config workspace = %q, want %q", loaded.Agents.Defaults.Workspace, newWorkspace)
	}
}

func TestFullBackupRetentionAndCancel(t *testing.T) {
	home := t.TempDir()
	t.Setenv(config.EnvHome, home)
	workspace := filepath.Join(home, "workspace")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = workspace
	configPath := filepath.Join(home, "config.json")
	if err := config.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := CreateFullBackup(context.Background(), BackupOptions{
			Home: home, ConfigPath: configPath, Workspace: workspace, Retention: 2,
		}); err != nil {
			t.Fatal(err)
		}
	}
	backups, err := ListFullBackups(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 2 {
		t.Fatalf("full backups = %d, want 2", len(backups))
	}
	if _, err := RequestFullRestore(context.Background(), BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace,
	}, backups[0].Name, false); err != nil {
		t.Fatal(err)
	}
	if status, err := FullRestoreStatusFor(home); err != nil || !status.Pending {
		t.Fatalf("full restore status = %+v, err=%v", status, err)
	}
	if err := CancelFullRestore(home); err != nil {
		t.Fatal(err)
	}
	if status, err := FullRestoreStatusFor(home); err != nil || status.Pending {
		t.Fatalf("full restore after cancel = %+v, err=%v", status, err)
	}
}

func TestFullBackupCustomMemoryDBPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv(config.EnvHome, home)
	workspace := filepath.Join(home, "workspace")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = workspace
	cfg.Memory.DBPath = "data/memory.db"
	configPath := filepath.Join(home, "config.json")
	if err := config.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	dbPath := memstore.ResolveDBPath(workspace, cfg.Memory.DBPath)
	store, err := memstore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add(context.Background(), memstore.AddInput{
		Text: "custom-db-token", Realm: memstore.RealmReal, Layer: memstore.LayerProfile,
		Audience: "private", DomainID: memstore.DomainLegacyUnassigned, SourceType: "test",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := CreateFullBackup(context.Background(), BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace,
		MemoryDBPath: cfg.Memory.DBPath, Retention: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RequestFullRestore(context.Background(), BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace, MemoryDBPath: cfg.Memory.DBPath,
	}, info.Name, false); err != nil {
		t.Fatal(err)
	}
	report, err := ApplyPendingFullRestore(context.Background(), home, configPath)
	if err != nil {
		t.Fatal(err)
	}
	if report.Health == nil || !report.Health.SchemaReady {
		t.Fatalf("unexpected health: %+v", report)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM entries WHERE text LIKE '%custom-db-token%'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("custom db count = %d, want 1", count)
	}
}

func TestFullRestoreReportWriteFailureSetsWarning(t *testing.T) {
	home := t.TempDir()
	t.Setenv(config.EnvHome, home)
	workspace := filepath.Join(home, "workspace")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = workspace
	configPath := filepath.Join(home, "config.json")
	if err := config.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	dbPath := memstore.ResolveDBPath(workspace, cfg.Memory.DBPath)
	store, err := memstore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add(context.Background(), memstore.AddInput{
		Text: "full-report-warn-token", Realm: memstore.RealmReal, Layer: memstore.LayerProfile,
		Audience: "private", DomainID: memstore.DomainLegacyUnassigned, SourceType: "test",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := CreateFullBackup(context.Background(), BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace,
		MemoryDBPath: cfg.Memory.DBPath, Retention: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RequestFullRestore(context.Background(), BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace, MemoryDBPath: cfg.Memory.DBPath,
	}, info.Name, false); err != nil {
		t.Fatal(err)
	}
	// Place a non-empty directory at last-full-restore.json so os.Remove fails.
	reportDir := filepath.Join(home, "last-full-restore.json")
	if err := os.MkdirAll(filepath.Join(reportDir, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	report, err := ApplyPendingFullRestore(context.Background(), home, configPath)
	if err != nil {
		t.Fatalf("full restore should succeed even if report write fails: %v", err)
	}
	if !report.Applied {
		t.Fatalf("report.Applied = false, want true: %+v", report)
	}
	if !strings.Contains(report.Warning, "write last restore report failed:") {
		t.Fatalf("expected warning about report write failure, got %+v", report)
	}
}
