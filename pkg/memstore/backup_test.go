package memstore

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/resourcelock"
)

func openBackupTestStore(t *testing.T) (*Store, string, string) {
	t.Helper()
	workspace := t.TempDir()
	t.Setenv("PICOCLAW_HOME", workspace)
	dbPath := "memory/memory.db"
	store, err := Open(ResolveDBPath(workspace, dbPath))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, workspace, dbPath
}

func addBackupTestEntry(t *testing.T, store *Store, text string) {
	t.Helper()
	if _, err := store.Add(context.Background(), AddInput{
		Text:       text,
		Realm:      RealmReal,
		Layer:      "profile",
		Audience:   "private",
		DomainID:   DomainLegacyUnassigned,
		SourceType: "test",
	}); err != nil {
		t.Fatalf("Add(%q): %v", text, err)
	}
}

func TestCreateBackupRotatesAndRestores(t *testing.T) {
	store, workspace, dbPath := openBackupTestStore(t)
	addBackupTestEntry(t, store, "before-backup-token")

	var first BackupInfo
	for i := 0; i < 3; i++ {
		info, err := store.CreateBackup(context.Background())
		if err != nil {
			t.Fatalf("CreateBackup %d: %v", i, err)
		}
		if !strings.HasPrefix(info.Name, backupFilePrefix) || !strings.HasSuffix(info.Name, backupFileSuffix) {
			t.Fatalf("unexpected backup name %q", info.Name)
		}
		if info.SchemaVersion != CurrentSchemaVersion {
			t.Fatalf("schema_version = %d, want %d", info.SchemaVersion, CurrentSchemaVersion)
		}
		if i == 0 {
			first = info
		}
	}

	backups, err := store.ListBackups()
	if err != nil {
		t.Fatalf("ListBackups: %v", err)
	}
	if len(backups) != 2 {
		t.Fatalf("backups = %d, want 2 after rotation", len(backups))
	}
	if _, err := os.Stat(filepath.Join(BackupDirFor(store.Path()), first.Name)); !os.IsNotExist(err) {
		t.Fatalf("oldest backup should have been rotated away")
	}

	addBackupTestEntry(t, store, "after-backup-token")
	status, err := store.RequestRestore(context.Background(), backups[0].Name, false)
	if err != nil {
		t.Fatalf("RequestRestore: %v", err)
	}
	if !status.Pending || !status.RestartRequired {
		t.Fatalf("restore status = %+v", status)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close before apply: %v", err)
	}

	report, err := ApplyPendingRestore(context.Background(), workspace, dbPath)
	if err != nil {
		t.Fatalf("ApplyPendingRestore: %v", err)
	}
	if !report.Applied || report.Migrated {
		t.Fatalf("restore report = %+v", report)
	}
	if _, err := os.Stat(
		filepath.Join(filepath.Dir(ResolveDBPath(workspace, dbPath)), restorePendingName),
	); !os.IsNotExist(
		err,
	) {
		t.Fatalf("restore intent should be removed after apply")
	}

	restored, err := Open(ResolveDBPath(workspace, dbPath))
	if err != nil {
		t.Fatalf("Open restored: %v", err)
	}
	defer restored.Close()
	var before, after int
	if err := restored.db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM entries WHERE text LIKE '%before-backup-token%'`).Scan(&before); err != nil {
		t.Fatalf("count before: %v", err)
	}
	if err := restored.db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM entries WHERE text LIKE '%after-backup-token%'`).Scan(&after); err != nil {
		t.Fatalf("count after: %v", err)
	}
	if before != 1 || after != 0 {
		t.Fatalf("restored rows before=%d after=%d, want 1/0", before, after)
	}
	rollback := filepath.Join(BackupDirFor(restored.Path()), report.RollbackDir)
	if _, err := os.Stat(filepath.Join(rollback, "memory.db")); err != nil {
		t.Fatalf("rollback copy missing: %v", err)
	}
}

func TestRequestRestoreRejectsUnsafeName(t *testing.T) {
	store, _, _ := openBackupTestStore(t)
	for _, name := range []string{"../memory-backup-x.tar.gz", "/tmp/memory-backup-x.tar.gz", "other.tar.gz"} {
		if _, err := store.RequestRestore(context.Background(), name, false); err == nil {
			t.Fatalf("RequestRestore(%q) accepted an unsafe name", name)
		}
	}
}

func TestRequestRestoreRejectsCorruptArchive(t *testing.T) {
	store, _, _ := openBackupTestStore(t)
	info, err := store.CreateBackup(context.Background())
	if err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}
	path := filepath.Join(BackupDirFor(store.Path()), info.Name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	data[len(data)-1] ^= 0xff
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := store.RequestRestore(context.Background(), info.Name, false); err == nil {
		t.Fatalf("RequestRestore accepted a corrupt archive")
	}
}

func TestListBackupsMissingDir(t *testing.T) {
	backups, err := ListBackupsFor(t.TempDir(), "memory/memory.db")
	if err != nil {
		t.Fatalf("ListBackupsFor: %v", err)
	}
	if len(backups) != 0 {
		t.Fatalf("backups = %d, want 0", len(backups))
	}
}

func TestRequestRestoreRejectsStaleLedger(t *testing.T) {
	store, _, _ := openBackupTestStore(t)
	addBackupTestEntry(t, store, "stale-ledger-token")
	info, err := store.CreateBackup(context.Background())
	if err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}
	if err := store.ensureLedger(); err != nil {
		t.Fatalf("ensureLedger: %v", err)
	}
	if _, err := store.ledger.RecordIntent(context.Background(), ForgetIntent{
		SelectorType:   "content_digest",
		SelectorDigest: "0123456789abcdef",
		RequestID:      "stale-ledger-test",
	}); err != nil {
		t.Fatalf("RecordIntent: %v", err)
	}
	if _, err := store.RequestRestore(context.Background(), info.Name, false); err == nil ||
		!strings.Contains(err.Error(), "older than the active forget ledger") {
		t.Fatalf("stale backup restore error = %v", err)
	}
}

func TestRestoreV3ArchiveRequiresMigrate(t *testing.T) {
	t.Setenv("PICOCLAW_HOME", t.TempDir())
	workspace := t.TempDir()
	dbPath := "memory/memory.db"
	resolved := ResolveDBPath(workspace, dbPath)
	if err := os.MkdirAll(filepath.Dir(resolved), 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	createV3DB(t, resolved)

	store, err := Open(resolved)
	if err != nil {
		t.Fatalf("Open v3: %v", err)
	}
	info, err := store.CreateBackup(context.Background())
	if err != nil {
		t.Fatalf("CreateBackup v3: %v", err)
	}
	if info.SchemaVersion != 3 {
		t.Fatalf("backup schema = %d, want 3", info.SchemaVersion)
	}
	if _, err := store.RequestRestore(context.Background(), info.Name, false); err == nil ||
		!strings.Contains(err.Error(), "schema v3") {
		t.Fatalf("v3 restore without migrate error = %v", err)
	}
	if _, err := store.RequestRestore(context.Background(), info.Name, true); err != nil {
		t.Fatalf("v3 restore with migrate: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	report, err := ApplyPendingRestore(context.Background(), workspace, dbPath)
	if err != nil {
		t.Fatalf("ApplyPendingRestore v3: %v", err)
	}
	if !report.Applied || !report.Migrated || report.SchemaVersion != CurrentSchemaVersion {
		t.Fatalf("v3 restore report = %+v", report)
	}
	restored, err := Open(resolved)
	if err != nil {
		t.Fatalf("Open migrated: %v", err)
	}
	defer restored.Close()
	if restored.PendingMigration() {
		t.Fatal("restored database still needs migration")
	}
}

func TestCreateBackupUsesConfiguredRetention(t *testing.T) {
	store, _, _ := openBackupTestStore(t)
	store.SetBackupRetention(3)
	for i := 0; i < 4; i++ {
		if _, err := store.CreateBackup(context.Background()); err != nil {
			t.Fatalf("CreateBackup %d: %v", i, err)
		}
	}
	backups, err := store.ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 3 {
		t.Fatalf("backups = %d, want 3", len(backups))
	}
}

func TestCreateBackupHonorsCrossProcessLock(t *testing.T) {
	store, _, _ := openBackupTestStore(t)
	oldTimeout := backupLockTimeout
	backupLockTimeout = 50 * time.Millisecond
	t.Cleanup(func() { backupLockTimeout = oldTimeout })
	home := resourcelock.DefaultHome()
	lock, err := resourcelock.Acquire(context.Background(), resourcelock.LockDir(home), time.Second,
		resourcelock.PathSpec(filepath.Join(home, "backups"), resourcelock.Exclusive))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if _, err := store.CreateBackup(context.Background()); err == nil ||
		!strings.Contains(err.Error(), "another memory backup or restore is running") {
		t.Fatalf("CreateBackup with held lock error = %v", err)
	}
}

func TestCancelPendingRestore(t *testing.T) {
	store, workspace, dbPath := openBackupTestStore(t)
	info, err := store.CreateBackup(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RequestRestore(context.Background(), info.Name, false); err != nil {
		t.Fatal(err)
	}
	if status, err := PendingRestoreFor(workspace, dbPath); err != nil || !status.Pending {
		t.Fatalf("pending status = %+v, err=%v", status, err)
	}
	if _, err := CancelPendingRestore(workspace, dbPath); err != nil {
		t.Fatal(err)
	}
	if status, err := PendingRestoreFor(workspace, dbPath); err != nil || status.Pending {
		t.Fatalf("pending after cancel = %+v, err=%v", status, err)
	}
}

func TestRestoreWritesHealthReport(t *testing.T) {
	store, workspace, dbPath := openBackupTestStore(t)
	addBackupTestEntry(t, store, "health-report-token")
	info, err := store.CreateBackup(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RequestRestore(context.Background(), info.Name, false); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyPendingRestore(context.Background(), workspace, dbPath); err != nil {
		t.Fatal(err)
	}
	report, err := LastRestoreReport(workspace, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if report == nil || report.Health == nil {
		t.Fatalf("missing health report: %+v", report)
	}
	if !report.Health.SchemaReady || !report.Health.LedgerReady {
		t.Fatalf("unexpected health: %+v", report.Health)
	}
}

func TestRestoreReportWriteFailureSetsWarning(t *testing.T) {
	store, workspace, dbPath := openBackupTestStore(t)
	addBackupTestEntry(t, store, "report-warn-token")
	info, err := store.CreateBackup(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RequestRestore(context.Background(), info.Name, false); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	// Place a non-empty directory at last-restore.json so os.Remove fails.
	reportDir := filepath.Join(filepath.Dir(ResolveDBPath(workspace, dbPath)), "last-restore.json")
	if err := os.MkdirAll(filepath.Join(reportDir, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	report, err := ApplyPendingRestore(context.Background(), workspace, dbPath)
	if err != nil {
		t.Fatalf("restore should succeed even if report write fails: %v", err)
	}
	if !report.Applied {
		t.Fatalf("report.Applied = false, want true: %+v", report)
	}
	if !strings.Contains(report.Warning, "write last restore report failed:") {
		t.Fatalf("expected warning about report write failure, got %+v", report)
	}
}
