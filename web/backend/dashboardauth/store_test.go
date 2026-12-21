//go:build !mipsle && !netbsd && !(freebsd && arm)

package dashboardauth

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

func TestStoreInitializePasswordOnlyOnce(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer store.Close()
	ctx := context.Background()

	initialized, err := store.IsInitialized(ctx)
	if err != nil {
		t.Fatalf("IsInitialized() error = %v", err)
	}
	if initialized {
		t.Fatal("new store should be uninitialized")
	}

	created, err := store.InitializePassword(ctx, "first-password")
	if err != nil {
		t.Fatalf("InitializePassword() error = %v", err)
	}
	if !created {
		t.Fatal("InitializePassword() created = false, want true")
	}

	initialized, err = store.IsInitialized(ctx)
	if err != nil {
		t.Fatalf("IsInitialized() after setup error = %v", err)
	}
	if !initialized {
		t.Fatal("store should be initialized after setup")
	}

	created, err = store.InitializePassword(ctx, "second-password")
	if err != nil {
		t.Fatalf("second InitializePassword() error = %v", err)
	}
	if created {
		t.Fatal("second InitializePassword() must not overwrite existing password")
	}

	ok, err := store.VerifyPassword(ctx, "first-password")
	if err != nil || !ok {
		t.Fatalf("VerifyPassword(first) = %v, %v; want true, nil", ok, err)
	}
	ok, err = store.VerifyPassword(ctx, "second-password")
	if err != nil || ok {
		t.Fatalf("VerifyPassword(second) = %v, %v; want false, nil", ok, err)
	}
}

func TestStoreSetPasswordChangesAuthenticatedPassword(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer store.Close()
	ctx := context.Background()

	if created, err := store.InitializePassword(ctx, "first-password"); err != nil || !created {
		t.Fatalf("InitializePassword() = %v, %v; want true, nil", created, err)
	}
	if err := store.SetPassword(ctx, "changed-password"); err != nil {
		t.Fatalf("SetPassword() error = %v", err)
	}

	ok, err := store.VerifyPassword(ctx, "changed-password")
	if err != nil || !ok {
		t.Fatalf("VerifyPassword(changed) = %v, %v; want true, nil", ok, err)
	}
	ok, err = store.VerifyPassword(ctx, "first-password")
	if err != nil || ok {
		t.Fatalf("VerifyPassword(first) = %v, %v; want false, nil", ok, err)
	}
}

func TestStoreConcurrentInitializePasswordAllowsOneWinner(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer store.Close()
	ctx := context.Background()

	const workers = 12
	type result struct {
		password string
		created  bool
		err      error
	}
	results := make(chan result, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		password := "password-" + string(rune('a'+i))
		wg.Add(1)
		go func() {
			defer wg.Done()
			created, err := store.InitializePassword(ctx, password)
			results <- result{password: password, created: created, err: err}
		}()
	}
	wg.Wait()
	close(results)

	winners := 0
	winnerPassword := ""
	for res := range results {
		if res.err != nil {
			t.Fatalf("InitializePassword() error = %v", res.err)
		}
		if res.created {
			winners++
			winnerPassword = res.password
		}
	}
	if winners != 1 {
		t.Fatalf("concurrent first setup winners = %d, want 1", winners)
	}
	ok, err := store.VerifyPassword(ctx, winnerPassword)
	if err != nil || !ok {
		t.Fatalf("VerifyPassword(winner) = %v, %v; want true, nil", ok, err)
	}
}

func TestStoreCorruptHashFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name string
		hash string
	}{
		{name: "empty hash", hash: ""},
		{name: "invalid bcrypt hash", hash: "not-a-bcrypt-hash"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, err := New(t.TempDir())
			if err != nil {
				t.Fatalf("New() error = %v", err)
			}
			defer store.Close()
			ctx := context.Background()

			if _, err := store.db.Exec(
				`INSERT INTO dashboard_credentials (id, bcrypt_hash) VALUES (1, ?)`,
				tc.hash,
			); err != nil {
				t.Fatalf("seed corrupt hash error = %v", err)
			}

			if initialized, err := store.IsInitialized(ctx); err == nil {
				t.Fatalf("IsInitialized() = %v, nil; want error for corrupt state", initialized)
			}
			created, err := store.InitializePassword(ctx, "new-password")
			if err == nil || created {
				t.Fatalf("InitializePassword() = %v, %v; want false, error for corrupt state", created, err)
			}
			if ok, err := store.VerifyPassword(ctx, "new-password"); err == nil || ok {
				t.Fatalf("VerifyPassword() = %v, %v; want false, error for corrupt state", ok, err)
			}
		})
	}
}

func TestOpenCorruptDatabaseFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, DBFilename)
	if err := os.WriteFile(path, []byte("this is not a sqlite database"), 0o600); err != nil {
		t.Fatalf("write corrupt db error = %v", err)
	}
	if _, err := New(dir); err == nil {
		t.Fatal("New() should fail on corrupt database file")
	}
}

func TestOpenCreatesRestrictedPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX file mode check not applicable on Windows")
	}
	dir := filepath.Join(t.TempDir(), "auth-subdir")
	store, err := New(dir)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer store.Close()

	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("os.Stat(dir) error = %v", err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0o700 {
		t.Fatalf("dir perm = %04o, want 0700", perm)
	}

	fileInfo, err := os.Stat(store.DBPath())
	if err != nil {
		t.Fatalf("os.Stat(db) error = %v", err)
	}
	if perm := fileInfo.Mode().Perm(); perm != 0o600 {
		t.Fatalf("db perm = %04o, want 0600", perm)
	}
}
