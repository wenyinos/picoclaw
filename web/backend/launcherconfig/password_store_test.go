package launcherconfig

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

func TestPasswordStoreInitializeOnlyOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	store := NewPasswordStore(path, Default())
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

	if runtime.GOOS != "windows" {
		stat, err := os.Stat(path)
		if err != nil {
			t.Fatalf("Stat() error = %v", err)
		}
		if perm := stat.Mode().Perm(); perm != 0o600 {
			t.Fatalf("config file perm = %o, want 600", perm)
		}
	}
}

func TestPasswordStoreConcurrentInitializeAllowsOneWinner(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	const workers = 8
	type result struct {
		password string
		created  bool
		err      error
	}
	results := make(chan result, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		password := "password-" + string(rune('a'+i))
		store := NewPasswordStore(path, Default())
		wg.Add(1)
		go func() {
			defer wg.Done()
			created, err := store.InitializePassword(context.Background(), password)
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
	store := NewPasswordStore(path, Default())
	ok, err := store.VerifyPassword(context.Background(), winnerPassword)
	if err != nil || !ok {
		t.Fatalf("VerifyPassword(winner) = %v, %v; want true, nil", ok, err)
	}
}

func TestPasswordStoreSetPasswordChangesPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	store := NewPasswordStore(path, Default())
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
	if _, err := Load(path, Default()); err != nil {
		t.Fatalf("Load() after atomic save error = %v", err)
	}
}

func TestPasswordStoreCorruptStateFailsClosed(t *testing.T) {
	t.Run("invalid json", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), FileName)
		if err := os.WriteFile(path, []byte("{not-json"), 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		store := NewPasswordStore(path, Default())
		ctx := context.Background()

		if initialized, err := store.IsInitialized(ctx); err == nil {
			t.Fatalf("IsInitialized() = %v, nil; want error", initialized)
		}
		if created, err := store.InitializePassword(ctx, "new-password"); err == nil || created {
			t.Fatalf("InitializePassword() = %v, %v; want false, error", created, err)
		}
		if ok, err := store.VerifyPassword(ctx, "new-password"); err == nil || ok {
			t.Fatalf("VerifyPassword() = %v, %v; want false, error", ok, err)
		}
	})

	t.Run("corrupt stored hash", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), FileName)
		data := []byte(`{"port":18800,"dashboard_password_hash":"not-a-bcrypt-hash"}`)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		store := NewPasswordStore(path, Default())
		ctx := context.Background()

		if initialized, err := store.IsInitialized(ctx); err == nil {
			t.Fatalf("IsInitialized() = %v, nil; want error", initialized)
		}
		if created, err := store.InitializePassword(ctx, "new-password"); err == nil || created {
			t.Fatalf("InitializePassword() = %v, %v; want false, error", created, err)
		}
		if ok, err := store.VerifyPassword(ctx, "new-password"); err == nil || ok {
			t.Fatalf("VerifyPassword() = %v, %v; want false, error", ok, err)
		}
		loaded, err := Load(path, Default())
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if loaded.DashboardPasswordHash != "not-a-bcrypt-hash" {
			t.Fatalf("corrupt hash was overwritten: %q", loaded.DashboardPasswordHash)
		}
	})
}
