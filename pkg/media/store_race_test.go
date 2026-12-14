package media

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestMediaStoreNormalizesAliasPaths(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	target := createTempFile(t, dir, "photo.jpg")
	alias := dir + string(filepath.Separator) + "sub" + string(filepath.Separator) + ".." + string(filepath.Separator) + "photo.jpg"
	link := filepath.Join(dir, "link.jpg")
	if err := os.Symlink(target, link); err != nil {
		t.Logf("symlink unavailable: %v", err)
	}

	store := NewFileMediaStore()
	ref1, err := store.Store(alias, MediaMeta{Source: "alias"}, "scope1")
	if err != nil {
		t.Fatalf("Store(alias): %v", err)
	}
	resolved, err := store.Resolve(ref1)
	if err != nil {
		t.Fatal(err)
	}
	if resolved != target {
		t.Fatalf("Resolve(alias) = %q, want normalized %q", resolved, target)
	}

	var ref2 string
	if err := os.Symlink(target, link); err == nil {
		ref2, err = store.Store(link, MediaMeta{Source: "symlink"}, "scope2")
		if err != nil {
			t.Fatalf("Store(symlink): %v", err)
		}
		resolved2, err := store.Resolve(ref2)
		if err != nil {
			t.Fatal(err)
		}
		if resolved2 != target {
			t.Fatalf("Resolve(symlink) = %q, want %q", resolved2, target)
		}
		// Both aliases share one path state: releasing scope1 must keep the file.
		if err := store.ReleaseAll("scope1"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(target); err != nil {
			t.Fatalf("file removed while symlink ref still active: %v", err)
		}
		if err := store.ReleaseAll("scope2"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Fatalf("file should be removed after final alias ref release, stat err=%v", err)
		}
		return
	}
	if err := store.ReleaseAll("scope1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("file should be removed after final ref release, stat err=%v", err)
	}
}

func TestMediaStoreCleanupAndStoreRemainConsistent(t *testing.T) {
	for i := range 100 {
		dir := t.TempDir()
		path := createTempFile(t, dir, "race.jpg")
		store := NewFileMediaStoreWithCleanup(MediaCleanerConfig{
			Enabled:  true,
			MaxAge:   1 * time.Minute,
			Interval: time.Hour,
		})
		oldNow := time.Now().Add(-2 * time.Minute)
		store.nowFunc = func() time.Time { return oldNow }
		if _, err := store.Store(path, MediaMeta{Source: "old"}, "old"); err != nil {
			t.Fatalf("initial Store: %v", err)
		}
		store.nowFunc = time.Now

		start := make(chan struct{})
		var wg sync.WaitGroup
		var newRef string
		var storeErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			newRef, storeErr = store.Store(path, MediaMeta{Source: "new"}, "new")
		}()
		go func() {
			defer wg.Done()
			<-start
			store.CleanExpired()
		}()
		close(start)
		wg.Wait()

		if storeErr == nil {
			resolved, err := store.Resolve(newRef)
			if err != nil {
				t.Fatalf("iter %d: successful ref does not resolve: %v", i, err)
			}
			if _, err := os.Stat(resolved); err != nil {
				t.Fatalf("iter %d: successful ref points to missing file: %v", i, err)
			}
			if err := store.ReleaseAll("new"); err != nil {
				t.Fatalf("iter %d: ReleaseAll: %v", i, err)
			}
		} else {
			if _, statErr := os.Stat(path); statErr == nil {
				// A failed Store while the file still exists would mean the
				// registration lost a race unexpectedly.
				t.Fatalf("iter %d: Store failed while target still exists: %v", i, storeErr)
			}
		}
	}
}

func TestMediaStoreReleaseAndStoreRemainConsistent(t *testing.T) {
	for i := range 60 {
		dir := t.TempDir()
		path := createTempFile(t, dir, "release-race.jpg")
		store := NewFileMediaStore()
		if _, err := store.Store(path, MediaMeta{Source: "old"}, "old"); err != nil {
			t.Fatalf("initial Store: %v", err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		var newRef string
		var storeErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			newRef, storeErr = store.Store(path, MediaMeta{Source: "new"}, "new")
		}()
		go func() {
			defer wg.Done()
			<-start
			_ = store.ReleaseAll("old")
		}()
		close(start)
		wg.Wait()

		if storeErr == nil {
			resolved, err := store.Resolve(newRef)
			if err != nil {
				t.Fatalf("iter %d: new ref unresolvable: %v", i, err)
			}
			if _, err := os.Stat(resolved); err != nil {
				t.Fatalf("iter %d: new ref points to deleted file: %v", i, err)
			}
			_ = store.ReleaseAll("new")
		} else if _, statErr := os.Stat(path); statErr == nil {
			t.Fatalf("iter %d: Store failed while file exists: %v", i, storeErr)
		}
	}
}
