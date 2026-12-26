package evolution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/memstore"
)

func testEvidenceDigest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestLocatorCleaner_AbsentStore(t *testing.T) {
	ws := t.TempDir()
	cleaner := NewLocatorCleaner(ws, testEvidenceDigest)
	loc := memstore.SourceLocator{
		SessionKey:   "sess-1",
		EvidenceHMAC: testEvidenceDigest("hello"),
	}

	outcome, err := cleaner.CleanLocators(context.Background(), []memstore.SourceLocator{loc})
	if err != nil {
		t.Fatalf("CleanLocators() error = %v", err)
	}
	if outcome.AlreadyAbsent != 1 || outcome.Removed != 0 || outcome.Unavailable != 0 {
		t.Fatalf("unexpected outcome: %+v", outcome)
	}
	if len(outcome.Receipts) != 1 {
		t.Fatalf("expected 1 receipt, got %d", len(outcome.Receipts))
	}
	r := outcome.Receipts[0]
	if r.Backend != "evolution" ||
		r.State != memstore.ReceiptVerifiedAbsent ||
		r.ReasonCode != "evolution_store_absent" {
		t.Fatalf("unexpected receipt: %+v", r)
	}
}

func TestLocatorCleaner_MatchMissAndEmptyHMAC(t *testing.T) {
	ws := t.TempDir()
	paths := NewPaths(ws, "")
	store := NewStore(paths)
	now := time.Now().UTC()

	records := []LearningRecord{
		{
			ID:         "r1",
			Kind:       RecordKindTask,
			SessionKey: "sess-1",
			UserGoal:   "secret user goal",
			Summary:    "summary 1",
			CreatedAt:  now,
		},
		{
			ID:          "r2",
			Kind:        RecordKindTask,
			SessionKey:  "sess-1",
			FinalOutput: "keep this output",
			Summary:     "summary 2",
			CreatedAt:   now,
		},
		{
			ID:         "r3",
			Kind:       RecordKindTask,
			SessionKey: "sess-2",
			UserGoal:   "secret user goal",
			Summary:    "other session",
			CreatedAt:  now,
		},
	}
	if err := store.AppendTaskRecords(context.Background(), records); err != nil {
		t.Fatalf("AppendTaskRecords() error = %v", err)
	}

	cleaner := NewLocatorCleaner(ws, testEvidenceDigest)
	locators := []memstore.SourceLocator{
		{
			SessionKey:   "sess-1",
			EvidenceHMAC: testEvidenceDigest("secret user goal"),
		},
		{
			SessionKey:   "sess-1",
			EvidenceHMAC: testEvidenceDigest("nonexistent text"),
		},
		{
			SessionKey:   "sess-1",
			EvidenceHMAC: "",
		},
	}

	outcome, err := cleaner.CleanLocators(context.Background(), locators)
	if err != nil {
		t.Fatalf("CleanLocators() error = %v", err)
	}
	if outcome.Removed != 1 || outcome.AlreadyAbsent != 1 || outcome.Unavailable != 1 {
		t.Fatalf("unexpected outcome counts: %+v", outcome)
	}
	if len(outcome.Receipts) != 3 {
		t.Fatalf("expected 3 receipts, got %d", len(outcome.Receipts))
	}
	if outcome.Receipts[0].State != memstore.ReceiptRemoved {
		t.Fatalf("receipt[0] expected removed, got %+v", outcome.Receipts[0])
	}
	if outcome.Receipts[1].State != memstore.ReceiptVerifiedAbsent {
		t.Fatalf("receipt[1] expected verified_absent, got %+v", outcome.Receipts[1])
	}
	if outcome.Receipts[2].State != memstore.ReceiptUnavailable {
		t.Fatalf("receipt[2] expected unavailable, got %+v", outcome.Receipts[2])
	}

	remaining, err := store.LoadTaskRecords()
	if err != nil {
		t.Fatalf("LoadTaskRecords() error = %v", err)
	}
	if len(remaining) != 2 {
		t.Fatalf("expected 2 remaining records, got %d: %+v", len(remaining), remaining)
	}
	for _, rec := range remaining {
		if rec.ID == "r1" {
			t.Fatalf("expected r1 to be deleted")
		}
	}
}
