package channels

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestBoundedCacheLRUOrderAndPeek(t *testing.T) {
	cache := NewBoundedCache[string, int](2, 0)
	cache.Put("a", 1)
	cache.Put("b", 2)

	// Peek must not refresh "a".
	if v, ok := cache.Peek("a"); !ok || v != 1 {
		t.Fatalf("Peek(a) = (%d, %v), want (1, true)", v, ok)
	}
	cache.Put("c", 3) // evicts "a"
	if _, ok := cache.Peek("a"); ok {
		t.Fatal("expected a to be evicted because Peek does not refresh LRU")
	}

	// Get refreshes "b" to MRU.
	if v, ok := cache.Get("b"); !ok || v != 2 {
		t.Fatalf("Get(b) = (%d, %v), want (2, true)", v, ok)
	}
	cache.Put("d", 4) // evicts "c"
	if _, ok := cache.Peek("c"); ok {
		t.Fatal("expected c to be evicted after Get(b)")
	}
	if _, ok := cache.Peek("b"); !ok {
		t.Fatal("expected b to remain after Get(b)")
	}
	if cache.Len() != 2 {
		t.Fatalf("Len = %d, want 2", cache.Len())
	}
}

func TestBoundedCacheAddIfAbsentAndMutate(t *testing.T) {
	cache := NewBoundedCache[string, int](3, 0)
	if !cache.AddIfAbsent("k1", 10) {
		t.Fatal("first AddIfAbsent should return true")
	}
	if cache.AddIfAbsent("k1", 20) {
		t.Fatal("second AddIfAbsent should return false")
	}
	if v, ok := cache.Peek("k1"); !ok || v != 10 {
		t.Fatalf("Peek(k1) = (%d, %v), want (10, true)", v, ok)
	}

	cache.Mutate("k1", true, func(old int, exists bool) (int, bool) {
		if !exists || old != 10 {
			t.Fatalf("unexpected Mutate input: (%d, %v)", old, exists)
		}
		return old + 5, true
	})
	if v, ok := cache.Peek("k1"); !ok || v != 15 {
		t.Fatalf("after Mutate Peek(k1) = (%d, %v), want (15, true)", v, ok)
	}

	cache.Mutate("k2", false, func(old int, exists bool) (int, bool) {
		if exists || old != 0 {
			t.Fatalf("unexpected missing Mutate input: (%d, %v)", old, exists)
		}
		return 99, true
	})
	if v, ok := cache.Peek("k2"); !ok || v != 99 {
		t.Fatalf("after insert Mutate Peek(k2) = (%d, %v), want (99, true)", v, ok)
	}

	cache.Mutate("k1", false, func(_ int, _ bool) (int, bool) {
		return 0, false
	})
	if _, ok := cache.Peek("k1"); ok {
		t.Fatal("expected k1 to be deleted by Mutate with keep=false")
	}
}

func TestBoundedCacheTTLAndPurgeExpired(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	cache := NewBoundedCache[string, string](10, 10*time.Second)
	cache.now = func() time.Time { return now }

	cache.Put("a", "1")
	cache.Put("b", "2")
	now = now.Add(6 * time.Second)
	cache.Put("c", "3")

	// Access "a" to verify MRU order stays aligned with sliding TTL.
	if v, ok := cache.Get("a"); !ok || v != "1" {
		t.Fatalf("Get(a) = (%q, %v), want (1, true)", v, ok)
	}

	now = now.Add(5 * time.Second) // t=11s: only "b" expired
	if removed := cache.PurgeExpired(); removed != 1 {
		t.Fatalf("PurgeExpired = %d, want 1", removed)
	}
	if _, ok := cache.Peek("b"); ok {
		t.Fatal("expected b to be purged")
	}
	if _, ok := cache.Peek("a"); !ok {
		t.Fatal("expected a to remain alive after Get refreshed it")
	}
	if _, ok := cache.Peek("c"); !ok {
		t.Fatal("expected c to remain alive")
	}
	if !cache.AddIfAbsent("b", "2-new") {
		t.Fatal("expected purged key b to be re-inserted")
	}
}

func TestBoundedCacheConcurrentAccess(t *testing.T) {
	cache := NewBoundedCache[string, int](64, time.Minute)
	var added atomic.Int64
	var wg sync.WaitGroup

	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				key := fmt.Sprintf("k-%d", i%32)
				if cache.AddIfAbsent(key, id) {
					added.Add(1)
				}
				cache.Put(key, i)
				_, _ = cache.Get(key)
				_, _ = cache.Peek(key)
				cache.Mutate(key, true, func(old int, exists bool) (int, bool) {
					if !exists {
						return i, true
					}
					return old + 1, i%17 != 0
				})
				if i%20 == 0 {
					_ = cache.PurgeExpired()
				}
			}
		}(g)
	}
	wg.Wait()

	if cache.Len() > 64 {
		t.Fatalf("Len = %d exceeds maxSize 64", cache.Len())
	}
	if added.Load() == 0 {
		t.Fatal("expected at least one AddIfAbsent to succeed")
	}
}
