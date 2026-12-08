package memstore

import (
	"context"
	"strings"
	"testing"
	"time"
)

func newCompanionTestStore(t *testing.T, cfg Config) *Store {
	t.Helper()
	cfg.Enabled = true
	s, err := OpenForWorkspace(t.TempDir(), cfg)
	if err != nil {
		t.Fatalf("OpenForWorkspace: %v", err)
	}
	return s
}

func TestFixedContextFiltersCompanionKeysAndInjectsState(t *testing.T) {
	s := newCompanionTestStore(t, Config{
		CompanionMoodEnabled:       true,
		CompanionMoodHalfLifeHours: 12,
		RelationshipStageEnabled:   true,
		NarrativeEnabled:           true,
	})
	ctx := context.Background()
	t0 := companionTestTime(1, 10)
	s.SetClock(func() int64 { return t0.UnixMilli() })

	if err := s.SetRelationshipFull(ctx, RelationshipUpdate{
		Key: "user_name", Value: "小明", Confidence: 0.9, Audience: "private", Realm: RealmReal,
	}); err != nil {
		t.Fatalf("set user_name: %v", err)
	}
	if err := s.SetRelationshipFull(ctx, RelationshipUpdate{
		Key: RelationshipKeyStage, Value: `{"stage":"familiar","since":1,"confirmed_by":"owner"}`,
		Confidence: 0.9, Audience: "private", Realm: RealmReal,
	}); err != nil {
		t.Fatalf("set stage: %v", err)
	}
	if err := s.SetRelationshipFull(ctx, RelationshipUpdate{
		Key: RelationshipKeyStageCandidate, Value: `{"stage":"close","score":80,"evaluated_at":1}`,
		Confidence: 0.8, Audience: "private", Realm: RealmReal,
	}); err != nil {
		t.Fatalf("set candidate: %v", err)
	}
	if err := s.RecordCompanionMood(ctx, DomainLegacyUnassigned, CompanionMoodEvent{
		Reason: MoodReasonGoodNews, ValenceDelta: 0.6, EnergyDelta: 0.1, At: t0,
	}); err != nil {
		t.Fatalf("record mood: %v", err)
	}

	if _, err := s.Add(ctx, AddInput{
		Text: "第一次深夜长谈", Layer: LayerEpisodic, Facet: FacetMilestone,
		Predicate: "事件·第一次", Importance: 0.9, Audience: "private", Realm: RealmReal,
		Attributes: map[string]any{"milestone_kind": "first_deep_talk"},
	}); err != nil {
		t.Fatalf("add active milestone: %v", err)
	}
	if _, err := s.Add(ctx, AddInput{
		Text: "待确认的共同经历", Layer: LayerEpisodic, Facet: FacetMilestone,
		Predicate: "事件·第一次", Importance: 0.9, Audience: "private", Realm: RealmReal,
		ForceStatus: StatusPending, Attributes: map[string]any{"milestone_kind": "first_help"},
	}); err != nil {
		t.Fatalf("add pending milestone: %v", err)
	}

	out, usage := s.BuildFixedContextForDomain(ctx, 600, false, "pico", ChatKindPrivate, nil, DomainLegacyUnassigned)
	if !strings.Contains(out, "user_name") {
		t.Fatalf("fixed context missing user fact:\n%s", out)
	}
	for _, key := range []string{RelationshipKeyCompanionMood, RelationshipKeyEvidence,
		RelationshipKeyStage, RelationshipKeyStageCandidate} {
		if strings.Contains(out, key) {
			t.Fatalf("fixed context leaked internal key %q:\n%s", key, out)
		}
	}
	if !strings.Contains(out, "助手状态：轻快") {
		t.Fatalf("fixed context missing mood line:\n%s", out)
	}
	if !strings.Contains(out, "关系阶段：熟悉") || !strings.Contains(out, "互动尺度：") {
		t.Fatalf("fixed context missing stage gate:\n%s", out)
	}
	if !strings.Contains(out, "第一次深夜长谈") {
		t.Fatalf("fixed context missing active milestone:\n%s", out)
	}
	if strings.Contains(out, "待确认的共同经历") {
		t.Fatalf("fixed context leaked a pending milestone:\n%s", out)
	}
	if usage.MilestoneTokens <= 0 || usage.MilestoneCut != 0 {
		t.Fatalf("milestone usage = %+v", usage)
	}
	if usage.BaseTokens > 420 {
		t.Fatalf("base tokens %d exceed the base share", usage.BaseTokens)
	}
	if usage.TotalTokens != usage.BaseTokens+usage.BoundaryTokens {
		t.Fatalf("usage total drift: %+v", usage)
	}
}

func TestFixedContextCompanionOffKeepsLegacyOutput(t *testing.T) {
	s := newCompanionTestStore(t, Config{})
	ctx := context.Background()
	t0 := companionTestTime(2, 10)
	s.SetClock(func() int64 { return t0.UnixMilli() })

	if err := s.SetRelationshipFull(ctx, RelationshipUpdate{
		Key: "user_name", Value: "小明", Confidence: 0.9, Audience: "private", Realm: RealmReal,
	}); err != nil {
		t.Fatalf("set user_name: %v", err)
	}
	if err := s.RecordCompanionMood(ctx, DomainLegacyUnassigned, CompanionMoodEvent{
		Reason: MoodReasonGoodNews, ValenceDelta: 0.6, At: t0,
	}); err != nil {
		t.Fatalf("record mood: %v", err)
	}
	if err := s.SetRelationshipFull(ctx, RelationshipUpdate{
		Key: RelationshipKeyStage, Value: `{"stage":"close","since":1}`,
		Confidence: 0.9, Audience: "private", Realm: RealmReal,
	}); err != nil {
		t.Fatalf("set stage: %v", err)
	}
	if _, err := s.Add(ctx, AddInput{
		Text: "不应出现的里程碑", Layer: LayerEpisodic, Facet: FacetMilestone,
		Importance: 0.9, Audience: "private", Realm: RealmReal,
	}); err != nil {
		t.Fatalf("add milestone: %v", err)
	}

	out, usage := s.BuildFixedContextForDomain(ctx, 600, false, "pico", ChatKindPrivate, nil, DomainLegacyUnassigned)
	if !strings.Contains(out, "user_name") {
		t.Fatalf("legacy relation state missing:\n%s", out)
	}
	for _, forbidden := range []string{"助手状态", "关系阶段", "互动尺度", "共同经历", "不应出现的里程碑"} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("companion output leaked while disabled: %q\n%s", forbidden, out)
		}
	}
	if usage.MilestoneTokens != 0 || usage.MilestoneCut != 0 {
		t.Fatalf("milestone usage while disabled = %+v", usage)
	}
}

func TestMilestoneReserveCutsBeyondBudget(t *testing.T) {
	s := newCompanionTestStore(t, Config{NarrativeEnabled: true})
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if _, err := s.Add(ctx, AddInput{
			Text:  strings.Repeat("很长的共同经历描述", 20) + string(rune('A'+i)),
			Layer: LayerEpisodic, Facet: FacetMilestone, Importance: 0.9,
			Audience: "private", Realm: RealmReal,
		}); err != nil {
			t.Fatalf("add milestone %d: %v", i, err)
		}
	}
	_, usage := s.BuildFixedContextForDomain(ctx, 600, false, "pico", ChatKindPrivate, nil, DomainLegacyUnassigned)
	if usage.MilestoneTokens > 60 {
		t.Fatalf("milestone tokens %d exceed reserve", usage.MilestoneTokens)
	}
	if usage.MilestoneCut == 0 {
		t.Fatalf("expected some milestones to be cut: %+v", usage)
	}
	if usage.BaseTokens > 420 {
		t.Fatalf("base tokens %d exceed the base share", usage.BaseTokens)
	}
}

func TestMilestoneDatePrefersEventAt(t *testing.T) {
	s := newCompanionTestStore(t, Config{NarrativeEnabled: true})
	ctx := context.Background()
	eventAt := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local).UnixMilli()
	if _, err := s.Add(ctx, AddInput{
		Text: "第一次见面", Layer: LayerEpisodic, Facet: FacetMilestone,
		Importance: 0.9, Audience: "private", Realm: RealmReal, EventAt: &eventAt,
		Attributes: map[string]any{"milestone_kind": "first_meet"},
	}); err != nil {
		t.Fatalf("add milestone: %v", err)
	}
	out, _ := s.BuildFixedContextForDomain(ctx, 600, false, "pico", ChatKindPrivate, nil, DomainLegacyUnassigned)
	if !strings.Contains(out, "2026-11-20 第一次见面：第一次见面") {
		t.Fatalf("milestone date/kind not rendered:\n%s", out)
	}
}
