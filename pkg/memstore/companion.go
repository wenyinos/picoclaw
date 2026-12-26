package memstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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
	storedKey := encodeRelationshipKey(domainID, RelationshipKeyCompanionMood)
	var row *sql.Row
	if domainID == DomainLegacyUnassigned {
		row = s.db.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND (domain_id=? OR domain_id='')`,
			storedKey, domainID)
	} else {
		row = s.db.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND domain_id=?`,
			storedKey, domainID)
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
		Operation: "companion_mood", TargetEntryID: encodeRelationshipKey(domainID, RelationshipKeyCompanionMood),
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
	storedKey := encodeRelationshipKey(domainID, RelationshipKeyEvidence)
	var row *sql.Row
	if domainID == DomainLegacyUnassigned {
		row = s.db.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND (domain_id=? OR domain_id='')`,
			storedKey, domainID)
	} else {
		row = s.db.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND domain_id=?`,
			storedKey, domainID)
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
func (s *Store) BumpRelationshipEvidence(
	ctx context.Context,
	domainID string,
	delta EvidenceDelta,
	at time.Time,
) error {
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
		Operation: "companion_evidence", TargetEntryID: encodeRelationshipKey(domainID, RelationshipKeyEvidence),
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
	storedKey := encodeRelationshipKey(domainID, RelationshipKeyStage)
	var row *sql.Row
	if domainID == DomainLegacyUnassigned {
		row = s.db.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND (domain_id=? OR domain_id='')`,
			storedKey, domainID)
	} else {
		row = s.db.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND domain_id=?`,
			storedKey, domainID)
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
func (s *Store) GetRelationshipStageCandidate(
	ctx context.Context,
	domainID string,
) (*RelationshipStageCandidate, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}
	domainID = normalizeCompanionDomain(domainID)
	storedKey := encodeRelationshipKey(domainID, RelationshipKeyStageCandidate)
	var row *sql.Row
	if domainID == DomainLegacyUnassigned {
		row = s.db.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND (domain_id=? OR domain_id='')`,
			storedKey, domainID)
	} else {
		row = s.db.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND domain_id=?`,
			storedKey, domainID)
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
func (s *Store) SaveRelationshipStageCandidate(
	ctx context.Context,
	domainID string,
	cand RelationshipStageCandidate,
	at time.Time,
) error {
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
		Operation:     "companion_stage_candidate",
		TargetEntryID: encodeRelationshipKey(domainID, RelationshipKeyStageCandidate),
		Reason:        "relationship evidence evaluation", AffectedCount: 1,
		CreatedAt: at.UnixMilli(), ReasonCode: "companion_stage_candidate",
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// ComputeRelationshipStageCandidate derives a proposal from accumulated
// evidence. It never writes and never proposes a downgrade. The caller decides
// whether to persist the candidate (daily evaluation) or just display it.
func (s *Store) ComputeRelationshipStageCandidate(
	ctx context.Context,
	domainID string,
	at time.Time,
) (*RelationshipStageCandidate, error) {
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
func (s *Store) EvaluateRelationshipStage(
	ctx context.Context,
	domainID string,
	at time.Time,
) (*RelationshipStageCandidate, error) {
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
