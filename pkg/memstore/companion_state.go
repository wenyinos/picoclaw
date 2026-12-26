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

// ConfirmRelationshipStage performs one owner action in a single transaction:
// confirm the current candidate, reject it, or exit the protective stage.
func (s *Store) ConfirmRelationshipStage(
	ctx context.Context,
	domainID string,
	expectedEvaluatedAt int64,
	action, targetStage string,
	at time.Time,
) (RelationshipStage, error) {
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
		return RelationshipStageGate{
			MaxDailyProactive: 3,
			MinSilenceHours:   24,
			MinCooldownDays:   1,
			AllowNickname:     true,
			AllowTeasing:      true,
			AllowIntimacy:     true,
		}
	case StageFamiliar:
		return RelationshipStageGate{
			MaxDailyProactive: 2,
			MinSilenceHours:   72,
			MinCooldownDays:   3,
			AllowNickname:     true,
			AllowTeasing:      true,
		}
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
		return CompanionMood{Energy: 0.5}, false, nil //nolint:nilerr // Corrupt persisted state falls back to defaults.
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
		return RelationshipEvidence{}, false, nil //nolint:nilerr // Corrupt persisted state falls back to defaults.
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
		return RelationshipStage{ //nolint:nilerr // Corrupt persisted state falls back to defaults.
			Stage: StageAcquaintance,
		}, nil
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
		return nil, nil //nolint:nilerr // Corrupt persisted state falls back to defaults.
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
	storedKey := encodeRelationshipKey(domainID, key)
	var row *sql.Row
	if domainID == DomainLegacyUnassigned {
		row = tx.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND (domain_id=? OR domain_id='')`,
			storedKey, domainID)
	} else {
		row = tx.QueryRowContext(ctx,
			`SELECT value FROM relationship_state WHERE key=? AND domain_id=?`,
			storedKey, domainID)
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

func (s *Store) writeStageTx(
	ctx context.Context,
	tx *sql.Tx,
	domainID string,
	st RelationshipStage,
	nowMS int64,
) error {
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
func (s *Store) upsertRelationshipTx(
	ctx context.Context,
	tx *sql.Tx,
	domainID, key, value string,
	confidence float64,
	exists bool,
	nowMS int64,
) error {
	domainID = normalizeCompanionDomain(domainID)
	storedKey := encodeRelationshipKey(domainID, key)
	var oldValue, oldRealm, oldAudience, oldSource, oldDomain string
	var oldValidFrom, oldUpdated int64
	var oldConfidence float64
	var oldExpires sql.NullInt64
	err := tx.QueryRowContext(ctx,
		`SELECT value,valid_from,confidence,updated_at,expires_at,realm,audience,source_event_id,domain_id
		 FROM relationship_state WHERE key=?`, storedKey).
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
				storedKey, oldValue, oldValidFrom, nowMS, oldConfidence, oldUpdated,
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
		storedKey, value, nowMS, confidence, nowMS, domainID)
	return err
}

func (s *Store) clearKeyTx(ctx context.Context, tx *sql.Tx, domainID, key string, nowMS int64) error {
	domainID = normalizeCompanionDomain(domainID)
	storedKey := encodeRelationshipKey(domainID, key)
	var oldValue, oldRealm, oldAudience, oldSource, oldDomain string
	var oldValidFrom, oldUpdated int64
	var oldConfidence float64
	var oldExpires sql.NullInt64
	err := tx.QueryRowContext(ctx,
		`SELECT value,valid_from,confidence,updated_at,expires_at,realm,audience,source_event_id,domain_id
		 FROM relationship_state WHERE key=?`, storedKey).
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
		storedKey, oldValue, oldValidFrom, nowMS, oldConfidence, oldUpdated,
		oldDomain, oldRealm, oldAudience, oldSource); err != nil {
		return err
	}
	if domainID == DomainLegacyUnassigned {
		_, err = tx.ExecContext(ctx,
			`DELETE FROM relationship_state WHERE key=? AND (domain_id=? OR domain_id='')`, storedKey, domainID)
	} else {
		_, err = tx.ExecContext(ctx,
			`DELETE FROM relationship_state WHERE key=? AND domain_id=?`, storedKey, domainID)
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

// stageHint renders the behavior gate for one stage. Boundaries always win.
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
