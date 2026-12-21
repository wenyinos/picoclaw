package memstore

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeCleaner struct {
	calls int
	locs  []SourceLocator
}

func (f *fakeCleaner) CleanLocators(_ context.Context, locators []SourceLocator) (CleanupOutcome, error) {
	f.calls++
	f.locs = append(f.locs, locators...)
	out := CleanupOutcome{Removed: 1, Sessions: 1}
	for _, loc := range locators {
		out.Receipts = append(out.Receipts, LocatorReceipt{
			Backend: cleanupBackendForLocator(loc), LocatorKey: LocatorReceiptKey(loc),
			State: ReceiptRemoved, ReasonCode: "fake_removed", Removed: 1,
		})
	}
	return out, nil
}

// TestForgetQueuesCleanupJob verifies the cross-store obligation is committed
// with the deletion and drained by RunCleanupJobs.
func TestForgetQueuesCleanupJob(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	added, err := s.Add(ctx, AddInput{
		Text: "这句话之后会被遗忘", Layer: LayerProfile,
		SessionKey: "sess-1", SourceType: SourceExplicit,
		EvidenceText: "这句话之后会被遗忘",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Forget(ctx, added.Entry.ID, false); err != nil {
		t.Fatal(err)
	}

	jobs, err := s.ListJobs(ctx, JobPending, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].Kind != "forget_cleanup" {
		t.Fatalf("cleanup job missing: %+v", jobs)
	}

	cleaner := &fakeCleaner{}
	outcome, err := s.RunCleanupJobs(ctx, cleaner, 5)
	if err != nil {
		t.Fatal(err)
	}
	if cleaner.calls != 1 {
		t.Fatalf("cleaner calls = %d, want 1", cleaner.calls)
	}
	if len(cleaner.locs) != 1 || cleaner.locs[0].SessionKey != "sess-1" {
		t.Fatalf("locators = %+v", cleaner.locs)
	}
	if cleaner.locs[0].EvidenceHMAC == "" {
		t.Fatal("locator has no evidence HMAC")
	}
	if outcome.Removed != 1 || outcome.Sessions != 1 {
		t.Fatalf("outcome = %+v", outcome)
	}
	// The job is done, not left pending.
	pending, _ := s.ListJobs(ctx, JobPending, 10)
	if len(pending) != 0 {
		t.Fatalf("job not completed: %+v", pending)
	}
}

// TestCleanupJobWithoutLocatorReportsPartial verifies the honest boundary:
// a forget with nothing locatable is parked as blocked with a partial note,
// never reported as a completed erase.
func TestCleanupJobWithoutLocatorReportsPartial(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	added, err := s.Add(ctx, AddInput{Text: "没有会话来源的记忆", Layer: LayerProfile})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Forget(ctx, added.Entry.ID, false); err != nil {
		t.Fatal(err)
	}
	cleaner := &fakeCleaner{}
	outcome, err := s.RunCleanupJobs(ctx, cleaner, 5)
	if err != nil {
		t.Fatal(err)
	}
	if cleaner.calls != 0 {
		t.Fatal("cleaner must not be called without locators")
	}
	if outcome.Removed != 0 || len(outcome.Details) == 0 {
		t.Fatalf("expected partial note, got %+v", outcome)
	}
	blocked, err := s.ListJobs(ctx, JobBlocked, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocked) != 1 {
		t.Fatalf("partial cleanup job must be blocked, got %+v", blocked)
	}
}

func TestCleanupOutcomeNotePersistenceFailure(t *testing.T) {
	var outcome CleanupOutcome
	outcome.notePersistenceFailure("job-1", "save receipts", errors.New("disk full"))
	if outcome.PersistenceErrors != 1 {
		t.Fatalf("PersistenceErrors = %d, want 1", outcome.PersistenceErrors)
	}
	if len(outcome.Details) != 1 || !strings.Contains(outcome.Details[0], "cannot persist save receipts") {
		t.Fatalf("Details = %+v", outcome.Details)
	}
}

type failingCleaner struct {
	err error
}

func (f *failingCleaner) CleanLocators(_ context.Context, _ []SourceLocator) (CleanupOutcome, error) {
	return CleanupOutcome{}, f.err
}

func TestRunCleanupJobsSaveReceiptsFailure(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	added, err := s.Add(ctx, AddInput{
		Text: "回执写入失败测试记忆", Layer: LayerProfile,
		SessionKey: "sess-fail", SourceType: SourceExplicit,
		EvidenceText: "回执写入失败测试记忆",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Forget(ctx, added.Entry.ID, false); err != nil {
		t.Fatal(err)
	}
	ledger := s.ForgetLedgerRef()
	if _, err := ledger.db.ExecContext(ctx, `PRAGMA query_only=ON`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = ledger.db.ExecContext(context.Background(), `PRAGMA query_only=OFF`) })

	outcome, err := s.RunCleanupJobs(ctx, &failingCleaner{err: errors.New("backend boom")}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Unavailable == 0 {
		t.Fatalf("expected unavailable > 0, got %+v", outcome)
	}
	if !strings.Contains(strings.Join(outcome.Details, "; "), "cannot persist running receipts") {
		t.Fatalf("expected running receipt persistence error in details, got %+v", outcome.Details)
	}
}
