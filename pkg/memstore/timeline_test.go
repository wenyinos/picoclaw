package memstore

import (
	"context"
	"testing"
)

func TestListTimeline_FiltersAndOrdering(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	t1 := int64(1700000100000)
	t2 := int64(1700000200000)
	t3 := int64(1700000300000)

	// Dated entry in owner/real/private.
	dated, err := s.Add(ctx, AddInput{
		Text:         "第一次去海边看日出",
		Realm:        RealmReal,
		Layer:        LayerEpisodic,
		Audience:     "private",
		DomainID:     "owner",
		EventAt:      &t2,
		SourceType:   SourceExplicit,
		EvidenceText: "我们第一次去海边看日出",
	})
	if err != nil {
		t.Fatalf("add dated: %v", err)
	}
	// Milestone entry in owner/real/private.
	ms, err := s.Add(ctx, AddInput{
		Text:       "第一次长聊到深夜",
		Realm:      RealmReal,
		Layer:      LayerEpisodic,
		Facet:      FacetMilestone,
		Audience:   "private",
		DomainID:   "owner",
		EventAt:    &t3,
		SourceType: SourceExplicit,
	})
	if err != nil {
		t.Fatalf("add milestone: %v", err)
	}
	// Other domain entry must be excluded.
	if _, err := s.Add(ctx, AddInput{
		Text:       "其他域事件",
		Realm:      RealmReal,
		Layer:      LayerEpisodic,
		Audience:   "private",
		DomainID:   "other",
		EventAt:    &t3,
		SourceType: SourceExplicit,
	}); err != nil {
		t.Fatalf("add other domain: %v", err)
	}
	// Undated non-milestone entry must be excluded.
	if _, err := s.Add(ctx, AddInput{
		Text:       "普通无日期偏好",
		Realm:      RealmReal,
		Layer:      LayerProfile,
		Audience:   "private",
		DomainID:   "owner",
		SourceType: SourceExplicit,
	}); err != nil {
		t.Fatalf("add undated: %v", err)
	}
	// Archived dated entry must be excluded.
	arch, err := s.Add(ctx, AddInput{
		Text:       "已归档事件",
		Realm:      RealmReal,
		Layer:      LayerEpisodic,
		Audience:   "private",
		DomainID:   "owner",
		EventAt:    &t1,
		SourceType: SourceExplicit,
	})
	if err != nil {
		t.Fatalf("add archived: %v", err)
	}
	if err := s.SetStatus(ctx, arch.Entry.ID, StatusArchived); err != nil {
		t.Fatalf("SetStatus(archived): %v", err)
	}

	// Active cluster with stage_start/stage_end.
	ss, se := t1, t2
	cl, err := s.CreateCluster(ctx, Cluster{
		Title:      "夏日旅行",
		Topic:      "travel",
		Realm:      RealmReal,
		DomainID:   "owner",
		StageStart: &ss,
		StageEnd:   &se,
	})
	if err != nil {
		t.Fatalf("CreateCluster: %v", err)
	}
	if err := s.AddClusterMembers(ctx, cl.ID, []string{dated.Entry.ID}); err != nil {
		t.Fatalf("AddClusterMembers: %v", err)
	}

	items, err := s.ListTimeline(ctx, TimelineOptions{
		DomainID: "owner",
		Realm:    RealmReal,
		Limit:    20,
	})
	if err != nil {
		t.Fatalf("ListTimeline: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 timeline items (milestone + entry + cluster), got %d: %+v", len(items), items)
	}
	if items[0].Kind != "milestone" || items[0].EntryID != ms.Entry.ID {
		t.Fatalf("expected milestone first, got %+v", items[0])
	}
	if items[1].Kind != "entry" || items[1].EntryID != dated.Entry.ID || items[1].EvidenceCount < 1 {
		t.Fatalf("expected dated entry second with evidence, got %+v", items[1])
	}
	if items[2].Kind != "cluster" || items[2].ClusterID != cl.ID || items[2].EvidenceCount != 1 {
		t.Fatalf("expected cluster third with 1 member, got %+v", items[2])
	}

	// Private audience filter excludes clusters (no audience column) and returns matching entries only.
	privOnly, err := s.ListTimeline(ctx, TimelineOptions{
		DomainID: "owner",
		Realm:    RealmReal,
		Audience: "private",
		Limit:    20,
	})
	if err != nil {
		t.Fatalf("ListTimeline(private): %v", err)
	}
	if len(privOnly) != 2 {
		t.Fatalf("expected 2 entry items for private audience, got %d", len(privOnly))
	}
}
