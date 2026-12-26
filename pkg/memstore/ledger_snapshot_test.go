package memstore

import (
	"context"
	"testing"
)

func TestCompareLedgerSnapshotsSupportsKeyRotationAndRejectsForgedKeys(t *testing.T) {
	obligationOld := LedgerObligationProof{
		Seq:            1,
		RequestID:      "req-1",
		DomainID:       DomainLegacyUnassigned,
		ScopeJSON:      "{}",
		SelectorType:   "content_hmac",
		SelectorDigest: "abc",
		HashVersion:    "hmac-sha256-v1",
		KeyID:          "k_old",
		TargetManifest: "{}",
		Status:         "applied",
		AppliedSeq:     1,
		CreatedAt:      100,
	}

	// Legacy archive (no KeyIDs field) signed with retired key matches newer rotated active ledger.
	archiveLegacy := LedgerSnapshotProof{
		UUID:        "uuid-1",
		KeyID:       "k_old",
		MaxSeq:      1,
		Applied:     1,
		Obligations: []LedgerObligationProof{obligationOld},
	}
	activeRotated := LedgerSnapshotProof{
		UUID:        "uuid-1",
		KeyID:       "k_new",
		KeyIDs:      []string{"k_new", "k_old"},
		MaxSeq:      1,
		Applied:     1,
		Obligations: []LedgerObligationProof{obligationOld},
	}
	if err := CompareLedgerSnapshots(archiveLegacy, activeRotated); err != nil {
		t.Fatalf("CompareLedgerSnapshots rejected valid rotated keyring: %v", err)
	}

	// Different UUID must be rejected even if key id overlaps.
	otherUUID := archiveLegacy
	otherUUID.UUID = "uuid-2"
	if err := CompareLedgerSnapshots(otherUUID, activeRotated); err == nil {
		t.Fatal("CompareLedgerSnapshots accepted mismatched UUID")
	}

	// Unknown/forged archive KeyID must be rejected.
	forgedKey := archiveLegacy
	forgedKey.KeyID = "k_forged"
	if err := CompareLedgerSnapshots(forgedKey, activeRotated); err == nil {
		t.Fatal("CompareLedgerSnapshots accepted unknown archive KeyID")
	}

	// Obligation signed by an unknown key must be rejected.
	forgedObligation := archiveLegacy
	badOb := obligationOld
	badOb.KeyID = "k_forged"
	forgedObligation.Obligations = []LedgerObligationProof{badOb}
	if err := CompareLedgerSnapshots(forgedObligation, activeRotated); err == nil {
		t.Fatal("CompareLedgerSnapshots accepted obligation with unknown KeyID")
	}
}

func TestLedgerSnapshotPairingBackwardCompatible(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	ledger := s.ForgetLedgerRef()
	oldKeyID := ledger.KeyID()

	snapBefore, err := ledger.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	legacyPairing := snapBefore.Pairing()
	legacyPairing.KeyIDs = nil
	if !legacyPairing.matches(snapBefore) {
		t.Fatal("legacy pairing without KeyIDs failed to match snapshot")
	}

	if _, _, err := ledger.RotateKey(ctx); err != nil {
		t.Fatal(err)
	}
	replace, err := ValidateRestoreLedgerAgainstActive(ctx, s.path, snapBefore)
	if err != nil {
		t.Fatalf("ValidateRestoreLedgerAgainstActive rejected pre-rotation snapshot: %v", err)
	}
	if replace {
		t.Fatal("pre-rotation snapshot should not trigger identity replacement")
	}

	snapAfter, err := ledger.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !keySetContains(snapAfter.KeyIDs, oldKeyID) || !keySetContains(snapAfter.KeyIDs, ledger.KeyID()) {
		t.Fatalf("snapAfter.KeyIDs = %v, missing %q or %q", snapAfter.KeyIDs, oldKeyID, ledger.KeyID())
	}
}
