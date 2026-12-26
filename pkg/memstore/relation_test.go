package memstore

import (
	"context"
	"fmt"
	"testing"
)

func TestResolveCapsulePresetID(t *testing.T) {
	cases := []struct {
		domain string
		preset string
		want   string
	}{
		{"", "fictional_t0", "capsule:fictional_t0"},
		{DomainLegacyUnassigned, "capsule:fictional_t0", "capsule:fictional_t0"},
		{DomainLegacyUnassigned, "fictional_t0_compact", "capsule:fictional_t0_compact"},
		{"dom_a", "fictional_t0", "capsule:dom_a:fictional_t0"},
		{"dom_a", "capsule:fictional_t0", "capsule:dom_a:fictional_t0"},
		{"dom_a", "capsule:fictional_t0_compact", "capsule:dom_a:fictional_t0_compact"},
		{"dom_a", "custom:cluster", "custom:cluster"},
		{"dom_a", "", ""},
	}
	for _, tc := range cases {
		if got := ResolveCapsulePresetID(tc.domain, tc.preset); got != tc.want {
			t.Errorf("ResolveCapsulePresetID(%q, %q) = %q, want %q", tc.domain, tc.preset, got, tc.want)
		}
	}
}

func TestCapsuleMultiDomainIsolationAndAntiEnumeration(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	if err := s.EnsureDomain(ctx, Domain{DomainID: "dom_a", Status: "active"}); err != nil {
		t.Fatalf("EnsureDomain(dom_a): %v", err)
	}
	if err := s.EnsureDomain(ctx, Domain{DomainID: "dom_b", Status: "active"}); err != nil {
		t.Fatalf("EnsureDomain(dom_b): %v", err)
	}

	ea, err := s.Add(ctx, AddInput{
		Text: "dom_a 场景设定一", Realm: RealmReal, Layer: LayerEpisodic,
		DomainID: "dom_a", Audience: "private",
	})
	if err != nil {
		t.Fatalf("Add(dom_a): %v", err)
	}
	eb, err := s.Add(ctx, AddInput{
		Text: "dom_b 场景设定一", Realm: RealmReal, Layer: LayerEpisodic,
		DomainID: "dom_b", Audience: "private",
	})
	if err != nil {
		t.Fatalf("Add(dom_b): %v", err)
	}
	el, err := s.Add(ctx, AddInput{
		Text: "legacy 场景设定一", Realm: RealmReal, Layer: LayerEpisodic,
		DomainID: DomainLegacyUnassigned, Audience: "private",
	})
	if err != nil {
		t.Fatalf("Add(legacy): %v", err)
	}

	ca, err := s.CreateCluster(ctx, Cluster{ID: "capsule:dom_a:scene", Title: "A", Realm: RealmReal, DomainID: "dom_a"})
	if err != nil {
		t.Fatalf("CreateCluster(dom_a): %v", err)
	}
	if err := s.AddClusterMembers(ctx, ca.ID, []string{ea.Entry.ID}); err != nil {
		t.Fatalf("AddClusterMembers(dom_a): %v", err)
	}
	cb, err := s.CreateCluster(ctx, Cluster{ID: "capsule:dom_b:scene", Title: "B", Realm: RealmReal, DomainID: "dom_b"})
	if err != nil {
		t.Fatalf("CreateCluster(dom_b): %v", err)
	}
	if err := s.AddClusterMembers(ctx, cb.ID, []string{eb.Entry.ID}); err != nil {
		t.Fatalf("AddClusterMembers(dom_b): %v", err)
	}
	cl, err := s.CreateCluster(ctx, Cluster{
		ID: "capsule:legacy:scene", Title: "L", Realm: RealmReal, DomainID: DomainLegacyUnassigned,
	})
	if err != nil {
		t.Fatalf("CreateCluster(legacy): %v", err)
	}
	if err := s.AddClusterMembers(ctx, cl.ID, []string{el.Entry.ID}); err != nil {
		t.Fatalf("AddClusterMembers(legacy): %v", err)
	}

	// Same-domain load succeeds with only same-domain items.
	gotA, err := s.LoadCapsuleForDomain(ctx, ca.ID, "dom_a", "pico", ChatKindPrivate, nil, false, 1000)
	if err != nil {
		t.Fatalf("LoadCapsuleForDomain(dom_a): %v", err)
	}
	if len(gotA.Items) != 1 || gotA.Items[0].EntryID != ea.Entry.ID {
		t.Fatalf("gotA items = %+v", gotA.Items)
	}

	// Cross-domain load returns the exact same not-found error as a missing id.
	_, crossErr := s.LoadCapsuleForDomain(ctx, ca.ID, "dom_b", "pico", ChatKindPrivate, nil, false, 1000)
	wantErr := fmt.Sprintf("memstore: capsule %q not found", ca.ID)
	if crossErr == nil || crossErr.Error() != wantErr {
		t.Fatalf("cross-domain err = %v, want %q", crossErr, wantErr)
	}

	// Legacy LoadCapsuleFor keeps reading legacy clusters and hides non-legacy ones.
	gotL, err := s.LoadCapsuleFor(ctx, cl.ID, "pico", ChatKindPrivate, nil, false, 1000)
	if err != nil || len(gotL.Items) != 1 {
		t.Fatalf("LoadCapsuleFor(legacy) = %+v, %v", gotL, err)
	}
	if _, err := s.LoadCapsuleFor(
		ctx,
		ca.ID,
		"pico",
		ChatKindPrivate,
		nil,
		false,
		1000,
	); err == nil ||
		err.Error() != wantErr {
		t.Fatalf("LoadCapsuleFor(dom_a) err = %v, want %q", err, wantErr)
	}

	// ListClustersForDomain isolates clusters strictly.
	clustersA, err := s.ListClustersForDomain(ctx, "dom_a")
	if err != nil || len(clustersA) != 1 || clustersA[0].ID != ca.ID {
		t.Fatalf("ListClustersForDomain(dom_a) = %+v, %v", clustersA, err)
	}
	clustersL, err := s.ListClustersForDomain(ctx, "")
	if err != nil || len(clustersL) != 1 || clustersL[0].ID != cl.ID {
		t.Fatalf("ListClustersForDomain(legacy) = %+v, %v", clustersL, err)
	}

	// MemoryService.LoadCapsule passes trusted domain/channel/chatKind.
	svc := NewMemoryService(s, Config{InjectFictional: false})
	svcA, err := svc.LoadCapsule(
		ctx,
		MemoryContext{DomainID: "dom_a", Channel: "pico", ChatKind: ChatKindPrivate},
		ca.ID,
		1000,
	)
	if err != nil || len(svcA.Items) != 1 {
		t.Fatalf("svc.LoadCapsule(dom_a) = %+v, %v", svcA, err)
	}
	if _, err := svc.LoadCapsule(
		ctx,
		MemoryContext{DomainID: "dom_b", Channel: "pico", ChatKind: ChatKindPrivate},
		ca.ID,
		1000,
	); err == nil {
		t.Fatal("expected svc.LoadCapsule cross-domain call to fail")
	}

	// Group chat never receives private capsule items.
	svcGroup, err := svc.LoadCapsule(
		ctx,
		MemoryContext{DomainID: "dom_a", Channel: "pico", ChatKind: ChatKindGroup},
		ca.ID,
		1000,
	)
	if err != nil {
		t.Fatalf("svc.LoadCapsule(group): %v", err)
	}
	if len(svcGroup.Items) != 0 {
		t.Fatalf("group chat leaked private capsule items: %+v", svcGroup.Items)
	}
}
