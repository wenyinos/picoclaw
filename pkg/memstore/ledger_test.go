package memstore

import (
	"context"
	"testing"
)

func TestLedgerKeyRotationBlocksResurrectionAndValidatesHistory(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	ledger := s.ForgetLedgerRef()
	if ledger == nil {
		t.Fatal("forget ledger unavailable")
	}

	// Add and forget a memory before rotating the HMAC key.
	const text = "用户绝对不想再被提及的旧偏好"
	added, err := s.Add(ctx, AddInput{
		Text:     text,
		Layer:    LayerProfile,
		DomainID: DomainLegacyUnassigned,
	})
	if err != nil {
		t.Fatal(err)
	}
	oldDigest, oldKeyID, oldVer := ledger.Digest(text)
	if _, err := s.ForgetAtRevision(
		WithAudit(ctx, "owner@test", ""),
		added.Entry.ID,
		false,
		added.Entry.RowRevision,
	); err != nil {
		t.Fatal(err)
	}

	// Rotate the ledger key.
	gotOld, newKeyID, err := ledger.RotateKey(ctx)
	if err != nil {
		t.Fatalf("RotateKey: %v", err)
	}
	if gotOld != oldKeyID {
		t.Fatalf("old key id = %q, want %q", gotOld, oldKeyID)
	}
	if newKeyID == "" || newKeyID == oldKeyID {
		t.Fatalf("unexpected rotated key id %q (old %q)", newKeyID, oldKeyID)
	}
	keyIDs := ledger.KeyIDs()
	if len(keyIDs) != 2 || !keySetContains(keyIDs, oldKeyID) || !keySetContains(keyIDs, newKeyID) {
		t.Fatalf("KeyIDs() = %v, want {%q, %q}", keyIDs, oldKeyID, newKeyID)
	}

	// Active digest now differs, but HasDigestAcrossKeys must still match.
	newDigest, activeID, _ := ledger.Digest(text)
	if activeID != newKeyID || newDigest == oldDigest {
		t.Fatalf("active digest did not rotate: activeID=%q newDigest=%q oldDigest=%q", activeID, newDigest, oldDigest)
	}
	has, err := ledger.HasDigestAcrossKeys(ctx, text)
	if err != nil {
		t.Fatal(err)
	}
	if !has {
		t.Fatal("HasDigestAcrossKeys returned false for content forgotten under retired key")
	}

	// Add must still block resurrecting content forgotten before key rotation.
	res, err := s.Add(ctx, AddInput{
		Text:     text,
		Layer:    LayerProfile,
		DomainID: DomainLegacyUnassigned,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Action != "blocked_forget" {
		t.Fatalf("Add after key rotation = %q, want blocked_forget", res.Action)
	}

	// DigestWithKey resolves old, active, default, and rejects unknown keys.
	d, resolved, ver, ok := ledger.DigestWithKey(oldKeyID, text)
	if !ok || d != oldDigest || resolved != oldKeyID || ver != oldVer {
		t.Fatalf("DigestWithKey(old) = (%q, %q, %q, %v)", d, resolved, ver, ok)
	}
	d, resolved, _, ok = ledger.DigestWithKey("", text)
	if !ok || d != newDigest || resolved != newKeyID {
		t.Fatalf("DigestWithKey(empty) = (%q, %q, %v)", d, resolved, ok)
	}
	if _, _, _, ok := ledger.DigestWithKey("k_unknown_9999", text); ok {
		t.Fatal("DigestWithKey accepted unknown key id")
	}

	// MatchExtractionSource accepts historical key payloads and rejects unknown keys.
	if !s.MatchExtractionSource(ExtractionJobPayload{
		SourceDigest: oldDigest,
		KeyID:        oldKeyID,
		HashVersion:  oldVer,
	}, text) {
		t.Fatal("MatchExtractionSource rejected payload signed with retired key")
	}
	if s.MatchExtractionSource(ExtractionJobPayload{
		SourceDigest: oldDigest,
		KeyID:        "k_forged",
		HashVersion:  oldVer,
	}, text) {
		t.Fatal("MatchExtractionSource accepted payload signed with unknown key")
	}

	// Reopening the ledger preserves the full keyring.
	path := ledger.Path()
	reopened, err := OpenExistingForgetLedger(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if reopened.KeyID() != newKeyID {
		t.Fatalf("reopened active key = %q, want %q", reopened.KeyID(), newKeyID)
	}
	if !keySetContains(reopened.KeyIDs(), oldKeyID) || !keySetContains(reopened.KeyIDs(), newKeyID) {
		t.Fatalf("reopened KeyIDs = %v, missing rotated keys", reopened.KeyIDs())
	}
}

func TestLedgerLegacyOpenReadOnlyDoesNotBackfillKeyTable(t *testing.T) {
	dir := t.TempDir()
	path := LedgerPathFor(dir + "/memory.db")
	l, err := OpenForgetLedger(path)
	if err != nil {
		t.Fatal(err)
	}
	oldKeyID := l.KeyID()
	if _, err := l.db.Exec(`DELETE FROM ledger_keys`); err != nil {
		_ = l.Close()
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}

	// Read-only open must load active key into memory without writing ledger_keys.
	ro, err := OpenExistingForgetLedger(path)
	if err != nil {
		t.Fatal(err)
	}
	if !keySetContains(ro.KeyIDs(), oldKeyID) {
		_ = ro.Close()
		t.Fatalf("read-only open missing legacy key %q in %v", oldKeyID, ro.KeyIDs())
	}
	var count int
	if err := ro.db.QueryRow(`SELECT COUNT(*) FROM ledger_keys`).Scan(&count); err != nil {
		_ = ro.Close()
		t.Fatal(err)
	}
	_ = ro.Close()
	if count != 0 {
		t.Fatalf("OpenExistingForgetLedger backfilled %d row(s), want 0", count)
	}

	// Writable open should idempotently backfill the active key.
	rw, err := OpenForgetLedger(path)
	if err != nil {
		t.Fatal(err)
	}
	defer rw.Close()
	if err := rw.db.QueryRow(`SELECT COUNT(*) FROM ledger_keys WHERE key_id=?`, oldKeyID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("OpenForgetLedger backfilled %d row(s), want 1", count)
	}
}

func TestLedgerOriginRetractionsLifecycle(t *testing.T) {
	dir := t.TempDir()
	l, err := OpenForgetLedger(LedgerPathFor(dir + "/memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx := context.Background()

	first, err := l.RecordOriginRetraction(ctx, "oe_1", DomainLegacyUnassigned, "dig_1", l.KeyID())
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != "pending" {
		t.Fatalf("initial status = %q, want pending", first.Status)
	}
	// Idempotent insert returns the same row.
	dup, err := l.RecordOriginRetraction(ctx, "oe_1", DomainLegacyUnassigned, "dig_1", l.KeyID())
	if err != nil {
		t.Fatal(err)
	}
	if dup.Seq != first.Seq {
		t.Fatalf("duplicate seq = %d, want %d", dup.Seq, first.Seq)
	}
	if err := l.MarkOriginRetractionApplied(ctx, "oe_1"); err != nil {
		t.Fatal(err)
	}
	pending, err := l.ListOriginRetractions(ctx, "pending")
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Fatalf("pending retractions = %+v, want empty", pending)
	}
	applied, err := l.ListOriginRetractions(ctx, "applied")
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != 1 || applied[0].EventID != "oe_1" {
		t.Fatalf("applied retractions = %+v, want oe_1", applied)
	}
}
