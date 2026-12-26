package memstore

import (
	"context"
	"testing"
)

func TestSuggestTopicClusters_IdempotentAndPreservesActive(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	t1 := int64(1700000100000)
	t2 := int64(1700000200000)
	t3 := int64(1700000300000)

	for _, tc := range []struct {
		text string
		at   int64
	}{
		{"喜欢喝拿铁", t1},
		{"喜欢喝美式", t2},
		{"喜欢喝手冲", t3},
	} {
		if _, err := s.Add(ctx, AddInput{
			Text:       tc.text,
			Realm:      RealmReal,
			Layer:      LayerProfile,
			Audience:   "private",
			Predicate:  "coffee_preference",
			EventAt:    &tc.at,
			DomainID:   "owner",
			SourceType: SourceExplicit,
		}); err != nil {
			t.Fatalf("add %q: %v", tc.text, err)
		}
	}

	// Below minMembers threshold should produce nothing.
	none, err := s.SuggestTopicClusters(ctx, "owner", 4)
	if err != nil {
		t.Fatalf("SuggestTopicClusters(min=4): %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("expected 0 clusters, got %d", len(none))
	}

	// Default minMembers=3 creates one proposed cluster with stage bounds.
	created, err := s.SuggestTopicClusters(ctx, "owner", 0)
	if err != nil {
		t.Fatalf("SuggestTopicClusters(default): %v", err)
	}
	if len(created) != 1 {
		t.Fatalf("expected 1 proposed cluster, got %d", len(created))
	}
	c := created[0]
	if c.Status != "proposed" {
		t.Fatalf("expected status proposed, got %q", c.Status)
	}
	if c.StageStart == nil || *c.StageStart != t1 {
		t.Fatalf("expected stage_start %d, got %v", t1, c.StageStart)
	}
	if c.StageEnd == nil || *c.StageEnd != t3 {
		t.Fatalf("expected stage_end %d, got %v", t3, c.StageEnd)
	}

	// Calling again must be idempotent.
	again, err := s.SuggestTopicClusters(ctx, "owner", 3)
	if err != nil {
		t.Fatalf("SuggestTopicClusters(again): %v", err)
	}
	if len(again) != 0 {
		t.Fatalf("expected 0 new clusters on repeat call, got %d", len(again))
	}

	// Approve promotes proposed -> active.
	if err := s.ApproveCluster(ctx, c.ID); err != nil {
		t.Fatalf("ApproveCluster: %v", err)
	}
	// Repeating ApproveCluster on an already active cluster is a no-op.
	if err := s.ApproveCluster(ctx, c.ID); err != nil {
		t.Fatalf("ApproveCluster(repeat): %v", err)
	}

	// New entries with the same topic must not overwrite or duplicate the active cluster.
	for _, text := range []string{"喜欢喝冷萃", "喜欢喝澳白", "喜欢喝摩卡"} {
		if _, err := s.Add(ctx, AddInput{
			Text:       text,
			Realm:      RealmReal,
			Layer:      LayerProfile,
			Audience:   "private",
			Predicate:  "coffee_preference",
			DomainID:   "owner",
			SourceType: SourceExplicit,
		}); err != nil {
			t.Fatalf("add extra %q: %v", text, err)
		}
	}
	dup, err := s.SuggestTopicClusters(ctx, "owner", 3)
	if err != nil {
		t.Fatalf("SuggestTopicClusters(after active): %v", err)
	}
	if len(dup) != 0 {
		t.Fatalf("expected manual/approved active cluster to block duplicate suggestion, got %d", len(dup))
	}
}

func TestGenerateSummaryWithReviewAndApprovedContext(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	e1, err := s.Add(ctx, AddInput{
		Text:       "周末去了西湖散步",
		Realm:      RealmReal,
		Layer:      LayerEpisodic,
		Audience:   "private",
		DomainID:   "owner",
		SourceType: SourceExplicit,
	})
	if err != nil {
		t.Fatalf("add e1: %v", err)
	}
	e2, err := s.Add(ctx, AddInput{
		Text:       "晚上吃了杭州菜",
		Realm:      RealmReal,
		Layer:      LayerEpisodic,
		Audience:   "private",
		DomainID:   "owner",
		SourceType: SourceExplicit,
	})
	if err != nil {
		t.Fatalf("add e2: %v", err)
	}

	cluster, err := s.CreateCluster(ctx, Cluster{
		Title:    "杭州周末",
		Topic:    "travel",
		Realm:    RealmReal,
		DomainID: "owner",
	})
	if err != nil {
		t.Fatalf("CreateCluster: %v", err)
	}
	if err := s.AddClusterMembers(ctx, cluster.ID, []string{e1.Entry.ID, e2.Entry.ID}); err != nil {
		t.Fatalf("AddClusterMembers: %v", err)
	}

	// Pending summary must not appear in ApprovedSummariesForContext.
	pending, err := s.GenerateSummaryWithReview(ctx, cluster.ID, nil, "pending")
	if err != nil {
		t.Fatalf("GenerateSummaryWithReview(pending): %v", err)
	}
	if pending.ReviewStatus != "pending" {
		t.Fatalf("expected pending review_status, got %q", pending.ReviewStatus)
	}
	approved, err := s.ApprovedSummariesForContext(ctx, "owner", RealmReal, 0)
	if err != nil {
		t.Fatalf("ApprovedSummariesForContext(pending): %v", err)
	}
	if len(approved) != 0 {
		t.Fatalf("expected 0 approved summaries, got %d", len(approved))
	}

	// Approved summary appears and respects budget/realm/invalidation.
	okSum, err := s.GenerateSummaryWithReview(ctx, cluster.ID, nil, "approved")
	if err != nil {
		t.Fatalf("GenerateSummaryWithReview(approved): %v", err)
	}
	approved, err = s.ApprovedSummariesForContext(ctx, "owner", RealmReal, 0)
	if err != nil {
		t.Fatalf("ApprovedSummariesForContext(approved): %v", err)
	}
	if len(approved) != 1 || approved[0].ID != okSum.ID {
		t.Fatalf("expected approved summary %d, got %+v", okSum.ID, approved)
	}
	// Budget too small excludes it.
	trimmed, err := s.ApprovedSummariesForContext(ctx, "owner", RealmReal, 1)
	if err != nil {
		t.Fatalf("ApprovedSummariesForContext(budget=1): %v", err)
	}
	if len(trimmed) != 0 {
		t.Fatalf("expected budget=1 to drop summary, got %d", len(trimmed))
	}
	// Invalidated summary must not appear.
	if _, err := s.InvalidateClusterSummaries(ctx, cluster.ID, "test"); err != nil {
		t.Fatalf("InvalidateClusterSummaries: %v", err)
	}
	afterInv, err := s.ApprovedSummariesForContext(ctx, "owner", RealmReal, 0)
	if err != nil {
		t.Fatalf("ApprovedSummariesForContext(invalidated): %v", err)
	}
	if len(afterInv) != 0 {
		t.Fatalf("expected 0 summaries after invalidation, got %d", len(afterInv))
	}
}
