package memstore

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveReviewAtomicAndMerge(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := WithAudit(context.Background(), "dashboard@owner", "req-review")

	addPending := func(text string) *Entry {
		t.Helper()
		res, err := s.Add(ctx, AddInput{
			Text:        text,
			Realm:       RealmUnknown,
			Layer:       LayerProfile,
			ForceStatus: StatusPending,
		})
		if err != nil {
			t.Fatalf("add pending %q: %v", text, err)
		}
		return res.Entry
	}

	eFic := addPending("fictional review entry")
	if err := s.ResolveReview(ctx, eFic.ID, "approve_fictional", ""); err != nil {
		t.Fatalf("approve_fictional: %v", err)
	}
	gotFic, err := s.Get(ctx, eFic.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotFic.Realm != RealmFictional || gotFic.Status != StatusActive {
		t.Fatalf("approve_fictional got realm=%s status=%s, want fictional/active", gotFic.Realm, gotFic.Status)
	}
	if gotFic.RowRevision <= eFic.RowRevision {
		t.Fatalf("approve_fictional expected row_revision > %d, got %d", eFic.RowRevision, gotFic.RowRevision)
	}

	eWork := addPending("work review entry")
	if err := s.ResolveReview(ctx, eWork.ID, "approve_work", ""); err != nil {
		t.Fatalf("approve_work: %v", err)
	}
	gotWork, err := s.Get(ctx, eWork.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotWork.Realm != RealmWork || gotWork.Status != StatusActive {
		t.Fatalf("approve_work got realm=%s status=%s, want work/active", gotWork.Realm, gotWork.Status)
	}
	if gotWork.RowRevision <= eWork.RowRevision {
		t.Fatalf("approve_work expected row_revision > %d, got %d", eWork.RowRevision, gotWork.RowRevision)
	}

	// Verify resolve_review operations logged.
	var opCount int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM memory_operations WHERE operation='resolve_review' AND target_entry_id IN (?,?)`,
		eFic.ID, eWork.ID).Scan(&opCount); err != nil {
		t.Fatal(err)
	}
	if opCount != 2 {
		t.Fatalf("expected 2 resolve_review logs, got %d", opCount)
	}

	// Merge validation & atomic update with supersedes edge + operation log.
	src := addPending("merge source entry")
	dstRes, err := s.Add(ctx, AddInput{Text: "merge target entry", Realm: RealmReal, Layer: LayerProfile})
	if err != nil {
		t.Fatal(err)
	}
	dst := dstRes.Entry

	if err := s.ResolveReview(ctx, src.ID, "merge", src.ID); err == nil {
		t.Fatalf("expected error merging entry into itself")
	}
	if err := s.ResolveReview(ctx, src.ID, "merge", "nonexistent"); err == nil {
		t.Fatalf("expected error merging into nonexistent target")
	}
	if err := s.ResolveReview(ctx, src.ID, "merge", dst.ID); err != nil {
		t.Fatalf("merge: %v", err)
	}
	gotSrc, err := s.Get(ctx, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotSrc.Status != StatusSuperseded {
		t.Fatalf("merge source status=%s, want superseded", gotSrc.Status)
	}
	if gotSrc.RowRevision <= src.RowRevision {
		t.Fatalf("merge expected row_revision > %d, got %d", src.RowRevision, gotSrc.RowRevision)
	}
	var edgeCount int
	if err := s.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM supersedes WHERE entry_id=? AND superseded_id=?`,
		dst.ID,
		src.ID,
	).Scan(&edgeCount); err != nil {
		t.Fatal(err)
	}
	if edgeCount != 1 {
		t.Fatalf("expected 1 supersedes edge, got %d", edgeCount)
	}
	var mergeOpCount int
	if err := s.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM memory_operations WHERE operation='merge' AND target_entry_id=? AND replacement_entry_id=?`,
		src.ID,
		dst.ID,
	).Scan(&mergeOpCount); err != nil {
		t.Fatal(err)
	}
	if mergeOpCount != 1 {
		t.Fatalf("expected 1 merge operation log, got %d", mergeOpCount)
	}
}

func TestAudienceSQLForNormalization(t *testing.T) {
	for _, kind := range []string{"Group", " public "} {
		clause, args := audienceSQLFor(kind, "telegram", nil)
		if clause != "(e.audience IN ('','all'))" || len(args) != 0 {
			t.Fatalf("audienceSQLFor(%q) = (%q, %v), want public clause with nil args", kind, clause, args)
		}
		if strings.Contains(clause, "private") {
			t.Fatalf("audienceSQLFor(%q) leaked private: %q", kind, clause)
		}
	}
}

func TestApproveChangePlanAndCorrectAtRevisionAndAddAudit(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cfg := DefaultConfig(dir)
	cfg.BoundaryProposalChannels = []string{"pico"}
	svc := NewMemoryService(s, cfg)
	ctx := context.Background()

	adminMC := LegacyContext()
	adminMC.ActorID = "owner-admin"
	chatMC := MemoryContext{
		Purpose:     PurposeChat,
		ChatKind:    ChatKindPrivate,
		DomainID:    DomainLegacyUnassigned,
		Channel:     "pico",
		ChannelType: "pico",
		ActorID:     "user-alice",
	}

	// 1. MemoryService.Add records audit actor.
	addRes, err := svc.Add(ctx, chatMC, AddInput{
		Text:  "alice likes oolong tea",
		Realm: RealmReal,
		Layer: LayerProfile,
	})
	if err != nil {
		t.Fatalf("svc.Add: %v", err)
	}
	var addActor string
	if err := s.db.QueryRowContext(ctx,
		`SELECT actor_ref FROM memory_operations WHERE operation='add' AND target_entry_id=? LIMIT 1`,
		addRes.Entry.ID).Scan(&addActor); err != nil {
		t.Fatalf("query add audit log: %v", err)
	}
	if addActor != "user-alice" {
		t.Fatalf("svc.Add actor_ref=%q, want user-alice", addActor)
	}

	// 2. boundary_correct approves pinned_core boundary entry.
	boundaryRes, err := svc.Add(ctx, adminMC, AddInput{
		Text:       "never share phone number",
		Realm:      RealmReal,
		Layer:      LayerBoundary,
		Audience:   "private",
		PinnedCore: true,
	})
	if err != nil {
		t.Fatalf("add pinned boundary: %v", err)
	}
	prop, err := svc.ProposeBoundaryChange(ctx, chatMC, boundaryRes.Entry.ID, AddInput{
		Text: "never share phone number or address",
	})
	if err != nil {
		t.Fatalf("ProposeBoundaryChange: %v", err)
	}
	approved, err := svc.ApproveChangePlan(ctx, adminMC, prop.PlanID, "owner")
	if err != nil {
		t.Fatalf("ApproveChangePlan boundary_correct: %v", err)
	}
	if approved.Status != "executed" {
		t.Fatalf("boundary_correct status=%s, want executed", approved.Status)
	}

	// 3. CorrectAtRevision rejects revision mismatch.
	eRes, err := svc.Add(ctx, adminMC, AddInput{Text: "favorite color blue", Realm: RealmReal, Layer: LayerProfile})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CorrectAtRevision(
		ctx,
		eRes.Entry.ID,
		AddInput{Text: "favorite color green"},
		eRes.Entry.RowRevision+99,
	); err == nil {
		t.Fatalf("expected revision mismatch error from CorrectAtRevision")
	}

	// 4. ApproveChangePlan rejects when store is not operational.
	plan, err := svc.CreateChangePlan(ctx, adminMC, "forget", eRes.Entry.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO memory_jobs (job_id,job_kind,state,created_at,updated_at)
		 VALUES('job-not-ready','forget_cleanup','pending',0,0)`); err != nil {
		t.Fatalf("insert pending cleanup job: %v", err)
	}
	if _, err := svc.ApproveChangePlan(ctx, adminMC, plan.PlanID, "owner"); err == nil {
		t.Fatalf("expected ApproveChangePlan to reject when store not operational")
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM memory_jobs WHERE job_id='job-not-ready'`); err != nil {
		t.Fatalf("delete pending cleanup job: %v", err)
	}

	// 5. Forget plan revision conflict rejected.
	if _, err := s.CorrectAtRevision(
		ctx,
		eRes.Entry.ID,
		AddInput{Text: "favorite color cyan"},
		eRes.Entry.RowRevision,
	); err != nil {
		t.Fatalf("CorrectAtRevision valid: %v", err)
	}
	if _, err := svc.ApproveChangePlan(ctx, adminMC, plan.PlanID, "owner"); err == nil {
		t.Fatalf("expected stale forget plan to be rejected")
	}
}
