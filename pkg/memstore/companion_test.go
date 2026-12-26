package memstore

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

func companionTestTime(day int, hour int) time.Time {
	return time.Date(2026, 12, day, hour, 0, 0, 0, time.UTC)
}

func TestCompanionMoodDecayAndAtomicEvents(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	t0 := companionTestTime(1, 10)
	s.SetClock(func() int64 { return t0.UnixMilli() })

	if err := s.RecordCompanionMood(ctx, DomainLegacyUnassigned, CompanionMoodEvent{
		Reason: MoodReasonGoodNews, ValenceDelta: 0.6, EnergyDelta: 0.1, At: t0,
	}); err != nil {
		t.Fatalf("RecordCompanionMood: %v", err)
	}
	m, err := s.GetCompanionMood(ctx, DomainLegacyUnassigned)
	if err != nil {
		t.Fatalf("GetCompanionMood: %v", err)
	}
	if math.Abs(m.Valence-0.6) > 1e-9 || math.Abs(m.Energy-0.6) > 1e-9 {
		t.Fatalf("mood after good news = %+v", m)
	}

	// Half a half-life later the baseline must decay before the next event is
	// applied. Without decay-first semantics the cold event would add to 0.6.
	t1 := t0.Add(12 * time.Hour)
	s.SetClock(func() int64 { return t1.UnixMilli() })
	m, err = s.GetCompanionMood(ctx, DomainLegacyUnassigned)
	if err != nil {
		t.Fatalf("GetCompanionMood: %v", err)
	}
	if math.Abs(m.Valence-0.3) > 1e-6 || math.Abs(m.Energy-0.55) > 1e-6 {
		t.Fatalf("decayed mood = %+v", m)
	}
	if err := s.RecordCompanionMood(ctx, DomainLegacyUnassigned, CompanionMoodEvent{
		Reason: MoodReasonCold, ValenceDelta: -0.3, EnergyDelta: -0.1, At: t1,
	}); err != nil {
		t.Fatalf("RecordCompanionMood cold: %v", err)
	}
	m, err = s.GetCompanionMood(ctx, DomainLegacyUnassigned)
	if err != nil {
		t.Fatalf("GetCompanionMood: %v", err)
	}
	if math.Abs(m.Valence-0.0) > 1e-6 || math.Abs(m.Energy-0.45) > 1e-6 {
		t.Fatalf("mood after decayed cold event = %+v", m)
	}
	if m.Reason != MoodReasonCold {
		t.Fatalf("reason = %q, want cold", m.Reason)
	}
}

func TestCompanionMoodThrottles(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	t0 := companionTestTime(2, 10)
	s.SetClock(func() int64 { return t0.UnixMilli() })

	if err := s.RecordCompanionMood(ctx, DomainLegacyUnassigned, CompanionMoodEvent{
		Reason: MoodReasonCold, ValenceDelta: -0.3, At: t0,
	}); err != nil {
		t.Fatalf("first cold: %v", err)
	}
	// A second cold event inside six hours is dropped, not accumulated.
	if err := s.RecordCompanionMood(ctx, DomainLegacyUnassigned, CompanionMoodEvent{
		Reason: MoodReasonCold, ValenceDelta: -0.3, At: t0.Add(time.Hour),
	}); err != nil {
		t.Fatalf("throttled cold: %v", err)
	}
	m, _ := s.GetCompanionMood(ctx, DomainLegacyUnassigned)
	if m.Valence < -0.31 || m.Valence > -0.27 {
		t.Fatalf("throttled cold changed valence too far: %+v", m)
	}
	// After the window a new cold event applies.
	if err := s.RecordCompanionMood(ctx, DomainLegacyUnassigned, CompanionMoodEvent{
		Reason: MoodReasonCold, ValenceDelta: -0.3, At: t0.Add(7 * time.Hour),
	}); err != nil {
		t.Fatalf("later cold: %v", err)
	}
	m, _ = s.GetCompanionMood(ctx, DomainLegacyUnassigned)
	if m.Reason != MoodReasonCold || m.Valence > -0.45 {
		t.Fatalf("later cold not applied: %+v", m)
	}

	// Absence is once per local day.
	if err := s.RecordCompanionMood(ctx, DomainLegacyUnassigned, CompanionMoodEvent{
		Reason: MoodReasonAbsent, ValenceDelta: -0.2, At: t0.Add(8 * time.Hour),
	}); err != nil {
		t.Fatalf("absent: %v", err)
	}
	before, _ := s.GetCompanionMood(ctx, DomainLegacyUnassigned)
	if err := s.RecordCompanionMood(ctx, DomainLegacyUnassigned, CompanionMoodEvent{
		Reason: MoodReasonAbsent, ValenceDelta: -0.2, At: t0.Add(9 * time.Hour),
	}); err != nil {
		t.Fatalf("same-day absent: %v", err)
	}
	after, _ := s.GetCompanionMood(ctx, DomainLegacyUnassigned)
	if math.Abs(before.Valence-after.Valence) > 1e-9 {
		t.Fatalf("same-day absence was applied twice: %+v -> %+v", before, after)
	}
	if err := s.RecordCompanionMood(ctx, DomainLegacyUnassigned, CompanionMoodEvent{
		Reason: MoodReasonAbsent, ValenceDelta: -0.2, At: t0.Add(24 * time.Hour),
	}); err != nil {
		t.Fatalf("next-day absent: %v", err)
	}
	next, _ := s.GetCompanionMood(ctx, DomainLegacyUnassigned)
	wantBaseAt := t0.Add(24 * time.Hour).UnixMilli()
	if next.BaseAt != wantBaseAt {
		t.Fatalf("next-day absence base_at = %d, want %d", next.BaseAt, wantBaseAt)
	}
	if next.LastSilenceDay != t0.Add(24*time.Hour).Format("2006-01-02") {
		t.Fatalf("next-day absence last_silence_day = %q", next.LastSilenceDay)
	}
}

func TestRelationshipEvidenceCounters(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	day1 := companionTestTime(3, 10)
	day2 := companionTestTime(4, 10)

	if err := s.BumpRelationshipEvidence(ctx, DomainLegacyUnassigned, EvidenceDelta{
		Messages: 1, Night: true,
	}, day1); err != nil {
		t.Fatalf("first bump: %v", err)
	}
	if err := s.BumpRelationshipEvidence(ctx, DomainLegacyUnassigned, EvidenceDelta{
		Messages: 2,
	}, day1.Add(time.Hour)); err != nil {
		t.Fatalf("second bump: %v", err)
	}
	if err := s.BumpRelationshipEvidence(ctx, DomainLegacyUnassigned, EvidenceDelta{
		Messages: 1, Thanks: 1, AIMentions: 2, Intrusion: 1,
	}, day2); err != nil {
		t.Fatalf("third bump: %v", err)
	}
	ev, err := s.GetRelationshipEvidence(ctx, DomainLegacyUnassigned)
	if err != nil {
		t.Fatalf("GetRelationshipEvidence: %v", err)
	}
	if ev.ActiveDays != 2 || ev.MessageCount != 4 || ev.NightMessages != 1 ||
		ev.Thanks != 1 || ev.AIMentions != 2 || ev.IntrusionHits != 1 || ev.DailyCount != 1 {
		t.Fatalf("evidence = %+v", ev)
	}
}

func TestRelationshipStageOwnerConfirmAndConflict(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	s.SetClock(func() int64 { return companionTestTime(8, 10).UnixMilli() })

	if _, err := s.Add(ctx, AddInput{
		Text: "第一次深夜长谈", Layer: LayerEpisodic, Facet: FacetMilestone,
		Predicate: "事件·第一次", Importance: 0.9, Audience: "private", Realm: RealmReal,
	}); err != nil {
		t.Fatalf("add milestone: %v", err)
	}
	// Seven active days, enough messages and thanks to cross the familiarity
	// threshold. The first day carries most of the message count.
	base := companionTestTime(1, 10)
	for i := 0; i < 7; i++ {
		delta := EvidenceDelta{Messages: 1}
		if i == 0 {
			delta.Messages = 100
		}
		if err := s.BumpRelationshipEvidence(ctx, DomainLegacyUnassigned, delta, base.AddDate(0, 0, i)); err != nil {
			t.Fatalf("bump evidence: %v", err)
		}
	}
	if err := s.BumpRelationshipEvidence(ctx, DomainLegacyUnassigned, EvidenceDelta{Thanks: 10}, base); err != nil {
		t.Fatalf("bump thanks: %v", err)
	}

	cand, err := s.ComputeRelationshipStageCandidate(ctx, DomainLegacyUnassigned, companionTestTime(8, 10))
	if err != nil {
		t.Fatalf("compute candidate: %v", err)
	}
	if cand == nil || cand.Stage != StageFamiliar {
		t.Fatalf("candidate = %+v, want familiar", cand)
	}
	if err := s.SaveRelationshipStageCandidate(
		ctx,
		DomainLegacyUnassigned,
		*cand,
		companionTestTime(8, 10),
	); err != nil {
		t.Fatalf("save candidate: %v", err)
	}
	stored, err := s.GetRelationshipStageCandidate(ctx, DomainLegacyUnassigned)
	if err != nil || stored == nil {
		t.Fatalf("stored candidate = %+v, %v", stored, err)
	}
	evalAt := stored.EvaluatedAt
	st, err := s.GetRelationshipStage(ctx, DomainLegacyUnassigned)
	if err != nil || st.Stage != StageAcquaintance {
		t.Fatalf("candidate must not change stage: %+v, %v", st, err)
	}
	if _, err := s.ConfirmRelationshipStage(
		ctx,
		DomainLegacyUnassigned,
		evalAt-1,
		StageActionConfirm,
		"",
		companionTestTime(8, 11),
	); !errors.Is(
		err,
		ErrStageCandidateConflict,
	) {
		t.Fatalf("stale confirm error = %v, want conflict", err)
	}
	st, err = s.ConfirmRelationshipStage(
		ctx,
		DomainLegacyUnassigned,
		evalAt,
		StageActionConfirm,
		"",
		companionTestTime(8, 11),
	)
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if st.Stage != StageFamiliar || st.ConfirmedBy != "owner" {
		t.Fatalf("confirmed stage = %+v", st)
	}
	left, _ := s.GetRelationshipStageCandidate(ctx, DomainLegacyUnassigned)
	if left != nil {
		t.Fatalf("candidate was not cleared: %+v", left)
	}

	// Reject the next candidate and honour a seven-day cooldown.
	next := RelationshipStageCandidate{Stage: StageClose, Score: 80}
	if err := s.SaveRelationshipStageCandidate(
		ctx,
		DomainLegacyUnassigned,
		next,
		companionTestTime(9, 10),
	); err != nil {
		t.Fatalf("save next: %v", err)
	}
	cand, _ = s.GetRelationshipStageCandidate(ctx, DomainLegacyUnassigned)
	if _, err := s.ConfirmRelationshipStage(
		ctx,
		DomainLegacyUnassigned,
		cand.EvaluatedAt,
		StageActionReject,
		"",
		companionTestTime(9, 11),
	); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if c, _ := s.ComputeRelationshipStageCandidate(ctx, DomainLegacyUnassigned, companionTestTime(16, 10)); c != nil {
		t.Fatalf("candidate during cooldown = %+v", c)
	}
}

func TestRelationshipStageProtectiveExit(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	t0 := companionTestTime(12, 10)
	s.SetClock(func() int64 { return t0.UnixMilli() })

	if err := s.SaveRelationshipStageCandidate(ctx, DomainLegacyUnassigned,
		RelationshipStageCandidate{Stage: StageDependentRisk, Score: 85}, t0); err != nil {
		t.Fatalf("save protective candidate: %v", err)
	}
	cand, _ := s.GetRelationshipStageCandidate(ctx, DomainLegacyUnassigned)
	if cand == nil {
		t.Fatal("protective candidate missing")
	}
	// Guard exit is invalid while the stage is not protective.
	if _, err := s.ConfirmRelationshipStage(
		ctx,
		DomainLegacyUnassigned,
		cand.EvaluatedAt,
		StageActionExitGuard,
		StageFamiliar,
		t0,
	); !errors.Is(
		err,
		ErrStageActionInvalid,
	) {
		t.Fatalf("exit before protective = %v, want invalid", err)
	}
	if _, err := s.ConfirmRelationshipStage(
		ctx,
		DomainLegacyUnassigned,
		cand.EvaluatedAt,
		StageActionConfirm,
		"",
		t0,
	); err != nil {
		t.Fatalf("confirm protective: %v", err)
	}
	st, _ := s.GetRelationshipStage(ctx, DomainLegacyUnassigned)
	if st.Stage != StageDependentRisk {
		t.Fatalf("stage = %q, want protective", st.Stage)
	}
	if _, err := s.ConfirmRelationshipStage(
		ctx,
		DomainLegacyUnassigned,
		0,
		StageActionExitGuard,
		StageDependentRisk,
		t0,
	); !errors.Is(
		err,
		ErrStageActionInvalid,
	) {
		t.Fatalf("exit to protective = %v, want invalid", err)
	}
	st, err := s.ConfirmRelationshipStage(
		ctx,
		DomainLegacyUnassigned,
		0,
		StageActionExitGuard,
		StageFamiliar,
		t0.Add(time.Hour),
	)
	if err != nil {
		t.Fatalf("exit protective: %v", err)
	}
	if st.Stage != StageFamiliar {
		t.Fatalf("stage after exit = %q, want familiar", st.Stage)
	}
}

func TestRemoveCompanionKeyWhitelist(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	t0 := companionTestTime(13, 10)
	s.SetClock(func() int64 { return t0.UnixMilli() })

	if err := s.RemoveCompanionKey(ctx, DomainLegacyUnassigned, "user_name", t0); err == nil {
		t.Fatal("removing a user fact key must be rejected")
	}
	if err := s.RecordCompanionMood(ctx, DomainLegacyUnassigned, CompanionMoodEvent{
		Reason: MoodReasonGoodNews, ValenceDelta: 0.5, EnergyDelta: 0.1, At: t0,
	}); err != nil {
		t.Fatalf("record mood: %v", err)
	}
	if err := s.RemoveCompanionKey(ctx, DomainLegacyUnassigned, RelationshipKeyCompanionMood, t0); err != nil {
		t.Fatalf("remove mood: %v", err)
	}
	m, _ := s.GetCompanionMood(ctx, DomainLegacyUnassigned)
	if m.Valence != 0 || m.Energy != 0.5 {
		t.Fatalf("mood after removal = %+v, want neutral", m)
	}
}

func TestRecallFeedbackQueryAndIdempotence(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	rec, err := s.CreateRecall(ctx, Recall{
		DomainID: DomainLegacyUnassigned, Topic: "silence_greeting",
		DedupKey: "feedback-test", TriggerKind: "silence",
	})
	if err != nil {
		t.Fatalf("CreateRecall: %v", err)
	}
	if err := s.MarkRecallStatus(ctx, rec.ID, RecallSent); err != nil {
		t.Fatalf("MarkRecallStatus: %v", err)
	}
	list, err := s.ListSentRecallsWithoutFeedback(ctx, DomainLegacyUnassigned, 0, 5)
	if err != nil || len(list) != 1 {
		t.Fatalf("sent recalls without feedback = %d, %v", len(list), err)
	}
	if err := s.RecordRecallFeedback(ctx, rec.ID, "responded"); err != nil {
		t.Fatalf("RecordRecallFeedback: %v", err)
	}
	// A duplicate scan must not add a second feedback row.
	if err := s.RecordRecallFeedback(ctx, rec.ID, "responded"); err != nil {
		t.Fatalf("duplicate RecordRecallFeedback: %v", err)
	}
	list, err = s.ListSentRecallsWithoutFeedback(ctx, DomainLegacyUnassigned, 0, 5)
	if err != nil || len(list) != 0 {
		t.Fatalf("recall remained unfeedbacked: %d, %v", len(list), err)
	}
}

func TestNormalizeLLMCandidateMilestoneForcesPending(t *testing.T) {
	ms := int64(1765000000000)
	in, ok := normalizeLLMCandidate(LLMCandidate{
		Text: "第一次深夜长谈", Layer: LayerProfile,
		MilestoneKind: "first_deep_talk", MilestoneAt: &ms,
	}, "model", "prompt")
	if !ok {
		t.Fatal("valid milestone candidate was dropped")
	}
	if in.Layer != LayerEpisodic || in.Facet != FacetMilestone || in.ForceStatus != StatusPending {
		t.Fatalf("milestone normalization = %+v", in)
	}
	if in.Attributes["milestone_kind"] != "first_deep_talk" || in.EventAt == nil || *in.EventAt != ms {
		t.Fatalf("milestone attributes/event_at = %+v", in)
	}

	in, ok = normalizeLLMCandidate(LLMCandidate{
		Text: "普通事实", MilestoneKind: "invented_kind",
	}, "model", "prompt")
	if !ok || in.Facet == FacetMilestone || in.ForceStatus != "" {
		t.Fatalf("invalid milestone kind was not dropped: %+v", in)
	}
}

func TestRuleMilestoneStaysPending(t *testing.T) {
	s := newCompanionTestStore(t, Config{NarrativeEnabled: true})
	ctx := context.Background()
	results, err := s.ExtractTurnAt(ctx, "第一次深夜长谈，我们聊了很久", "", "session-1",
		companionTestTime(20, 23), true)
	if err != nil {
		t.Fatalf("ExtractTurnAt: %v", err)
	}
	if len(results) != 1 || results[0].Entry == nil {
		t.Fatalf("results = %+v", results)
	}
	entry := results[0].Entry
	if entry.Facet != FacetMilestone || entry.Layer != LayerEpisodic {
		t.Fatalf("entry = %+v", entry)
	}
	if entry.Status != StatusPending {
		t.Fatalf("rule milestone status = %q, want pending", entry.Status)
	}
	if entry.Attributes["milestone_kind"] != MilestoneKindManual {
		t.Fatalf("milestone kind = %+v", entry.Attributes)
	}
}

func TestRelationshipKeyEncodeDecode(t *testing.T) {
	if got := encodeRelationshipKey("", "user_name"); got != "user_name" {
		t.Fatalf("empty domain = %q, want user_name", got)
	}
	if got := encodeRelationshipKey(DomainLegacyUnassigned, "ai_mood"); got != "ai_mood" {
		t.Fatalf("legacy domain = %q, want ai_mood", got)
	}
	encoded := encodeRelationshipKey("dom_a", "user_name")
	if encoded != "d:dom_a:user_name" {
		t.Fatalf("encoded = %q, want d:dom_a:user_name", encoded)
	}
	// Idempotent for already-encoded keys with the same domain prefix.
	if got := encodeRelationshipKey("dom_a", encoded); got != encoded {
		t.Fatalf("idempotent encode = %q, want %q", got, encoded)
	}
	dom, raw, ok := decodeRelationshipKey(encoded)
	if !ok || dom != "dom_a" || raw != "user_name" {
		t.Fatalf("decode = (%q, %q, %v)", dom, raw, ok)
	}
	if dom, raw, ok := decodeRelationshipKey("plain_key"); ok || dom != "" || raw != "plain_key" {
		t.Fatalf("decode plain = (%q, %q, %v)", dom, raw, ok)
	}
	if _, _, ok := decodeRelationshipKey("d::bad"); ok {
		t.Fatal("expected empty domain to fail decode")
	}
}

func TestRelationshipAndCompanionMultiDomainIsolation(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	s.SetClock(func() int64 { return now.UnixMilli() })
	s.companionMoodEnabled.Store(true)
	s.relationshipStageEnabled.Store(true)
	s.companionMoodHalfLife.Store(12)

	// Write same logical key in legacy, domain A and domain B.
	for _, tc := range []struct {
		domain, value string
	}{
		{DomainLegacyUnassigned, "legacy-nick"},
		{"dom_a", "alpha-nick"},
		{"dom_b", "beta-nick"},
	} {
		if err := s.SetRelationshipFull(ctx, RelationshipUpdate{
			Key: "user_name", Value: tc.value, Confidence: 0.9,
			DomainID: tc.domain, Realm: RealmReal, Audience: "private",
		}); err != nil {
			t.Fatalf("SetRelationshipFull(%s): %v", tc.domain, err)
		}
	}
	// Update domain A once to exercise history archiving with encoded key.
	if err := s.SetRelationshipFull(ctx, RelationshipUpdate{
		Key: "user_name", Value: "alpha-nick-v2", Confidence: 0.95,
		DomainID: "dom_a", Realm: RealmReal, Audience: "private",
	}); err != nil {
		t.Fatalf("SetRelationshipFull(dom_a v2): %v", err)
	}

	gotA, err := s.GetRelationshipForContext(ctx, MemoryContext{DomainID: "dom_a"})
	if err != nil {
		t.Fatalf("GetRelationshipForContext(dom_a): %v", err)
	}
	if len(gotA) != 1 || gotA[0].Key != "user_name" || gotA[0].Value != "alpha-nick-v2" {
		t.Fatalf("dom_a relationship = %+v", gotA)
	}
	gotB, err := s.GetRelationshipForContext(ctx, MemoryContext{DomainID: "dom_b"})
	if err != nil {
		t.Fatalf("GetRelationshipForContext(dom_b): %v", err)
	}
	if len(gotB) != 1 || gotB[0].Key != "user_name" || gotB[0].Value != "beta-nick" {
		t.Fatalf("dom_b relationship = %+v", gotB)
	}
	gotL, err := s.GetRelationshipForContext(ctx, LegacyContext())
	if err != nil {
		t.Fatalf("GetRelationshipForContext(legacy): %v", err)
	}
	if len(gotL) != 1 || gotL[0].Key != "user_name" || gotL[0].Value != "legacy-nick" {
		t.Fatalf("legacy relationship = %+v", gotL)
	}

	histA, err := s.GetRelationshipHistoryForDomain(ctx, "dom_a", "user_name")
	if err != nil {
		t.Fatalf("GetRelationshipHistoryForDomain(dom_a): %v", err)
	}
	if len(histA) != 1 || histA[0].Key != "user_name" || histA[0].Value != "alpha-nick" {
		t.Fatalf("dom_a history = %+v", histA)
	}

	// Companion mood, evidence and stage stay isolated across domains.
	if err := s.RecordCompanionMood(ctx, "dom_a", CompanionMoodEvent{
		Reason: MoodReasonGoodNews, ValenceDelta: 0.6, EnergyDelta: 0.2, At: now,
	}); err != nil {
		t.Fatalf("RecordCompanionMood(dom_a): %v", err)
	}
	if err := s.RecordCompanionMood(ctx, "dom_b", CompanionMoodEvent{
		Reason: MoodReasonCold, ValenceDelta: -0.5, EnergyDelta: -0.2, At: now,
	}); err != nil {
		t.Fatalf("RecordCompanionMood(dom_b): %v", err)
	}
	moodA, err := s.GetCompanionMood(ctx, "dom_a")
	if err != nil || moodA.Valence <= 0 {
		t.Fatalf("moodA = %+v, %v", moodA, err)
	}
	moodB, err := s.GetCompanionMood(ctx, "dom_b")
	if err != nil || moodB.Valence >= 0 {
		t.Fatalf("moodB = %+v, %v", moodB, err)
	}
	if err := s.BumpRelationshipEvidence(ctx, "dom_a", EvidenceDelta{Messages: 3}, now); err != nil {
		t.Fatalf("BumpRelationshipEvidence(dom_a): %v", err)
	}
	evB, err := s.GetRelationshipEvidence(ctx, "dom_b")
	if err != nil || evB.MessageCount != 0 {
		t.Fatalf("dom_b evidence leaked: %+v, %v", evB, err)
	}
	candA := RelationshipStageCandidate{Stage: StageFamiliar, Score: 50, Reasons: []string{"test"}}
	if err := s.SaveRelationshipStageCandidate(ctx, "dom_a", candA, now); err != nil {
		t.Fatalf("SaveRelationshipStageCandidate(dom_a): %v", err)
	}
	if _, err := s.ConfirmRelationshipStage(ctx, "dom_a", now.UnixMilli(), StageActionConfirm, "", now); err != nil {
		t.Fatalf("ConfirmRelationshipStage(dom_a): %v", err)
	}
	stA, err := s.GetRelationshipStage(ctx, "dom_a")
	if err != nil || stA.Stage != StageFamiliar {
		t.Fatalf("stA = %+v, %v", stA, err)
	}
	stB, err := s.GetRelationshipStage(ctx, "dom_b")
	if err != nil || stB.Stage != StageAcquaintance {
		t.Fatalf("stB = %+v, %v", stB, err)
	}

	// BuildFixedContextForDomain hides companion JSON keys and renders logical user_name.
	fixedA, _ := s.BuildFixedContextForDomain(ctx, 800, false, "pico", ChatKindPrivate, nil, "dom_a")
	if !strings.Contains(fixedA, "- user_name: alpha-nick-v2") {
		t.Fatalf("fixedA missing logical user_name: %s", fixedA)
	}
	if strings.Contains(fixedA, "d:dom_a:") || strings.Contains(fixedA, RelationshipKeyCompanionMood) ||
		strings.Contains(fixedA, RelationshipKeyStage) {
		t.Fatalf("fixedA leaked encoded/internal key: %s", fixedA)
	}

	// Removing a companion key in dom_a must not affect dom_b.
	if err := s.RemoveCompanionKey(ctx, "dom_a", RelationshipKeyCompanionMood, now); err != nil {
		t.Fatalf("RemoveCompanionKey(dom_a): %v", err)
	}
	moodB, err = s.GetCompanionMood(ctx, "dom_b")
	if err != nil || moodB.Valence >= 0 {
		t.Fatalf("moodB affected by dom_a delete: %+v, %v", moodB, err)
	}

	// Forgetting an entry linked via source_event_id removes encoded relationship row.
	entryRes, err := s.Add(ctx, AddInput{
		Text: "我在 dom_a 喜欢被叫小北", Realm: RealmReal, Layer: LayerProfile,
		DomainID: "dom_a", Audience: "private",
	})
	if err != nil {
		t.Fatalf("Add(dom_a): %v", err)
	}
	if err := s.SetRelationshipFull(ctx, RelationshipUpdate{
		Key: "pet_name", Value: "小北", Confidence: 0.9,
		DomainID: "dom_a", Realm: RealmReal, Audience: "private",
		SourceEventID: "entry:" + entryRes.Entry.ID,
	}); err != nil {
		t.Fatalf("SetRelationshipFull(pet_name): %v", err)
	}
	if _, err := s.Forget(ctx, entryRes.Entry.ID, false); err != nil {
		t.Fatalf("Forget(dom_a): %v", err)
	}
	gotAfterForget, err := s.GetRelationshipForContext(ctx, MemoryContext{DomainID: "dom_a"})
	if err != nil {
		t.Fatalf("GetRelationshipForContext after forget: %v", err)
	}
	for _, r := range gotAfterForget {
		if r.Key == "pet_name" {
			t.Fatalf("pet_name should have been deleted on forget: %+v", gotAfterForget)
		}
	}
}
