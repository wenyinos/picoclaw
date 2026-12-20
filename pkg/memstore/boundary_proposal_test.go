package memstore

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func boundaryProposalTestService(t *testing.T, channels ...string) (*Store, *MemoryService) {
	t.Helper()
	s := newTestStore(t)
	cfg := DefaultConfig(t.TempDir())
	cfg.BoundaryProposalChannels = append([]string(nil), channels...)
	return s, NewMemoryService(s, cfg)
}

func boundaryProposalTestContext(channel, channelType string) MemoryContext {
	return MemoryContext{
		DomainID:    DomainLegacyUnassigned,
		ChatKind:    ChatKindPrivate,
		Channel:     channel,
		ChannelType: channelType,
		Purpose:     PurposeChat,
		SessionKey:  "session:web-chat",
	}
}

func TestBoundaryProposalRequiresAllowedWebChannel(t *testing.T) {
	s, svc := boundaryProposalTestService(t, "webchat")
	ctx := context.Background()

	plan, err := svc.ProposeBoundaryChange(ctx, boundaryProposalTestContext("webchat", "pico"), "", AddInput{
		Text: "以后不要在公开渠道提亲密称呼", Layer: LayerBoundary, Realm: RealmReal,
	})
	if err != nil {
		t.Fatalf("ProposeBoundaryChange: %v", err)
	}
	if plan.Action != "boundary_add" || plan.Status != "pending" {
		t.Fatalf("plan = %+v, want pending boundary_add", plan)
	}

	if _, err := svc.ProposeBoundaryChange(ctx, boundaryProposalTestContext("qq", "qq"), "", AddInput{
		Text: "不能从 IM 发起", Layer: LayerBoundary,
	}); !errors.Is(err, ErrBoundaryProposalChannel) {
		t.Fatalf("IM proposal error = %v, want ErrBoundaryProposalChannel", err)
	}

	// A channel named like a web chat but backed by an IM adapter type must be
	// rejected as well.
	if _, err := svc.ProposeBoundaryChange(ctx, boundaryProposalTestContext("webchat", "qq"), "", AddInput{
		Text: "伪装成 Web 渠道", Layer: LayerBoundary,
	}); !errors.Is(err, ErrBoundaryProposalChannel) {
		t.Fatalf("typed IM proposal error = %v, want ErrBoundaryProposalChannel", err)
	}

	if entries, err := s.List(ctx, SearchOptions{Status: StatusActive, Layer: LayerBoundary}); err != nil {
		t.Fatal(err)
	} else if len(entries) != 0 {
		t.Fatalf("proposal wrote active boundary entries: %+v", entries)
	}
}

func TestBoundaryProposalApproveAddAndCorrect(t *testing.T) {
	s, svc := boundaryProposalTestService(t, "webchat")
	ctx := context.Background()
	admin := MemoryContext{DomainID: DomainLegacyUnassigned, ChatKind: ChatKindAdmin, Purpose: "dashboard"}
	modelCtx := boundaryProposalTestContext("webchat", "pico")

	plan, err := svc.ProposeBoundaryChange(ctx, modelCtx, "", AddInput{
		Text: "新核心边界", Layer: LayerBoundary, Realm: RealmReal, Audience: "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApproveChangePlan(ctx, admin, plan.PlanID, "owner"); err != nil {
		t.Fatalf("approve boundary_add: %v", err)
	}
	entries, err := s.List(ctx, SearchOptions{Status: StatusActive, Layer: LayerBoundary})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Text != "新核心边界" {
		t.Fatalf("approved boundary entries = %+v", entries)
	}

	plan, err = svc.ProposeBoundaryChange(ctx, modelCtx, entries[0].ID, AddInput{
		Text: "新核心边界（修订）", Layer: LayerBoundary, Realm: RealmReal,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApproveChangePlan(ctx, admin, plan.PlanID, "owner"); err != nil {
		t.Fatalf("approve boundary_correct: %v", err)
	}
	old, err := s.Get(ctx, entries[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if old.Status != StatusSuperseded {
		t.Fatalf("old boundary status = %s, want superseded", old.Status)
	}
	active, err := s.List(ctx, SearchOptions{Status: StatusActive, Layer: LayerBoundary})
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].Text != "新核心边界（修订）" {
		t.Fatalf("corrected boundary entries = %+v", active)
	}
}

func TestBoundaryProposalRejectAndSecretGuard(t *testing.T) {
	s, svc := boundaryProposalTestService(t, "webchat")
	ctx := context.Background()
	admin := MemoryContext{DomainID: DomainLegacyUnassigned, ChatKind: ChatKindAdmin, Purpose: "dashboard"}
	modelCtx := boundaryProposalTestContext("webchat", "pico")

	plan, err := svc.ProposeBoundaryChange(ctx, modelCtx, "", AddInput{
		Text: "待拒绝的边界", Layer: LayerBoundary,
	})
	if err != nil {
		t.Fatal(err)
	}
	rejected, err := svc.RejectChangePlan(ctx, admin, plan.PlanID, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if rejected.Status != "rejected" {
		t.Fatalf("rejected status = %s", rejected.Status)
	}
	if entries, err := s.List(ctx, SearchOptions{Status: StatusActive, Layer: LayerBoundary}); err != nil {
		t.Fatal(err)
	} else if len(entries) != 0 {
		t.Fatalf("rejected proposal wrote entries: %+v", entries)
	}

	if _, err := svc.ProposeBoundaryChange(ctx, modelCtx, "", AddInput{
		Text: "my password is hunter2", Layer: LayerBoundary,
	}); err == nil || !strings.Contains(err.Error(), "credentials and secrets") {
		t.Fatalf("secret proposal error = %v", err)
	}
}

func TestBoundarySupersedeFromChatRequiresProposal(t *testing.T) {
	s, svc := boundaryProposalTestService(t, "webchat")
	ctx := context.Background()
	boundary, err := s.Add(ctx, AddInput{Text: "核心边界", Layer: LayerBoundary, Audience: "private"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Add(ctx, boundaryProposalTestContext("webchat", "pico"), AddInput{
		Text: "普通替代内容", Layer: LayerProfile, SupersedesID: boundary.Entry.ID,
	}); !errors.Is(err, ErrBoundaryProposalRequired) {
		t.Fatalf("chat supersede boundary error = %v, want ErrBoundaryProposalRequired", err)
	}
	old, err := s.Get(ctx, boundary.Entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	if old.Status != StatusActive {
		t.Fatalf("boundary status after blocked supersede = %s, want active", old.Status)
	}
}
