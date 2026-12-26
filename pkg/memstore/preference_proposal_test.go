package memstore

import (
	"context"
	"strings"
	"testing"
)

func preferenceProposalTestContext(chatKind string) MemoryContext {
	return MemoryContext{
		DomainID:    DomainLegacyUnassigned,
		ChatKind:    chatKind,
		Channel:     "qq",
		ChannelType: "qq",
		Purpose:     PurposeChat,
		SessionKey:  "session:pref-test",
	}
}

func TestIsCommunicationPreference(t *testing.T) {
	cases := []struct {
		layer     string
		predicate string
		facet     string
		want      bool
	}{
		{LayerProfile, "偏好", "沟通风格", true},
		{LayerRelationship, "偏好", "语气", true},
		{LayerProfile, "偏好", "称呼", true},
		{LayerProfile, "偏好", "回复风格", true},
		{LayerProfile, "偏好", "互动风格", true},
		{LayerProfile, "偏好", "communication", true},
		{LayerProfile, "偏好", "communication_style", true},
		{LayerProfile, "偏好", "tone", true},
		{LayerProfile, "偏好", "style", true},
		{LayerProfile, "偏好", "饮食", false},
		{LayerProfile, "偏好", "hobby", false},
		{LayerProfile, "事实", "沟通风格", false},
		{LayerProfile, "偏好", "", false},
	}
	for _, tc := range cases {
		if got := IsCommunicationPreference(tc.layer, tc.predicate, tc.facet); got != tc.want {
			t.Errorf("IsCommunicationPreference(%q, %q, %q) = %v, want %v",
				tc.layer, tc.predicate, tc.facet, got, tc.want)
		}
	}
}

func TestPreferenceProposalRequiresPrivateChatAndRejectsSecrets(t *testing.T) {
	s, svc := boundaryProposalTestService(t)
	ctx := context.Background()

	if _, err := svc.ProposePreferenceChange(ctx, preferenceProposalTestContext(ChatKindGroup), "", AddInput{
		Text: "回复尽量简洁", Facet: "沟通风格",
	}); err == nil {
		t.Fatal("expected group chat preference proposal to fail")
	}

	if _, err := svc.ProposePreferenceChange(ctx, preferenceProposalTestContext(ChatKindPrivate), "", AddInput{
		Text: "my api key is sk-1234567890abcdef123456", Facet: "沟通风格",
	}); err == nil || !strings.Contains(err.Error(), "credentials and secrets") {
		t.Fatalf("secret preference proposal error = %v", err)
	}

	if entries, err := s.List(ctx, SearchOptions{Status: StatusActive}); err != nil {
		t.Fatal(err)
	} else if len(entries) != 0 {
		t.Fatalf("rejected proposals must not write entries: %+v", entries)
	}
}

func TestPreferenceProposalApproveAddCorrectAndReject(t *testing.T) {
	s, svc := boundaryProposalTestService(t)
	ctx := context.Background()
	admin := MemoryContext{DomainID: DomainLegacyUnassigned, ChatKind: ChatKindAdmin, Purpose: "dashboard"}
	modelCtx := preferenceProposalTestContext(ChatKindPrivate)

	plan, err := svc.ProposePreferenceChange(ctx, modelCtx, "", AddInput{
		Text: "回复简洁直接，不要客套", Layer: LayerProfile, Facet: "沟通风格", Realm: RealmReal,
	})
	if err != nil {
		t.Fatalf("ProposePreferenceChange add: %v", err)
	}
	if plan.Action != "preference_add" || plan.Status != "pending" {
		t.Fatalf("plan = %+v, want pending preference_add", plan)
	}

	// Verify digest tamper protection.
	if _, err := s.db.ExecContext(ctx,
		`UPDATE memory_change_plans SET payload = ? WHERE plan_id = ?`,
		`{"text":"tampered"}`, plan.PlanID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApproveChangePlan(ctx, admin, plan.PlanID, "owner"); err == nil ||
		!strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("tampered plan error = %v, want digest mismatch", err)
	}

	// Create a fresh proposal and approve it.
	plan, err = svc.ProposePreferenceChange(ctx, modelCtx, "", AddInput{
		Text: "回复简洁直接，少用感叹号", Layer: LayerEpisodic, Facet: "语气", Realm: RealmReal,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApproveChangePlan(ctx, admin, plan.PlanID, "owner"); err != nil {
		t.Fatalf("approve preference_add: %v", err)
	}
	entries, err := s.List(ctx, SearchOptions{Status: StatusActive, Predicate: "偏好"})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Layer != LayerProfile || entries[0].Predicate != "偏好" {
		t.Fatalf("approved preference entries = %+v", entries)
	}

	// Propose a correction and approve it.
	correctPlan, err := svc.ProposePreferenceChange(ctx, modelCtx, entries[0].ID, AddInput{
		Text: "回复简短但保持温柔语气", Layer: LayerRelationship, Facet: "语气", Realm: RealmReal,
	})
	if err != nil {
		t.Fatalf("ProposePreferenceChange correct: %v", err)
	}
	if correctPlan.Action != "preference_correct" || correctPlan.ExpectedRevision != entries[0].RowRevision {
		t.Fatalf("correctPlan = %+v", correctPlan)
	}
	if _, err := svc.ApproveChangePlan(ctx, admin, correctPlan.PlanID, "owner"); err != nil {
		t.Fatalf("approve preference_correct: %v", err)
	}
	old, err := s.Get(ctx, entries[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if old.Status != StatusSuperseded {
		t.Fatalf("old preference status = %s, want superseded", old.Status)
	}

	// Stale revision check.
	stalePlan, err := svc.ProposePreferenceChange(ctx, modelCtx, old.ID, AddInput{
		Text: "过期修订", Facet: "语气",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE memory_change_plans SET expected_revision = ? WHERE plan_id = ?`,
		stalePlan.ExpectedRevision+99, stalePlan.PlanID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApproveChangePlan(ctx, admin, stalePlan.PlanID, "owner"); err == nil ||
		!strings.Contains(err.Error(), "revision") {
		t.Fatalf("stale plan error = %v, want revision conflict", err)
	}

	// Reject path leaves active entries untouched.
	rejectPlan, err := svc.ProposePreferenceChange(ctx, modelCtx, "", AddInput{
		Text: "待拒绝偏好", Facet: "称呼",
	})
	if err != nil {
		t.Fatal(err)
	}
	rejected, err := svc.RejectChangePlan(ctx, admin, rejectPlan.PlanID, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if rejected.Status != "rejected" {
		t.Fatalf("rejected status = %s", rejected.Status)
	}
}
