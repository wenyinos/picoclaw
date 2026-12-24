package channels

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
)

func TestPairingStore_RequestCooldownApproveAndRevoke(t *testing.T) {
	home := t.TempDir()
	now := time.Date(2026, 12, 25, 3, 0, 0, 0, time.UTC)

	gwStore := NewPairingStore(home)
	gwStore.nowFunc = func() time.Time { return now }

	webStore := NewPairingStore(home)
	webStore.nowFunc = func() time.Time { return now }

	alice := bus.SenderInfo{
		Platform:    "telegram",
		PlatformID:  "12345",
		CanonicalID: "telegram:12345",
		Username:    "alice",
		DisplayName: "Alice",
	}

	code, shouldReply, err := gwStore.RequestPairing("telegram", alice)
	if err != nil {
		t.Fatalf("RequestPairing() error: %v", err)
	}
	if len(code) != pairingCodeLength || !shouldReply {
		t.Fatalf("got code=%q shouldReply=%v, want len=%d and true", code, shouldReply, pairingCodeLength)
	}

	// Within cooldown: reuse code and suppress duplicate replies.
	now = now.Add(20 * time.Second)
	code2, shouldReply2, err := gwStore.RequestPairing("telegram", alice)
	if err != nil {
		t.Fatalf("RequestPairing(cooldown) error: %v", err)
	}
	if code2 != code || shouldReply2 {
		t.Fatalf("cooldown mismatch: code=%q shouldReply=%v", code2, shouldReply2)
	}

	// After cooldown: still same code, reply enabled again.
	now = now.Add(50 * time.Second)
	code3, shouldReply3, err := gwStore.RequestPairing("telegram", alice)
	if err != nil {
		t.Fatalf("RequestPairing(post-cooldown) error: %v", err)
	}
	if code3 != code || !shouldReply3 {
		t.Fatalf("post-cooldown mismatch: code=%q shouldReply=%v", code3, shouldReply3)
	}

	// Web process approves; gateway store picks up change automatically.
	approved, err := webStore.Approve("telegram", code)
	if err != nil {
		t.Fatalf("Approve() error: %v", err)
	}
	if approved.CanonicalID != alice.CanonicalID {
		t.Fatalf("approved canonical = %q, want %q", approved.CanonicalID, alice.CanonicalID)
	}
	if !gwStore.IsApproved("telegram", alice) {
		t.Fatal("gateway store should see approval without restart")
	}
	if gwStore.IsApproved("telegram_alt", alice) {
		t.Fatal("approval must stay isolated per channel instance")
	}

	// Revoke removes access on the gateway side too.
	if err := webStore.Revoke("telegram", alice.CanonicalID); err != nil {
		t.Fatalf("Revoke() error: %v", err)
	}
	if gwStore.IsApproved("telegram", alice) {
		t.Fatal("gateway store should reflect revocation")
	}
}

func TestPairingStore_ExpiryRejectAndPendingCap(t *testing.T) {
	home := t.TempDir()
	now := time.Date(2026, 12, 25, 3, 0, 0, 0, time.UTC)

	store := NewPairingStore(home)
	store.nowFunc = func() time.Time { return now }
	store.maxPending = 3

	sender1 := bus.SenderInfo{Platform: "qq", PlatformID: "u1", CanonicalID: "qq:u1"}
	code1, _, err := store.RequestPairing("qq", sender1)
	if err != nil {
		t.Fatalf("RequestPairing(u1): %v", err)
	}

	// Expire code1.
	now = now.Add(pairingDefaultTTL + time.Second)
	if _, err := store.Approve("qq", code1); !errors.Is(err, ErrPairingCodeNotFound) {
		t.Fatalf("Approve(expired) = %v, want ErrPairingCodeNotFound", err)
	}

	// Fill past cap of 3: oldest entry should be evicted.
	for i := 1; i <= 4; i++ {
		now = now.Add(time.Second)
		s := bus.SenderInfo{
			Platform:    "qq",
			PlatformID:  fmt.Sprintf("user-%d", i),
			CanonicalID: fmt.Sprintf("qq:user-%d", i),
		}
		if _, _, err := store.RequestPairing("qq", s); err != nil {
			t.Fatalf("RequestPairing(%d): %v", i, err)
		}
	}
	snap, err := store.List("qq")
	if err != nil {
		t.Fatalf("List(): %v", err)
	}
	if len(snap.Pending) != 3 {
		t.Fatalf("pending len = %d, want 3", len(snap.Pending))
	}
	if err := store.Reject("qq", snap.Pending[0].Code); err != nil {
		t.Fatalf("Reject(): %v", err)
	}
	snap2, err := store.List("qq")
	if err != nil {
		t.Fatalf("List(after reject): %v", err)
	}
	if len(snap2.Pending) != 2 {
		t.Fatalf("pending len after reject = %d, want 2", len(snap2.Pending))
	}
}
