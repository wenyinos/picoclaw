package memstore

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestUpdatePinnedCoreGuardsRealmAndLayer(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	pinned, err := s.Add(ctx, AddInput{
		Text: "核心偏好", Realm: RealmReal, Layer: LayerProfile, PinnedCore: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(ctx, pinned.Entry.ID, AddInput{Realm: RealmFictional}); err == nil ||
		!strings.Contains(err.Error(), "realm") || !strings.Contains(err.Error(), "pinned_core") {
		t.Fatalf("pinned realm update error = %v, want pinned_core realm rejection", err)
	}
	if _, err := s.Update(ctx, pinned.Entry.ID, AddInput{Layer: LayerEpisodic}); err == nil ||
		!strings.Contains(err.Error(), "layer") || !strings.Contains(err.Error(), "pinned_core") {
		t.Fatalf("pinned layer update error = %v, want pinned_core layer rejection", err)
	}
	got, err := s.Get(ctx, pinned.Entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Realm != RealmReal || got.Layer != LayerProfile {
		t.Fatalf("pinned entry mutated without force: realm=%s layer=%s", got.Realm, got.Layer)
	}

	forced, err := s.Update(ctx, pinned.Entry.ID, AddInput{
		Realm: RealmFictional, Layer: LayerEpisodic, Force: true,
	})
	if err != nil {
		t.Fatalf("forced pinned update: %v", err)
	}
	if forced.Realm != RealmFictional || forced.Layer != LayerEpisodic {
		t.Fatalf("forced update did not apply: realm=%s layer=%s", forced.Realm, forced.Layer)
	}
}

func TestUpdateNonPinnedAllowsRealmAndLayer(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	added, err := s.Add(ctx, AddInput{Text: "普通条目", Realm: RealmReal, Layer: LayerProfile})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := s.Update(ctx, added.Entry.ID, AddInput{
		Realm: RealmFictional, Layer: LayerEpisodic,
	})
	if err != nil {
		t.Fatalf("non-pinned realm/layer update: %v", err)
	}
	if updated.Realm != RealmFictional || updated.Layer != LayerEpisodic {
		t.Fatalf("non-pinned update fields = realm=%s layer=%s", updated.Realm, updated.Layer)
	}
}

func TestStoreAddCannotSupersedeBoundary(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	boundary, err := s.Add(ctx, AddInput{Text: "核心边界", Layer: LayerBoundary, Audience: "private"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(ctx, AddInput{
		Text: "普通替代内容", Layer: LayerProfile, SupersedesID: boundary.Entry.ID,
	}); !errors.Is(err, ErrBoundaryProposalRequired) {
		t.Fatalf("store supersede boundary error = %v, want ErrBoundaryProposalRequired", err)
	}
	old, err := s.Get(ctx, boundary.Entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	if old.Status != StatusActive {
		t.Fatalf("boundary status after blocked supersede = %s, want active", old.Status)
	}

	normal, err := s.Add(ctx, AddInput{Text: "普通事实", Layer: LayerProfile})
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Add(ctx, AddInput{
		Text: "普通事实（新）", Layer: LayerProfile, SupersedesID: normal.Entry.ID,
	})
	if err != nil || res.Action != "superseded" {
		t.Fatalf("non-boundary supersede = %+v, %v", res, err)
	}
}

func TestServiceAddFailsClosedWhenSupersedeTargetUnreadable(t *testing.T) {
	s, svc := boundaryProposalTestService(t, "webchat")
	ctx := context.Background()
	mc := boundaryProposalTestContext("webchat", "pico")

	if _, err := svc.Add(ctx, mc, AddInput{
		Text: "预热恢复状态缓存", Realm: RealmReal, Layer: LayerProfile,
	}); err != nil {
		t.Fatalf("warm add: %v", err)
	}
	// Refresh the recovery readiness cache for the current revision, then close
	// the database so the target lookup fails while authorizeWrite still passes.
	if _, err := svc.Search(ctx, mc, SearchOptions{}); err != nil {
		t.Fatalf("warm search: %v", err)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	res, err := svc.Add(ctx, mc, AddInput{
		Text: "无法校验目标的替代", Layer: LayerProfile, SupersedesID: "mem_missing",
	})
	if err == nil || !strings.Contains(err.Error(), "cannot be verified") {
		t.Fatalf("unreadable supersede target error = %v (res=%+v)", err, res)
	}
	if res == nil || res.Action != "blocked_policy" {
		t.Fatalf("unreadable supersede action = %+v, want blocked_policy", res)
	}
}

func TestServiceAddSupersedesBoundaryThroughGet(t *testing.T) {
	s, svc := boundaryProposalTestService(t, "webchat")
	ctx := context.Background()
	mc := boundaryProposalTestContext("webchat", "pico")

	boundary, err := s.Add(ctx, AddInput{
		Text: "核心边界", Layer: LayerBoundary, Audience: "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Add(ctx, mc, AddInput{
		Text: "普通替代内容", Layer: LayerProfile, SupersedesID: boundary.Entry.ID,
	}); !errors.Is(err, ErrBoundaryProposalRequired) {
		t.Fatalf("service supersede boundary error = %v, want ErrBoundaryProposalRequired", err)
	}
	normal, err := s.Add(ctx, AddInput{Text: "普通事实", Layer: LayerProfile})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Add(ctx, mc, AddInput{
		Text: "普通事实（新）", Layer: LayerProfile, SupersedesID: normal.Entry.ID,
	})
	if err != nil || res.Action != "superseded" {
		t.Fatalf("service non-boundary supersede = %+v, %v", res, err)
	}
}
