package memstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func extractBackupForTest(t *testing.T, archive string) (string, BackupManifest) {
	t.Helper()
	dir := t.TempDir()
	extracted, err := extractBackupArchive(archive, dir)
	if err != nil {
		t.Fatalf("extract backup: %v", err)
	}
	return dir, extracted.Manifest
}

func writeRebuiltBackup(t *testing.T, store *Store, name, memoryPath, ledgerPath string, manifest BackupManifest) string {
	t.Helper()
	manifest.MemorySHA256, manifest.MemorySize, _ = mustFileHash(t, memoryPath)
	manifest.LedgerSHA256, manifest.LedgerSize, _ = mustFileHash(t, ledgerPath)
	schema, err := inspectSQLiteSchema(memoryPath)
	if err != nil {
		t.Fatal(err)
	}
	manifest.SchemaVersion = schema
	revision, err := readMemoryRevision(memoryPath)
	if err != nil {
		t.Fatal(err)
	}
	manifest.MemoryRevision = revision
	snap, err := ReadLedgerSnapshotFile(context.Background(), ledgerPath)
	if err != nil {
		t.Fatal(err)
	}
	manifest.PairingVersion = 1
	manifest.LedgerUUID = snap.UUID
	manifest.LedgerKeyID = snap.KeyID
	manifest.LedgerMaxSeq = snap.MaxSeq
	manifest.LedgerPending = snap.Pending
	manifest.LedgerBlocked = snap.Blocked
	manifest.LedgerApplied = snap.Applied
	manifest.LedgerObligationDigest = snap.ObligationDigest
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	final := filepath.Join(BackupDirFor(store.Path()), name)
	_ = os.Remove(final)
	if err := writeBackupArchive(final, data, []string{memoryPath, ledgerPath}); err != nil {
		t.Fatal(err)
	}
	return final
}

func mustFileHash(t *testing.T, path string) (string, int64, error) {
	t.Helper()
	sum, size, err := fileSHA256(path)
	if err != nil {
		t.Fatal(err)
	}
	return sum, size, nil
}

func TestRestoreRejectsMismatchedMemoryAndLedgerSnapshots(t *testing.T) {
	store, workspace, _ := openBackupTestStore(t)
	ctx := context.Background()
	added, err := store.Add(ctx, AddInput{
		Text: "snapshot-resurrection-token", Layer: LayerProfile,
		SourceType: SourceExplicit, EvidenceText: "snapshot-resurrection-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	infoOld, err := store.CreateBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	oldDir, oldManifest := extractBackupForTest(t, filepath.Join(BackupDirFor(store.Path()), infoOld.Name))
	oldMemoryCopy := filepath.Join(t.TempDir(), "memory-old.db")
	if err := copyFileAtomic(filepath.Join(oldDir, backupMemoryName), oldMemoryCopy); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Forget(ctx, added.Entry.ID, false); err != nil {
		t.Fatal(err)
	}
	infoNew, err := store.CreateBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	newDir, newManifest := extractBackupForTest(t, filepath.Join(BackupDirFor(store.Path()), infoNew.Name))
	mixedDir := t.TempDir()
	if err := copyFileAtomic(oldMemoryCopy, filepath.Join(mixedDir, backupMemoryName)); err != nil {
		t.Fatal(err)
	}
	if err := copyFileAtomic(filepath.Join(newDir, backupLedgerName), filepath.Join(mixedDir, backupLedgerName)); err != nil {
		t.Fatal(err)
	}
	_ = oldManifest
	name := "memory-backup-mixed.tar.gz"
	writeRebuiltBackup(t, store, name, filepath.Join(mixedDir, backupMemoryName),
		filepath.Join(mixedDir, backupLedgerName), newManifest)
	if _, err := store.RequestRestore(ctx, name, false); err == nil {
		t.Fatal("mismatched memory/ledger snapshot must be rejected")
	} else if !strings.Contains(err.Error(), "applied_forget_unverified") {
		t.Fatalf("unexpected mismatch error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(store.Path()), restorePendingName)); !os.IsNotExist(err) {
		t.Fatalf("pending restore must not be staged: %v", err)
	}

	// A live mismatched pair must also fail closed at startup and block normal
	// retrieval.
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	dbPath := ResolveDBPath(workspace, "memory/memory.db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(dbPath + suffix)
	}
	if err := copyFileAtomic(oldMemoryCopy, dbPath); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	status, err := reopened.RecoveryStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.Ready || status.AppliedUnverified == 0 {
		t.Fatalf("status = %+v", status)
	}
	svc := NewMemoryService(reopened, DefaultConfig(""))
	if _, err := svc.Search(ctx, MemoryContext{
		DomainID: DomainLegacyUnassigned, ChatKind: ChatKindAdmin, Purpose: "maintenance",
	}, SearchOptions{Query: "snapshot-resurrection"}); !errors.Is(err, ErrMemoryNotReady) {
		t.Fatalf("search on mismatched pair error = %v, want ErrMemoryNotReady", err)
	}
}

func TestRestoreRejectsStructuralInvalidArchive(t *testing.T) {
	store, _, _ := openBackupTestStore(t)
	ctx := context.Background()
	addBackupTestEntry(t, store, "structural-check-token")
	info, err := store.CreateBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dir, manifest := extractBackupForTest(t, filepath.Join(BackupDirFor(store.Path()), info.Name))
	memPath := filepath.Join(dir, backupMemoryName)
	db, err := openSQLiteForTest(memPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM memory_domains WHERE domain_id=?`, DomainLegacyUnassigned); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	name := "memory-backup-structural.tar.gz"
	writeRebuiltBackup(t, store, name, memPath, filepath.Join(dir, backupLedgerName), manifest)
	if _, err := store.RequestRestore(ctx, name, false); err == nil {
		t.Fatal("structurally invalid archive must be rejected")
	} else if !strings.Contains(err.Error(), "structural") && !strings.Contains(err.Error(), "domain") {
		t.Fatalf("unexpected structural error: %v", err)
	}
}

func TestRestoreKeepsPendingObligationsUnready(t *testing.T) {
	store, workspace, dbPath := openBackupTestStore(t)
	ctx := context.Background()
	added, err := store.Add(ctx, AddInput{
		Text: "pending-obligation-token", Layer: LayerProfile, SessionKey: "pending-session",
		SourceType: SourceExplicit, EvidenceText: "pending-obligation-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Forget(ctx, added.Entry.ID, false); err != nil {
		t.Fatal(err)
	}
	info, err := store.CreateBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RequestRestore(ctx, info.Name, false); err != nil {
		t.Fatalf("RequestRestore: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	report, err := ApplyPendingRestore(ctx, workspace, dbPath)
	if err != nil {
		t.Fatalf("ApplyPendingRestore: %v", err)
	}
	if !report.Applied || report.Health == nil || report.Health.Ready || report.Health.PendingCleanup == 0 {
		t.Fatalf("report = %+v health=%+v", report, report.Health)
	}
	reopened, err := Open(ResolveDBPath(workspace, dbPath))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err := reopened.RequireOperational(ctx); !errors.Is(err, ErrMemoryNotReady) {
		t.Fatalf("RequireOperational = %v, want ErrMemoryNotReady", err)
	}
}

func TestRestoreForeignIdentityRequiresUninitializedInstall(t *testing.T) {
	ctx := context.Background()
	source, _, _ := openBackupTestStore(t)
	addBackupTestEntry(t, source, "foreign-identity-token")
	info, err := source.CreateBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	archiveBytes, err := os.ReadFile(filepath.Join(BackupDirFor(source.Path()), info.Name))
	if err != nil {
		t.Fatal(err)
	}

	copyArchive := func(dst *Store) string {
		dir := BackupDirFor(dst.Path())
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, info.Name)
		if err := os.WriteFile(path, archiveBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		return info.Name
	}

	// A truly clean store may migrate to the archive identity.
	clean, cleanWS, cleanDB := openBackupTestStore(t)
	name := copyArchive(clean)
	if _, err := clean.RequestRestore(ctx, name, false); err != nil {
		t.Fatalf("clean target restore request: %v", err)
	}
	if err := clean.Close(); err != nil {
		t.Fatal(err)
	}
	report, err := ApplyPendingRestore(ctx, cleanWS, cleanDB)
	if err != nil || !report.Applied {
		t.Fatalf("clean target apply = %+v err=%v", report, err)
	}
	restored, err := Open(ResolveDBPath(cleanWS, cleanDB))
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	var entries int
	if err := restored.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM entries`).Scan(&entries); err != nil || entries != 1 {
		t.Fatalf("restored entries = %d err=%v", entries, err)
	}

	// A store that forgot all its entries is not an uninitialized install.
	forgotten, _, _ := openBackupTestStore(t)
	entry, err := forgotten.Add(ctx, AddInput{Text: "forgotten-to-zero", Layer: LayerProfile})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := forgotten.Forget(ctx, entry.Entry.ID, false); err != nil {
		t.Fatal(err)
	}
	name = copyArchive(forgotten)
	if _, err := forgotten.RequestRestore(ctx, name, false); err == nil {
		t.Fatal("foreign identity into a forgotten-to-zero store must be rejected")
	}
}

func TestRestoreRejectsMissingCorruptOrMismatchedLedger(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		mutate func(*Store) error
	}{
		{
			name: "missing",
			mutate: func(s *Store) error {
				return os.Remove(LedgerPathFor(s.Path()))
			},
		},
		{
			name: "corrupt",
			mutate: func(s *Store) error {
				return os.WriteFile(LedgerPathFor(s.Path()), []byte("not a sqlite ledger"), 0o600)
			},
		},
		{
			name: "key-id-mismatch",
			mutate: func(s *Store) error {
				db, err := openSQLiteForTest(LedgerPathFor(s.Path()))
				if err != nil {
					return err
				}
				defer db.Close()
				_, err = db.Exec(`UPDATE ledger_meta SET value='k_mismatch' WHERE key='key_id'`)
				return err
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store, _, _ := openBackupTestStore(t)
			addBackupTestEntry(t, store, "ledger-"+tc.name)
			info, err := store.CreateBackup(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			for _, suffix := range []string{"-wal", "-shm"} {
				_ = os.Remove(LedgerPathFor(store.Path()) + suffix)
			}
			if err := tc.mutate(store); err != nil {
				t.Fatal(err)
			}
			if _, err := store.RequestRestore(ctx, info.Name, false); err == nil {
				t.Fatal("restore must be rejected")
			}
		})
	}
}

func openSQLiteForTest(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func TestDisasterRestoreRequiresExplicitConfirmationAndIsolatesOldLedger(t *testing.T) {
	ctx := context.Background()
	store, workspace, dbPath := openBackupTestStore(t)
	added, err := store.Add(ctx, AddInput{
		Text: "disaster-token", Layer: LayerProfile,
		SourceType: SourceExplicit, EvidenceText: "disaster-token",
	})
	if err != nil || added.Entry.ID == "" {
		t.Fatalf("add: %v", err)
	}
	info, err := store.CreateBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Corrupt the active ledger so the regular restore comparison cannot work.
	_ = store.Close()
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.Remove(LedgerPathFor(store.Path()) + suffix)
	}
	if err := os.WriteFile(LedgerPathFor(store.Path()), []byte("corrupt-ledger"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RequestRestore(ctx, info.Name, false); err == nil {
		t.Fatal("regular restore must reject an unreadable active ledger")
	}
	if _, err := store.RequestDisasterRestore(ctx, info.Name, false, "wrong phrase"); err == nil {
		t.Fatal("disaster restore must require the exact confirmation phrase")
	}
	status, err := store.RequestDisasterRestore(ctx, info.Name, false, DisasterRestoreConfirmation)
	if err != nil {
		t.Fatalf("disaster restore request: %v", err)
	}
	if !status.Pending || !status.UnverifiedLedger {
		t.Fatalf("disaster status = %+v", status)
	}
	report, err := ApplyPendingRestore(ctx, workspace, dbPath)
	if err != nil {
		t.Fatalf("disaster apply: %v", err)
	}
	if !report.Applied || !report.UnverifiedLedgerReplacement || !report.LedgerReplaced {
		t.Fatalf("disaster report = %+v", report)
	}
	rollbackLedger := filepath.Join(BackupDirFor(ResolveDBPath(workspace, dbPath)), report.RollbackDir, "forget-ledger.db")
	if data, err := os.ReadFile(rollbackLedger); err != nil || string(data) != "corrupt-ledger" {
		t.Fatalf("old ledger was not isolated in rollback: %q err=%v", data, err)
	}
	reopened, err := Open(ResolveDBPath(workspace, dbPath))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	var count int
	if err := reopened.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM entries WHERE text LIKE '%disaster-token%'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("restored count = %d err=%v", count, err)
	}
}
