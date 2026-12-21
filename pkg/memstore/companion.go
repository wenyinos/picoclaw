package memstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// Companion state keys live in relationship_state. They are derived state, not
// user facts: every value is a JSON document (or a stage string) that can be
// removed without touching the original memories.
const (
	RelationshipKeyCompanionMood  = "ai_mood"
	RelationshipKeyEvidence       = "relationship_evidence"
	RelationshipKeyStage          = "relationship_stage"
	RelationshipKeyStageCandidate = "relationship_stage_candidate"
	FacetMilestone                = "关系里程碑"
	MilestoneKindManual           = "manual"
)

// Companion stage values. dependent_risk is a protective state, not a higher
// intimacy level: its gates only tighten.
const (
	StageAcquaintance  = "acquaintance"
	StageFamiliar      = "familiar"
	StageClose         = "close"
	StageDependentRisk = "dependent_risk"
)

// Mood reason codes. They are written to state instead of message text.
const (
	MoodReasonGoodNews  = "user_good_news"
	MoodReasonCold      = "user_cold"
	MoodReasonAbsent    = "user_absent"
	MoodReasonThanks    = "user_thanks"
	MoodReasonRecallOK  = "recall_answered"
	MoodReasonRecallBad = "recall_ignored"
	MoodReasonStage     = "stage_confirmed"
)

// Stage actions accepted by ConfirmRelationshipStage.
const (
	StageActionConfirm   = "confirm"
	StageActionReject    = "reject"
	StageActionExitGuard = "exit_guard"
)

// ErrStageCandidateConflict reports a concurrent candidate change. API callers
// must surface it as 409 instead of overwriting a newer evaluation.
var ErrStageCandidateConflict = errors.New("memstore: relationship stage candidate changed")

// ErrStageActionInvalid reports an unsupported stage action or target.
var ErrStageActionInvalid = errors.New("memstore: invalid relationship stage action")

// CompanionMood is the assistant-side mood baseline. BaseAt anchors the decay;
// reads compute the effective values without writing them back.
type CompanionMood struct {
	Valence        float64 `json:"valence"`
	Energy         float64 `json:"energy"`
	Reason         string  `json:"reason,omitempty"`
	BaseAt         int64   `json:"base_at"`
	LastEventDay   string  `json:"last_event_day,omitempty"`
	LastSilenceDay string  `json:"last_silence_day,omitempty"`
	LastColdAt     int64   `json:"last_cold_at,omitempty"`
	LastThanksAt   int64   `json:"last_thanks_at,omitempty"`
}

// Intensity returns the absolute strength after decay. Values below the
// neutral threshold should be rendered as a neutral mood.
func (m CompanionMood) Intensity() float64 {
	energyDelta := (m.Energy - 0.5) * 2
	if energyDelta < 0 {
		energyDelta = -energyDelta
	}
	out := m.Valence
	if out < 0 {
		out = -out
	}
	if energyDelta > out {
		out = energyDelta
	}
	return out
}

// CompanionMoodEvent is one host-generated relationship event. Callers pass a
// trusted reason code and deltas; message text is never stored here.
type CompanionMoodEvent struct {
	Reason       string
	ValenceDelta float64
	EnergyDelta  float64
	At           time.Time
}

// RelationshipEvidence accumulates private-chat interaction evidence. Counts
// are throttle-friendly and never include message text.
type RelationshipEvidence struct {
	ActiveDays    int    `json:"active_days"`
	MessageCount  int    `json:"message_count"`
	NightMessages int    `json:"night_messages"`
	Thanks        int    `json:"thanks"`
	AIMentions    int    `json:"ai_mentions"`
	IntrusionHits int    `json:"intrusion_hits"`
	DailyCount    int    `json:"daily_count,omitempty"`
	LastDay       string `json:"last_day,omitempty"`
	LastEvalDay   string `json:"last_eval_day,omitempty"`
	LastEvalAt    int64  `json:"last_eval_at,omitempty"`
}

// EvidenceDelta is one bounded evidence update. Messages also updates the
// daily count and the night bucket when Night is true.
type EvidenceDelta struct {
	Messages   int
	Thanks     int
	AIMentions int
	Intrusion  int
	Night      bool
}

// RelationshipStage is the owner-confirmed stage. Missing or malformed state
// reads as acquaintance so a broken row can never unlock closer behaviour.
type RelationshipStage struct {
	Stage       string  `json:"stage"`
	Since       int64   `json:"since,omitempty"`
	Confidence  float64 `json:"confidence,omitempty"`
	ConfirmedBy string  `json:"confirmed_by,omitempty"`
}

// RelationshipStageCandidate is a system proposal. It never changes behaviour
// until the owner confirms it.
type RelationshipStageCandidate struct {
	Stage       string   `json:"stage"`
	Score       float64  `json:"score"`
	Reasons     []string `json:"reasons,omitempty"`
	EvaluatedAt int64    `json:"evaluated_at"`
	RejectedAt  int64    `json:"rejected_at,omitempty"`
}

// GetCompanionMood reads the assistant mood and applies time decay.
func (s *Store) GetCompanionMood(ctx context.Context, domainID string) (CompanionMood, error) {
	m, _, err := s.readCompanionMood(ctx, domainID)
	return m, err
}

func (s *Store) readCompanionMood(ctx context.Context, domainID string) (CompanionMood, bool, error) {
	if err := s.checkReady(); err != nil {
		return CompanionMood{}, false, err
	}
	domainID = normalizeCompanionDomain(domainID)
	var row *sql.Row
	if domainID == DomainLegacyUnassigned {
		row = s.db.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND (domain_id=? OR domain_id='')`,
			RelationshipKeyCompanionMood, domainID)
	} else {
		row = s.db.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND domain_id=?`,
			RelationshipKeyCompanionMood, domainID)
	}
	var raw string
	if err := row.Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return CompanionMood{Energy: 0.5}, false, nil
		}
		return CompanionMood{}, false, err
	}
	var m CompanionMood
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return CompanionMood{Energy: 0.5}, false, nil
	}
	if m.BaseAt <= 0 {
		m.BaseAt = s.now()
	}
	m = decayCompanionMood(m, s.nowTime(), s.effectiveHalfLifeHours())
	return m, true, nil
}

// RecordCompanionMood applies one event in a single transaction: decay the
// previous baseline, enforce per-event throttles, add the delta and write the
// new baseline. Throttled calls return nil without writing.
func (s *Store) RecordCompanionMood(ctx context.Context, domainID string, ev CompanionMoodEvent) error {
	if err := s.checkReady(); err != nil {
		return err
	}
	if strings.TrimSpace(ev.Reason) == "" {
		return fmt.Errorf("memstore: companion mood event needs a reason")
	}
	domainID = normalizeCompanionDomain(domainID)
	now := ev.At
	if now.IsZero() {
		now = s.nowTime()
	}
	nowMS := now.UnixMilli()

	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	mood, exists, err := s.readCompanionMoodTx(ctx, tx, domainID)
	if err != nil {
		return err
	}
	mood = decayCompanionMood(mood, now, s.effectiveHalfLifeHours())

	switch ev.Reason {
	case MoodReasonCold:
		if mood.LastColdAt > 0 && nowMS-mood.LastColdAt < int64(6*time.Hour/time.Millisecond) {
			return nil
		}
		mood.LastColdAt = nowMS
	case MoodReasonThanks:
		if mood.LastThanksAt > 0 && nowMS-mood.LastThanksAt < int64(6*time.Hour/time.Millisecond) {
			return nil
		}
		mood.LastThanksAt = nowMS
	case MoodReasonAbsent:
		today := now.Format("2006-01-02")
		if mood.LastSilenceDay == today {
			return nil
		}
		mood.LastSilenceDay = today
	}

	mood.Valence = clampFloat(mood.Valence+ev.ValenceDelta, -1, 1)
	mood.Energy = clampFloat(mood.Energy+ev.EnergyDelta, 0, 1)
	mood.Reason = ev.Reason
	mood.BaseAt = nowMS
	mood.LastEventDay = now.Format("2006-01-02")
	raw, err := json.Marshal(mood)
	if err != nil {
		return err
	}
	if err := s.upsertRelationshipTx(ctx, tx, domainID, RelationshipKeyCompanionMood,
		string(raw), 0.9, exists, nowMS); err != nil {
		return err
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation: "companion_mood", TargetEntryID: RelationshipKeyCompanionMood,
		Reason: "host relationship event", AffectedCount: 1, CreatedAt: nowMS,
		ReasonCode: ev.Reason,
	}); err != nil {
		return err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// GetRelationshipEvidence reads the accumulated evidence document.
func (s *Store) GetRelationshipEvidence(ctx context.Context, domainID string) (RelationshipEvidence, error) {
	if err := s.checkReady(); err != nil {
		return RelationshipEvidence{}, err
	}
	domainID = normalizeCompanionDomain(domainID)
	var row *sql.Row
	if domainID == DomainLegacyUnassigned {
		row = s.db.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND (domain_id=? OR domain_id='')`,
			RelationshipKeyEvidence, domainID)
	} else {
		row = s.db.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND domain_id=?`,
			RelationshipKeyEvidence, domainID)
	}
	var raw string
	if err := row.Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return RelationshipEvidence{}, nil
		}
		return RelationshipEvidence{}, err
	}
	var ev RelationshipEvidence
	if err := json.Unmarshal([]byte(raw), &ev); err != nil {
		return RelationshipEvidence{}, nil
	}
	return ev, nil
}

// BumpRelationshipEvidence adds one bounded delta in a single transaction.
// Callers throttle the frequency; this method only keeps day/night counters
// consistent under concurrency.
func (s *Store) BumpRelationshipEvidence(ctx context.Context, domainID string, delta EvidenceDelta, at time.Time) error {
	if err := s.checkReady(); err != nil {
		return err
	}
	if delta.Messages <= 0 && delta.Thanks <= 0 && delta.AIMentions <= 0 && delta.Intrusion <= 0 {
		return nil
	}
	if at.IsZero() {
		at = s.nowTime()
	}
	domainID = normalizeCompanionDomain(domainID)

	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	ev, exists, err := s.readEvidenceTx(ctx, tx, domainID)
	if err != nil {
		return err
	}
	today := at.Format("2006-01-02")
	if delta.Messages > 0 {
		if ev.LastDay != today {
			ev.ActiveDays++
			ev.LastDay = today
			ev.DailyCount = 0
		}
		ev.MessageCount += delta.Messages
		ev.DailyCount += delta.Messages
		if delta.Night {
			ev.NightMessages += delta.Messages
		}
	}
	ev.Thanks += delta.Thanks
	ev.AIMentions += delta.AIMentions
	ev.IntrusionHits += delta.Intrusion
	raw, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	if err := s.upsertRelationshipTx(ctx, tx, domainID, RelationshipKeyEvidence,
		string(raw), 0.9, exists, at.UnixMilli()); err != nil {
		return err
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation: "companion_evidence", TargetEntryID: RelationshipKeyEvidence,
		Reason: "private chat interaction evidence", AffectedCount: 1,
		CreatedAt: at.UnixMilli(), ReasonCode: "companion_evidence",
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// MarkRelationshipEvaluated records the daily evaluation marker so inbound
// traffic runs the depth/milestone aggregation at most once per local day.
func (s *Store) MarkRelationshipEvaluated(ctx context.Context, domainID string, at time.Time) error {
	if err := s.checkReady(); err != nil {
		return err
	}
	if at.IsZero() {
		at = s.nowTime()
	}
	domainID = normalizeCompanionDomain(domainID)

	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	ev, exists, err := s.readEvidenceTx(ctx, tx, domainID)
	if err != nil {
		return err
	}
	ev.LastEvalDay = at.Format("2006-01-02")
	ev.LastEvalAt = at.UnixMilli()
	raw, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	if err := s.upsertRelationshipTx(ctx, tx, domainID, RelationshipKeyEvidence,
		string(raw), 0.9, exists, at.UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

// GetRelationshipStage reads the owner-confirmed stage, failing closed to
// acquaintance on missing or malformed state.
func (s *Store) GetRelationshipStage(ctx context.Context, domainID string) (RelationshipStage, error) {
	if err := s.checkReady(); err != nil {
		return RelationshipStage{}, err
	}
	domainID = normalizeCompanionDomain(domainID)
	var row *sql.Row
	if domainID == DomainLegacyUnassigned {
		row = s.db.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND (domain_id=? OR domain_id='')`,
			RelationshipKeyStage, domainID)
	} else {
		row = s.db.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND domain_id=?`,
			RelationshipKeyStage, domainID)
	}
	var raw string
	if err := row.Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return RelationshipStage{Stage: StageAcquaintance}, nil
		}
		return RelationshipStage{}, err
	}
	var st RelationshipStage
	if err := json.Unmarshal([]byte(raw), &st); err != nil || !isValidStage(st.Stage) {
		return RelationshipStage{Stage: StageAcquaintance}, nil
	}
	return st, nil
}

// GetRelationshipStageCandidate returns the current proposal, including a
// rejected marker so callers can honour the cooldown.
func (s *Store) GetRelationshipStageCandidate(ctx context.Context, domainID string) (*RelationshipStageCandidate, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}
	domainID = normalizeCompanionDomain(domainID)
	var row *sql.Row
	if domainID == DomainLegacyUnassigned {
		row = s.db.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND (domain_id=? OR domain_id='')`,
			RelationshipKeyStageCandidate, domainID)
	} else {
		row = s.db.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND domain_id=?`,
			RelationshipKeyStageCandidate, domainID)
	}
	var raw string
	if err := row.Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	var cand RelationshipStageCandidate
	if err := json.Unmarshal([]byte(raw), &cand); err != nil {
		return nil, nil
	}
	return &cand, nil
}

// SaveRelationshipStageCandidate persists a system proposal. It is not a
// stage: behaviour only changes after ConfirmRelationshipStage.
func (s *Store) SaveRelationshipStageCandidate(ctx context.Context, domainID string, cand RelationshipStageCandidate, at time.Time) error {
	if err := s.checkReady(); err != nil {
		return err
	}
	if !isValidStage(cand.Stage) {
		return ErrStageActionInvalid
	}
	if at.IsZero() {
		at = s.nowTime()
	}
	cand.EvaluatedAt = at.UnixMilli()
	raw, err := json.Marshal(cand)
	if err != nil {
		return err
	}
	domainID = normalizeCompanionDomain(domainID)

	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, exists, err := s.readRelationshipTx(ctx, tx, RelationshipKeyStageCandidate, domainID)
	if err != nil {
		return err
	}
	if err := s.upsertRelationshipTx(ctx, tx, domainID, RelationshipKeyStageCandidate,
		string(raw), 0.8, exists, at.UnixMilli()); err != nil {
		return err
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation: "companion_stage_candidate", TargetEntryID: RelationshipKeyStageCandidate,
		Reason: "relationship evidence evaluation", AffectedCount: 1,
		CreatedAt: at.UnixMilli(), ReasonCode: "companion_stage_candidate",
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// ComputeRelationshipStageCandidate derives a proposal from accumulated
// evidence. It never writes and never proposes a downgrade. The caller decides
// whether to persist the candidate (daily evaluation) or just display it.
func (s *Store) ComputeRelationshipStageCandidate(ctx context.Context, domainID string, at time.Time) (*RelationshipStageCandidate, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}
	if at.IsZero() {
		at = s.nowTime()
	}
	domainID = normalizeCompanionDomain(domainID)

	current, err := s.GetRelationshipStage(ctx, domainID)
	if err != nil {
		return nil, err
	}
	if current.Stage == StageDependentRisk {
		return nil, nil
	}
	if current.Since > 0 && at.UnixMilli()-current.Since < int64(7*24*time.Hour/time.Millisecond) {
		return nil, nil
	}
	prior, err := s.GetRelationshipStageCandidate(ctx, domainID)
	if err != nil {
		return nil, err
	}
	if prior != nil && prior.RejectedAt > 0 &&
		at.UnixMilli()-prior.RejectedAt < int64(7*24*time.Hour/time.Millisecond) {
		return nil, nil
	}

	ev, err := s.GetRelationshipEvidence(ctx, domainID)
	if err != nil {
		return nil, err
	}
	depthCount, depthImportance, err := s.relationshipDepth(ctx, domainID)
	if err != nil {
		return nil, err
	}
	milestones, err := s.countMilestones(ctx, domainID)
	if err != nil {
		return nil, err
	}

	depth := float64(depthCount)/50 + depthImportance/50
	depth = clampFloat(depth, 0, 1)
	score := 30*ratio(float64(ev.ActiveDays), 21) +
		25*ratio(float64(ev.MessageCount), 200) +
		20*depth +
		15*ratio(float64(milestones), 3) +
		10*ratio(float64(ev.Thanks+ev.AIMentions), 10)

	reasons := make([]string, 0, 5)
	if ev.ActiveDays > 0 {
		reasons = append(reasons, "active_days")
	}
	if ev.MessageCount > 0 {
		reasons = append(reasons, "message_count")
	}
	if depthCount > 0 {
		reasons = append(reasons, "memory_depth")
	}
	if milestones > 0 {
		reasons = append(reasons, "milestones")
	}

	nightRatio := ev.MessageCount > 0 && ev.NightMessages*2 > ev.MessageCount
	dependent := (ev.ActiveDays >= 14 && ev.DailyCount > 60 && nightRatio) ||
		ev.IntrusionHits >= 3
	if dependent && (score >= 70 || ev.IntrusionHits >= 3) {
		return &RelationshipStageCandidate{
			Stage: StageDependentRisk, Score: score, Reasons: append(reasons, "dependency_signal"),
		}, nil
	}

	switch {
	case ev.ActiveDays >= 21 && ev.MessageCount >= 200 && milestones >= 3 && score >= 70:
		if stageRank(StageClose) <= stageRank(current.Stage) {
			return nil, nil
		}
		return &RelationshipStageCandidate{Stage: StageClose, Score: score, Reasons: reasons}, nil
	case ev.ActiveDays >= 7 && ev.MessageCount >= 60 && milestones >= 1 && score >= 35:
		if stageRank(StageFamiliar) <= stageRank(current.Stage) {
			return nil, nil
		}
		return &RelationshipStageCandidate{Stage: StageFamiliar, Score: score, Reasons: reasons}, nil
	}
	return nil, nil
}

// EvaluateRelationshipStage computes and persists one proposal. A nil return
// means no proposal (cooldown, insufficient evidence or no upgrade).
func (s *Store) EvaluateRelationshipStage(ctx context.Context, domainID string, at time.Time) (*RelationshipStageCandidate, error) {
	cand, err := s.ComputeRelationshipStageCandidate(ctx, domainID, at)
	if err != nil || cand == nil {
		return cand, err
	}
	if err := s.SaveRelationshipStageCandidate(ctx, domainID, *cand, at); err != nil {
		return nil, err
	}
	cand.EvaluatedAt = at.UnixMilli()
	return cand, nil
}

// ConfirmRelationshipStage performs one owner action in a single transaction:
// confirm the current candidate, reject it, or exit the protective stage.
func (s *Store) ConfirmRelationshipStage(ctx context.Context, domainID string, expectedEvaluatedAt int64, action, targetStage string, at time.Time) (RelationshipStage, error) {
	if err := s.checkReady(); err != nil {
		return RelationshipStage{}, err
	}
	domainID = normalizeCompanionDomain(domainID)
	if at.IsZero() {
		at = s.nowTime()
	}
	nowMS := at.UnixMilli()

	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RelationshipStage{}, err
	}
	defer func() { _ = tx.Rollback() }()

	current, err := s.readStageTx(ctx, tx, domainID)
	if err != nil {
		return RelationshipStage{}, err
	}
	cand, err := s.readCandidateTx(ctx, tx, domainID)
	if err != nil {
		return RelationshipStage{}, err
	}

	switch action {
	case StageActionConfirm:
		if cand == nil || cand.RejectedAt > 0 || cand.Stage == "" {
			return RelationshipStage{}, ErrStageActionInvalid
		}
		if expectedEvaluatedAt <= 0 || cand.EvaluatedAt != expectedEvaluatedAt {
			return RelationshipStage{}, ErrStageCandidateConflict
		}
		next := RelationshipStage{
			Stage: cand.Stage, Since: nowMS, Confidence: cand.Score, ConfirmedBy: "owner",
		}
		if err := s.writeStageTx(ctx, tx, domainID, next, nowMS); err != nil {
			return RelationshipStage{}, err
		}
		if err := s.clearKeyTx(ctx, tx, domainID, RelationshipKeyStageCandidate, nowMS); err != nil {
			return RelationshipStage{}, err
		}
		if err := s.finishCompanionTx(ctx, tx, "companion_stage_confirm", nowMS); err != nil {
			return RelationshipStage{}, err
		}
		return next, nil
	case StageActionReject:
		if cand == nil || cand.RejectedAt > 0 {
			return RelationshipStage{}, ErrStageActionInvalid
		}
		if expectedEvaluatedAt <= 0 || cand.EvaluatedAt != expectedEvaluatedAt {
			return RelationshipStage{}, ErrStageCandidateConflict
		}
		cand.RejectedAt = nowMS
		raw, err := json.Marshal(cand)
		if err != nil {
			return RelationshipStage{}, err
		}
		if err := s.upsertRelationshipTx(ctx, tx, domainID, RelationshipKeyStageCandidate,
			string(raw), 0.8, true, nowMS); err != nil {
			return RelationshipStage{}, err
		}
		if err := s.finishCompanionTx(ctx, tx, "companion_stage_reject", nowMS); err != nil {
			return RelationshipStage{}, err
		}
		return current, nil
	case StageActionExitGuard:
		if current.Stage != StageDependentRisk {
			return RelationshipStage{}, ErrStageActionInvalid
		}
		if !isValidStage(targetStage) || targetStage == StageDependentRisk {
			return RelationshipStage{}, ErrStageActionInvalid
		}
		next := RelationshipStage{Stage: targetStage, Since: nowMS, ConfirmedBy: "owner"}
		if err := s.writeStageTx(ctx, tx, domainID, next, nowMS); err != nil {
			return RelationshipStage{}, err
		}
		if err := s.clearKeyTx(ctx, tx, domainID, RelationshipKeyStageCandidate, nowMS); err != nil {
			return RelationshipStage{}, err
		}
		if err := s.finishCompanionTx(ctx, tx, "companion_stage_exit_guard", nowMS); err != nil {
			return RelationshipStage{}, err
		}
		return next, nil
	default:
		return RelationshipStage{}, ErrStageActionInvalid
	}
}

// RemoveCompanionKey deletes one derived companion key. The whitelist keeps
// owner facts (names, birthdays, anniversaries) out of reach.
func (s *Store) RemoveCompanionKey(ctx context.Context, domainID, key string, at time.Time) error {
	if !isCompanionKey(key) {
		return fmt.Errorf("memstore: %q is not a removable companion key", key)
	}
	if err := s.checkReady(); err != nil {
		return err
	}
	if at.IsZero() {
		at = s.nowTime()
	}
	domainID = normalizeCompanionDomain(domainID)
	nowMS := at.UnixMilli()

	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.clearKeyTx(ctx, tx, domainID, key, nowMS); err != nil {
		return err
	}
	return s.finishCompanionTx(ctx, tx, "companion_state_remove", nowMS)
}

// RelationshipStageGate returns the stage-specific proactive policy. Unknown
// stages fall back to acquaintance, which is the most restrictive profile.
type RelationshipStageGate struct {
	MaxDailyProactive int
	MinSilenceHours   int
	MinCooldownDays   int
	AllowNickname     bool
	AllowTeasing      bool
	AllowIntimacy     bool
}

// StageGate maps one stage to its gate values. Config values are applied by the
// caller with min/max so a stage can only tighten the owner settings.
func StageGate(stage string) RelationshipStageGate {
	switch stage {
	case StageClose:
		return RelationshipStageGate{MaxDailyProactive: 3, MinSilenceHours: 24, MinCooldownDays: 1, AllowNickname: true, AllowTeasing: true, AllowIntimacy: true}
	case StageFamiliar:
		return RelationshipStageGate{MaxDailyProactive: 2, MinSilenceHours: 72, MinCooldownDays: 3, AllowNickname: true, AllowTeasing: true}
	case StageDependentRisk:
		return RelationshipStageGate{MaxDailyProactive: 1, MinSilenceHours: 168, MinCooldownDays: 7}
	default:
		return RelationshipStageGate{MaxDailyProactive: 1, MinSilenceHours: 168, MinCooldownDays: 7}
	}
}

func (s *Store) relationshipDepth(ctx context.Context, domainID string) (int, float64, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(importance),0)
		 FROM entries WHERE domain_id=? AND status='active' AND realm='real'
		   AND audience IN ('private','') AND layer IN (?,?)`,
		domainID, LayerProfile, LayerEpisodic)
	var count int
	var importance float64
	if err := row.Scan(&count, &importance); err != nil {
		return 0, 0, err
	}
	return count, importance, nil
}

func (s *Store) countMilestones(ctx context.Context, domainID string) (int, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM entries
		 WHERE domain_id=? AND status='active' AND realm='real' AND facet=?`,
		domainID, FacetMilestone)
	var count int
	if err := row.Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *Store) readCompanionMoodTx(ctx context.Context, tx *sql.Tx, domainID string) (CompanionMood, bool, error) {
	raw, exists, err := s.readRelationshipTx(ctx, tx, RelationshipKeyCompanionMood, domainID)
	if err != nil || !exists {
		return CompanionMood{Energy: 0.5}, false, err
	}
	var m CompanionMood
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return CompanionMood{Energy: 0.5}, false, nil
	}
	if m.BaseAt <= 0 {
		m.BaseAt = s.now()
	}
	return m, true, nil
}

func (s *Store) readEvidenceTx(ctx context.Context, tx *sql.Tx, domainID string) (RelationshipEvidence, bool, error) {
	raw, exists, err := s.readRelationshipTx(ctx, tx, RelationshipKeyEvidence, domainID)
	if err != nil || !exists {
		return RelationshipEvidence{}, false, err
	}
	var ev RelationshipEvidence
	if err := json.Unmarshal([]byte(raw), &ev); err != nil {
		return RelationshipEvidence{}, false, nil
	}
	return ev, true, nil
}

func (s *Store) readStageTx(ctx context.Context, tx *sql.Tx, domainID string) (RelationshipStage, error) {
	raw, exists, err := s.readRelationshipTx(ctx, tx, RelationshipKeyStage, domainID)
	if err != nil {
		return RelationshipStage{}, err
	}
	if !exists {
		return RelationshipStage{Stage: StageAcquaintance}, nil
	}
	var st RelationshipStage
	if err := json.Unmarshal([]byte(raw), &st); err != nil || !isValidStage(st.Stage) {
		return RelationshipStage{Stage: StageAcquaintance}, nil
	}
	return st, nil
}

func (s *Store) readCandidateTx(ctx context.Context, tx *sql.Tx, domainID string) (*RelationshipStageCandidate, error) {
	raw, exists, err := s.readRelationshipTx(ctx, tx, RelationshipKeyStageCandidate, domainID)
	if err != nil || !exists {
		return nil, err
	}
	var cand RelationshipStageCandidate
	if err := json.Unmarshal([]byte(raw), &cand); err != nil {
		return nil, nil
	}
	return &cand, nil
}

func companionDomainMatches(storedDomain, reqDomain string) bool {
	storedDomain = strings.TrimSpace(storedDomain)
	reqDomain = normalizeCompanionDomain(reqDomain)
	if reqDomain == DomainLegacyUnassigned {
		return storedDomain == "" || storedDomain == DomainLegacyUnassigned
	}
	return storedDomain == reqDomain
}

func (s *Store) readRelationshipTx(ctx context.Context, tx *sql.Tx, key, domainID string) (string, bool, error) {
	domainID = normalizeCompanionDomain(domainID)
	var row *sql.Row
	if domainID == DomainLegacyUnassigned {
		row = tx.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND (domain_id=? OR domain_id='')`,
			key, domainID)
	} else {
		row = tx.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND domain_id=?`,
			key, domainID)
	}
	var value string
	if err := row.Scan(&value); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return "", false, err
	}
	return value, true, nil
}

func (s *Store) writeStageTx(ctx context.Context, tx *sql.Tx, domainID string, st RelationshipStage, nowMS int64) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	_, exists, err := s.readRelationshipTx(ctx, tx, RelationshipKeyStage, domainID)
	if err != nil {
		return err
	}
	return s.upsertRelationshipTx(ctx, tx, domainID, RelationshipKeyStage, string(raw), 0.9, exists, nowMS)
}

// upsertRelationshipTx archives the previous row and writes the new value. The
// transaction is owned by the caller; this helper never touches s.db.
func (s *Store) upsertRelationshipTx(ctx context.Context, tx *sql.Tx, domainID, key, value string, confidence float64, exists bool, nowMS int64) error {
	domainID = normalizeCompanionDomain(domainID)
	var oldValue, oldRealm, oldAudience, oldSource, oldDomain string
	var oldValidFrom, oldUpdated int64
	var oldConfidence float64
	var oldExpires sql.NullInt64
	err := tx.QueryRowContext(ctx,
		`SELECT value,valid_from,confidence,updated_at,expires_at,realm,audience,source_event_id,domain_id
		 FROM relationship_state WHERE key=?`, key).
		Scan(&oldValue, &oldValidFrom, &oldConfidence, &oldUpdated, &oldExpires,
			&oldRealm, &oldAudience, &oldSource, &oldDomain)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil {
		if !companionDomainMatches(oldDomain, domainID) {
			return fmt.Errorf("memstore: companion key %q belongs to another domain", key)
		}
		if exists {
			if _, err := tx.ExecContext(ctx,
				`INSERT OR REPLACE INTO relationship_state_history
				 (key,value,valid_from,valid_to,confidence,updated_at,domain_id,realm,audience,source_event_id)
				 VALUES(?,?,?,?,?,?,?,?,?,?)`,
				key, oldValue, oldValidFrom, nowMS, oldConfidence, oldUpdated,
				oldDomain, oldRealm, oldAudience, oldSource); err != nil {
				return err
			}
		}
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO relationship_state
		 (key,value,valid_from,valid_to,confidence,updated_at,expires_at,domain_id,realm,audience,source_event_id)
		 VALUES(?,?,?,NULL,?,?,NULL,?,'real','private','')
		 ON CONFLICT(key) DO UPDATE SET
		   value=excluded.value, valid_from=excluded.valid_from, valid_to=NULL,
		   confidence=excluded.confidence, updated_at=excluded.updated_at,
		   expires_at=NULL, domain_id=excluded.domain_id, realm=excluded.realm,
		   audience=excluded.audience, source_event_id=''`,
		key, value, nowMS, confidence, nowMS, domainID)
	return err
}

func (s *Store) clearKeyTx(ctx context.Context, tx *sql.Tx, domainID, key string, nowMS int64) error {
	domainID = normalizeCompanionDomain(domainID)
	var oldValue, oldRealm, oldAudience, oldSource, oldDomain string
	var oldValidFrom, oldUpdated int64
	var oldConfidence float64
	var oldExpires sql.NullInt64
	err := tx.QueryRowContext(ctx,
		`SELECT value,valid_from,confidence,updated_at,expires_at,realm,audience,source_event_id,domain_id
		 FROM relationship_state WHERE key=?`, key).
		Scan(&oldValue, &oldValidFrom, &oldConfidence, &oldUpdated, &oldExpires,
			&oldRealm, &oldAudience, &oldSource, &oldDomain)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if !companionDomainMatches(oldDomain, domainID) {
		return fmt.Errorf("memstore: companion key %q belongs to another domain", key)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT OR REPLACE INTO relationship_state_history
		 (key,value,valid_from,valid_to,confidence,updated_at,domain_id,realm,audience,source_event_id)
		 VALUES(?,?,?,?,?,?,?,?,?,?)`,
		key, oldValue, oldValidFrom, nowMS, oldConfidence, oldUpdated,
		oldDomain, oldRealm, oldAudience, oldSource); err != nil {
		return err
	}
	if domainID == DomainLegacyUnassigned {
		_, err = tx.ExecContext(ctx,
			`DELETE FROM relationship_state WHERE key=? AND (domain_id=? OR domain_id='')`, key, domainID)
	} else {
		_, err = tx.ExecContext(ctx,
			`DELETE FROM relationship_state WHERE key=? AND domain_id=?`, key, domainID)
	}
	return err
}

func (s *Store) finishCompanionTx(ctx context.Context, tx *sql.Tx, operation string, nowMS int64) error {
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation: operation, TargetEntryID: "companion_state",
		Reason: "owner companion state action", AffectedCount: 1,
		CreatedAt: nowMS, ReasonCode: operation,
	}); err != nil {
		return err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func decayCompanionMood(m CompanionMood, now time.Time, halfLifeHours int) CompanionMood {
	if halfLifeHours < 1 || halfLifeHours > 72 {
		halfLifeHours = 12
	}
	if m.BaseAt <= 0 {
		m.BaseAt = now.UnixMilli()
		m.Energy = 0.5
		return m
	}
	elapsed := now.Sub(time.UnixMilli(m.BaseAt))
	if elapsed <= 0 {
		return m
	}
	factor := math.Pow(0.5, elapsed.Hours()/float64(halfLifeHours))
	m.Valence = clampFloat(m.Valence*factor, -1, 1)
	m.Energy = clampFloat(0.5+(m.Energy-0.5)*factor, 0, 1)
	return m
}

func (s *Store) effectiveHalfLifeHours() int {
	return normalizeHalfLifeHours(int(s.companionMoodHalfLife.Load()))
}

func (s *Store) nowTime() time.Time { return time.UnixMilli(s.now()) }

func normalizeCompanionDomain(domainID string) string {
	domainID = strings.TrimSpace(domainID)
	if domainID == "" {
		return DomainLegacyUnassigned
	}
	return domainID
}

func isCompanionKey(key string) bool {
	switch key {
	case RelationshipKeyCompanionMood, RelationshipKeyEvidence,
		RelationshipKeyStage, RelationshipKeyStageCandidate:
		return true
	}
	return false
}

func isValidStage(stage string) bool {
	switch stage {
	case StageAcquaintance, StageFamiliar, StageClose, StageDependentRisk:
		return true
	}
	return false
}

// IsMilestoneKind reports whether kind belongs to the controlled milestone
// vocabulary. Model output outside this list is dropped.
func IsMilestoneKind(kind string) bool {
	switch strings.TrimSpace(kind) {
	case "first_meet", "first_deep_talk", "first_help",
		"first_conflict_repair", "anniversary", MilestoneKindManual:
		return true
	}
	return false
}

func stageRank(stage string) int {
	switch stage {
	case StageFamiliar:
		return 1
	case StageClose:
		return 2
	case StageDependentRisk:
		return 3
	}
	return 0
}

func ratio(value, denom float64) float64 {
	if denom <= 0 {
		return 0
	}
	out := value / denom
	if out > 1 {
		return 1
	}
	return out
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// renderCompanionMoodLine is the only mood text sent to the model. It never
// includes the event reason, so absence or conflict cannot become a guilt
// prompt.
func renderCompanionMoodLine(m CompanionMood) string {
	if m.Intensity() < 0.1 {
		return "平静。语气自然。"
	}
	switch {
	case m.Valence >= 0.3 && m.Energy >= 0.6:
		return "轻快。语气可以更活泼，但不要过度热情。"
	case m.Valence >= 0.2:
		return "温和。语气自然、耐心。"
	case m.Valence <= -0.2 && m.Energy < 0.4:
		return "安静、低落。回复更短更轻，不追问；不要提及此状态，也不要因此索取回应。"
	case m.Valence <= -0.3:
		return "有点在意、不安。不要用指责或试探语气；不要提及此状态，也不要因此索取回应。"
	default:
		return "平静。语气自然。"
	}
}

// stageLabel is the user-facing stage name. dependent_risk is deliberately
// described as a protective mode, never as a closer relationship.
func stageLabel(stage string) string {
	switch stage {
	case StageFamiliar:
		return "熟悉"
	case StageClose:
		return "亲密"
	case StageDependentRisk:
		return "保护模式"
	default:
		return "初识"
	}
}

// stageHint renders the behaviour gate for one stage. Boundaries always win.
func stageHint(stage string) string {
	switch stage {
	case StageFamiliar:
		return "可以轻松调侃和使用昵称（以 user_name 为准），可提共同经历；不主动推进私密话题。"
	case StageClose:
		return "可以自然关心和讨论更私密的话题，但边界规则优先；不使用占有性话术。"
	case StageDependentRisk:
		return "降低主动联系，不使用独占或排他话术，鼓励用户维持现实支持关系，不推进亲密话题。"
	default:
		return "保持礼貌距离，不使用亲昵称呼，不开暧昧玩笑，不主动提私密话题。"
	}
}

func milestoneKindLabel(kind string) string {
	switch kind {
	case "first_meet":
		return "第一次见面"
	case "first_deep_talk":
		return "第一次深夜长谈"
	case "first_help":
		return "第一次求助"
	case "first_conflict_repair":
		return "第一次和好"
	case "anniversary":
		return "纪念日"
	default:
		return "共同经历"
	}
}
