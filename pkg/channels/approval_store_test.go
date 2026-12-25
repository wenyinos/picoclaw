package channels

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestApprovalRequesterStoreMatchAndConsume(t *testing.T) {
	var store ApprovalRequesterStore
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }

	store.Store(" ap_1 ", " user_1 ", 0)
	if !store.Match("ap_1", "user_1") {
		t.Fatal("expected Match to succeed for requester")
	}
	if store.Match("ap_1", "user_2") {
		t.Fatal("expected Match to reject non-requester")
	}
	if store.Consume("ap_1", "user_2") {
		t.Fatal("expected Consume to reject non-requester")
	}
	if !store.Match("ap_1", "user_1") {
		t.Fatal("non-requester Consume must not delete entry")
	}
	if !store.Consume("ap_1", "user_1") {
		t.Fatal("expected requester Consume to succeed")
	}
	if store.Consume("ap_1", "user_1") {
		t.Fatal("duplicate Consume must fail")
	}
	if store.Match("ap_1", "user_1") {
		t.Fatal("consumed entry must not match")
	}
}

func TestApprovalRequesterStoreExpiry(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	store := ApprovalRequesterStore{now: func() time.Time { return now }}

	store.Store("ap_exp", "user_1", 5*time.Minute)
	now = now.Add(5 * time.Minute)
	if store.Match("ap_exp", "user_1") {
		t.Fatal("entry should be expired at exact TTL boundary")
	}

	store.Store("ap_exp2", "user_1", 0) // defaults to 15m
	now = now.Add(14*time.Minute + 59*time.Second)
	if !store.Match("ap_exp2", "user_1") {
		t.Fatal("default TTL entry should still be valid before 15m")
	}
	now = now.Add(2 * time.Second)
	if store.Consume("ap_exp2", "user_1") {
		t.Fatal("default TTL entry should expire after 15m")
	}
}

func TestApprovalRequesterStoreCapacityEviction(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	store := ApprovalRequesterStore{now: func() time.Time { return now }}

	store.Store("earliest_exp", "u1", 1*time.Minute)
	for i := 1; i < maxApprovalRequesterEntries; i++ {
		store.Store(fmt.Sprintf("ap_%d", i), "u1", 10*time.Minute)
	}
	store.Store("overflow", "u1", 10*time.Minute)

	if store.Match("earliest_exp", "u1") {
		t.Fatal("expected earliest-expiring entry to be evicted at capacity")
	}
	if !store.Match("overflow", "u1") {
		t.Fatal("expected newly inserted entry to remain")
	}
	if !store.Match("ap_1", "u1") {
		t.Fatal("expected later-expiring entry to remain")
	}
}

func TestApprovalRequesterStoreDeleteAndClear(t *testing.T) {
	var store ApprovalRequesterStore
	store.Store("ap_a", "u1", time.Minute)
	store.Store("ap_b", "u2", time.Minute)

	store.Delete("ap_a")
	if store.Match("ap_a", "u1") {
		t.Fatal("deleted entry must not match")
	}
	if !store.Match("ap_b", "u2") {
		t.Fatal("unrelated entry should remain after Delete")
	}

	store.Clear()
	if store.Match("ap_b", "u2") {
		t.Fatal("cleared store must not match any entry")
	}
}

func TestApprovalRequesterStoreConcurrentConsumeSingleWinner(t *testing.T) {
	var store ApprovalRequesterStore
	store.Store("ap_race", "owner", time.Minute)

	var winners atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if idx%2 == 0 {
				if store.Consume("ap_race", "owner") {
					winners.Add(1)
				}
			} else {
				_ = store.Match("ap_race", "intruder")
				if store.Consume("ap_race", "intruder") {
					winners.Add(1)
				}
			}
		}(i)
	}
	wg.Wait()

	if got := winners.Load(); got != 1 {
		t.Fatalf("winners = %d, want 1", got)
	}
}
