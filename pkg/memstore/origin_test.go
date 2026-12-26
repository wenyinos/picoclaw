package memstore

import (
	"context"
	"testing"
	"time"
)

func TestOriginEventIdentityIsStableAndMessageScoped(t *testing.T) {
	first := BuildOriginEventID("pico", "session", "msg-1", "user")
	again := BuildOriginEventID("pico", "session", "msg-1", "user")
	second := BuildOriginEventID("pico", "session", "msg-2", "user")
	if first == "" || first != again || first == second {
		t.Fatalf("origin ids = %q, %q, %q", first, again, second)
	}
}

func TestOriginEventPersistsAndAddRequiresRecordedSource(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	first := BuildOriginEventID("pico", "origin-session", "msg-1", "user")
	second := BuildOriginEventID("pico", "origin-session", "msg-2", "user")
	for _, eventID := range []string{first, second} {
		if err := s.RecordOriginEvent(ctx, OriginEvent{
			EventID: eventID, SourceBackend: "jsonl", SessionKey: "origin-session",
			MessageID: eventID, Role: "user", Available: true, DomainID: DomainLegacyUnassigned,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Idempotent replay of the same event is allowed.
	if err := s.RecordOriginEvent(ctx, OriginEvent{
		EventID: first, SourceBackend: "jsonl", SessionKey: "origin-session",
		MessageID: first, Role: "user", Available: true, DomainID: DomainLegacyUnassigned,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(ctx, AddInput{
		Text: "unrecorded origin", OriginEventID: "oe_missing",
		DomainID: DomainLegacyUnassigned,
	}); err == nil {
		t.Fatal("Add accepted an origin event that was never recorded")
	}

	added, err := s.Add(ctx, AddInput{
		Text: "same fact from two messages", Layer: LayerProfile,
		SessionKey: "origin-session", SourceType: SourceExplicit,
		EvidenceText:  "same fact from two messages",
		OriginEventID: first, OriginRevision: 1,
		DomainID: DomainLegacyUnassigned,
	})
	if err != nil {
		t.Fatal(err)
	}
	merged, err := s.Add(ctx, AddInput{
		Text: "same fact from two messages", Layer: LayerProfile,
		SessionKey: "origin-session", SourceType: SourceExplicit,
		EvidenceText:  "same fact from two messages",
		OriginEventID: second, OriginRevision: 1,
		DomainID: DomainLegacyUnassigned,
	})
	if err != nil {
		t.Fatal(err)
	}
	if merged.Entry == nil || merged.Entry.ID != added.Entry.ID {
		t.Fatalf("second origin did not merge into the same fact: %+v", merged)
	}
	entry, err := s.Get(ctx, added.Entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(entry.Sources) != 2 {
		t.Fatalf("sources = %+v, want two distinct origin events", entry.Sources)
	}

	if err := s.MarkOriginUnavailable(ctx, first); err != nil {
		t.Fatal(err)
	}
	entry, err = s.Get(ctx, added.Entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	if entry.EvidenceStatus != EvidenceSupported {
		t.Fatalf("evidence status after one retraction = %q, want supported", entry.EvidenceStatus)
	}
	if err := s.MarkOriginUnavailable(ctx, second); err != nil {
		t.Fatal(err)
	}
	entry, err = s.Get(ctx, added.Entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	if entry.EvidenceStatus != "unsupported" {
		t.Fatalf("evidence status after all sources retracted = %q", entry.EvidenceStatus)
	}
	if entry.Freshness != FreshnessStale {
		t.Fatalf("freshness after retraction = %q, want stale", entry.Freshness)
	}
}

func TestExtractTurnWithSourceRecordsOrigin(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	eventID := BuildOriginEventID("pico", "extract-session", "msg-1", "user")
	if _, err := s.ExtractTurnWithSource(ctx, ExtractSource{
		EventID: eventID, SessionKey: "extract-session", MessageID: "msg-1",
		DomainID: DomainLegacyUnassigned,
	}, "以后叫我小原", "好的", time.Now(), false); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sources WHERE origin_event_id=?`, eventID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("sources with origin = %d, want 1", count)
	}
	var available int
	if err := s.db.QueryRowContext(ctx,
		`SELECT available FROM memory_origin_events WHERE event_id=?`, eventID).Scan(&available); err != nil {
		t.Fatal(err)
	}
	if available != 1 {
		t.Fatalf("origin available = %d, want 1", available)
	}
}

func TestMarkOriginUnavailableCascadesDerivedStateAndReplaysOnRestore(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	eventID := BuildOriginEventID("pico", "origin-cascade", "msg-9", "user")
	if err := s.RecordOriginEvent(ctx, OriginEvent{
		EventID: eventID, SourceBackend: "jsonl", SessionKey: "origin-cascade",
		SourceLocator: "jsonl:origin-cascade:9", MessageID: "9", Role: "user",
		Available: true, DomainID: DomainLegacyUnassigned,
	}); err != nil {
		t.Fatal(err)
	}
	added, err := s.Add(ctx, AddInput{
		Text: "周三晚上要一起复盘项目进度", Layer: LayerEpisodic,
		SessionKey: "origin-cascade", SourceType: SourceExplicit,
		EvidenceText:  "周三晚上要一起复盘项目进度",
		OriginEventID: eventID, OriginRevision: 1,
		DomainID: DomainLegacyUnassigned,
	})
	if err != nil {
		t.Fatal(err)
	}

	now := s.now()
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO relationship_state(key,value,valid_from,confidence,updated_at,domain_id,source_event_id)
		 VALUES('mood','happy',?,0.9,?,?,?)`, now, now, DomainLegacyUnassigned, eventID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO memory_commitments(id,domain_id,text,status,source_event_id,revision,created_at,updated_at)
		 VALUES('cm_1',?,'review project','confirmed',?,1,?,?)`,
		DomainLegacyUnassigned, eventID, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO memory_recalls(id,domain_id,topic,entry_ids,target_ref,status,trigger_kind,created_at)
		 VALUES('rc_1',?,'project',?,'cm_1','candidate','commitment',?)`,
		DomainLegacyUnassigned, added.Entry.ID, now); err != nil {
		t.Fatal(err)
	}

	if err := s.MarkOriginUnavailable(ctx, eventID); err != nil {
		t.Fatal(err)
	}

	var validTo *int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT valid_to FROM relationship_state WHERE key='mood'`).Scan(&validTo); err != nil {
		t.Fatal(err)
	}
	if validTo == nil {
		t.Fatal("relationship_state valid_to was not set on origin retraction")
	}
	var cmStatus string
	if err := s.db.QueryRowContext(ctx,
		`SELECT status FROM memory_commitments WHERE id='cm_1'`).Scan(&cmStatus); err != nil {
		t.Fatal(err)
	}
	if cmStatus != "proposed" {
		t.Fatalf("commitment status = %q, want proposed", cmStatus)
	}
	var rcStatus string
	if err := s.db.QueryRowContext(ctx,
		`SELECT status FROM memory_recalls WHERE id='rc_1'`).Scan(&rcStatus); err != nil {
		t.Fatal(err)
	}
	if rcStatus != "cancelled" { //nolint:misspell // matches memory_recalls schema enum value
		t.Fatalf("recall status = %q, want %s", rcStatus, "cancelled") //nolint:misspell // matches schema enum value
	}

	// Simulate restoring an older memory.db where the origin event is still available=1.
	if _, err := s.db.ExecContext(ctx,
		`UPDATE memory_origin_events SET available=1 WHERE event_id=?`, eventID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE entries SET evidence_status='supported', freshness='fresh' WHERE id=?`, added.Entry.ID); err != nil {
		t.Fatal(err)
	}

	report, err := s.ReconcilePendingIntents(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if report.OriginRetractionsReplayed != 1 {
		t.Fatalf("OriginRetractionsReplayed = %d, want 1", report.OriginRetractionsReplayed)
	}
	var available int
	if err := s.db.QueryRowContext(ctx,
		`SELECT available FROM memory_origin_events WHERE event_id=?`, eventID).Scan(&available); err != nil {
		t.Fatal(err)
	}
	if available != 0 {
		t.Fatalf("restored origin available = %d, want 0 after replay", available)
	}
}

type fakeOriginCleaner struct {
	got []SourceLocator
}

func (f *fakeOriginCleaner) CleanLocators(_ context.Context, locs []SourceLocator) (CleanupOutcome, error) {
	f.got = append(f.got, locs...)
	receipts := make([]LocatorReceipt, 0, len(locs))
	for _, loc := range locs {
		receipts = append(receipts, LocatorReceipt{
			Backend:    "jsonl",
			LocatorKey: LocatorReceiptKey(loc),
			State:      ReceiptRemoved,
			ReasonCode: "removed_test",
			Removed:    1,
		})
	}
	return CleanupOutcome{
		Backend:  "jsonl",
		Removed:  len(locs),
		Sessions: 1,
		Receipts: receipts,
	}, nil
}

func TestEnqueueOriginCleanupSchedulesAndRunsCleaner(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	eventID := BuildOriginEventID("pico", "origin-cleanup", "msg-12", "user")
	if err := s.RecordOriginEvent(ctx, OriginEvent{
		EventID: eventID, SourceBackend: "jsonl", SessionKey: "origin-cleanup",
		MessageID: "12", Role: "user", Available: true, DomainID: DomainLegacyUnassigned,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(ctx, AddInput{
		Text: "需要从会话副本清理的来源", Layer: LayerEpisodic,
		SessionKey: "origin-cleanup", SourceType: SourceExplicit,
		EvidenceText:  "需要从会话副本清理的来源",
		OriginEventID: eventID, OriginRevision: 1,
		DomainID: DomainLegacyUnassigned,
	}); err != nil {
		t.Fatal(err)
	}

	if err := s.EnqueueOriginCleanup(ctx, eventID); err != nil {
		t.Fatalf("EnqueueOriginCleanup: %v", err)
	}
	jobID := "origin:" + eventID
	var state string
	if err := s.db.QueryRowContext(ctx,
		`SELECT state FROM memory_jobs WHERE job_id=?`, jobID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != JobPending {
		t.Fatalf("job state = %q, want %q", state, JobPending)
	}

	cleaner := &fakeOriginCleaner{}
	outcome, err := s.RunCleanupJobs(ctx, cleaner, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(cleaner.got) != 1 || outcome.Removed != 1 {
		t.Fatalf("cleanup outcome = %+v, locators = %+v", outcome, cleaner.got)
	}
	summary, err := s.ReceiptSummaryForJob(ctx, jobID)
	if err != nil {
		t.Fatal(err)
	}
	if summary[ReceiptRemoved] != 1 {
		t.Fatalf("receipt summary = %+v, want removed=1", summary)
	}
}
