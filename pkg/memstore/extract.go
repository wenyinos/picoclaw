package memstore

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	datePattern   = regexp.MustCompile(`(20\d{2})[年\-/](\d{1,2})[月\-/](\d{1,2})日?`)
	weekPattern   = regexp.MustCompile(`(一周|一个星期|7天|七天)`)
	dayPattern    = regexp.MustCompile(`(一天|1天|当天)`)
	nicknamePat   = regexp.MustCompile(`(?:以后|今后)?(?:请)?叫我\s*[「"']?([^，。,.;；\s]{1,12})`)
	aiNicknamePat = regexp.MustCompile(`(?:以后|今后)?(?:我)?叫你\s*[「"']?([^，。,.;；\s]{1,12})`)
	preferencePat = regexp.MustCompile(`(?:我|本人)(喜欢|不喜欢|偏好|讨厌|爱吃|不吃|对[^，。]{1,12}过敏)`)

	// imperativeRemember is anchored at the start of the sentence. The old
	// substring check fired on mid-sentence dialogue ("记住，我所有的反抗…"),
	// which is how a line of role-play became a real profile fact.
	imperativeRemember = regexp.MustCompile(`^(?:请|帮我|麻烦|记得|你)?\s*(?:记住|记一下|记下|别忘了)`)

	quoteSpanPattern = regexp.MustCompile(`["“”「」『』][^"“”「」『』]{2,}["“”「」『』]`)
	titleSpanPattern = regexp.MustCompile(`【[^】]{2,}】`)

	moodPattern = regexp.MustCompile(`^(?:今天)?(?:好累|累了|抱抱|想你了|困了|难过|开心)[。！!？?~～\s]*$`)
)

// isRoleplayLike reports whether a message looks like dialogue or a setting
// document rather than a user instruction. It requires both a quote/title span
// and a meaningful share of the text, so a long genuine preference that
// happens to contain quotes is not discarded.
func isRoleplayLike(text string) bool {
	if imperativeRemember.MatchString(text) {
		return false
	}
	total := utf8.RuneCountInString(text)
	if total == 0 {
		return false
	}
	if titleSpanPattern.MatchString(text) && total > 120 {
		return true
	}
	if m := quoteSpanPattern.FindString(text); m != "" {
		if float64(utf8.RuneCountInString(m))/float64(total) > 0.35 {
			return true
		}
	}
	return false
}

// ExtractTurn applies conservative rule-based extraction to one completed turn
// using the current time as the evidence anchor.
func (s *Store) ExtractTurn(
	ctx context.Context,
	userText, assistantText, sessionKey string,
	reviewRequired bool,
) ([]AddResult, error) {
	return s.ExtractTurnAt(ctx, userText, assistantText, sessionKey, time.Now(), reviewRequired)
}

// ExtractTurnAt applies conservative rule-based extraction to one completed
// turn. It only creates memories for explicit user statements, so ordinary chat
// does not pollute the store. Assistant replies are not inspected: words such
// as "设定" or "剧情" appear in normal assistant prose and must not create
// memories by themselves.
//
// Branch order is fixed: mood → role-play guard → imperative remember →
// names → preferences → birthdays → dated events. Reordering changes results
// (for example, running names first would capture "叫我" inside dialogue).
type ExtractSource struct {
	EventID        string
	OriginRevision int64
	Backend        string
	Locator        string
	SessionKey     string
	MessageID      string
	Role           string
	EventAt        int64
	DomainID       string
}

// ExtractTurnWithSource records the host-derived origin event before running
// conservative extraction. A failure to record the source fails closed instead
// of writing a fact with unverifiable provenance.
func (s *Store) ExtractTurnWithSource(
	ctx context.Context,
	source ExtractSource,
	userText, assistantText string,
	turnAt time.Time,
	reviewRequired bool,
) ([]AddResult, error) {
	if err := s.normalizeExtractSource(ctx, &source, turnAt); err != nil {
		return nil, err
	}
	if err := s.RecordOriginEvent(ctx, OriginEvent{
		EventID: source.EventID, OriginRevision: source.OriginRevision,
		SourceBackend: source.Backend, SourceLocator: source.Locator,
		SessionKey: source.SessionKey, MessageID: source.MessageID, Role: source.Role,
		Available: true, EventAt: source.EventAt, DomainID: source.DomainID,
	}); err != nil {
		return nil, err
	}
	return s.extractTurnWithSource(ctx, source, userText, assistantText, turnAt, reviewRequired)
}

func (s *Store) ExtractTurnAt(
	ctx context.Context,
	userText, assistantText, sessionKey string,
	turnAt time.Time,
	reviewRequired bool,
) ([]AddResult, error) {
	// Compatibility path for maintenance/tests. Production auto-extraction uses
	// ExtractTurnWithSource so every source has a stable host-generated origin.
	return s.extractTurnWithSource(ctx, ExtractSource{SessionKey: sessionKey}, userText, assistantText, turnAt, reviewRequired)
}

// IsMoodOnlyText reports whether a message is a bare emotional one-liner that
// must only update the relationship mood state, never become a memory entry.
// LLM extraction callers apply this guard before calling the model so the
// rule-based behaviour stays identical in both paths.
func IsMoodOnlyText(text string) bool {
	return moodPattern.MatchString(strings.TrimSpace(text))
}

// IsRoleplayLikeText reports whether the message looks like dialogue or a
// setting document. The rule guard runs before LLM extraction as a cheap,
// already-proven line of defence against role-play pollution (0.4.1).
func IsRoleplayLikeText(text string) bool {
	return isRoleplayLike(text)
}

// LLMCandidate is one structured fact proposed by the extraction model.
// Model output is untrusted: callers must pass it through
// ExtractLLMTurnWithSource, which whitelists and clamps every field.
type LLMCandidate struct {
	Text       string
	Subject    string
	Predicate  string
	Facet      string
	Layer      string
	Importance float64
	Confidence float64
	// MilestoneKind is an optional controlled milestone type. When set, the
	// candidate is forced to episodic + pending and never becomes active
	// without owner review.
	MilestoneKind      string
	MilestoneAt        *int64
	EventAtISO         string
	EventStartISO      string
	EventEndISO        string
	EventTimePrecision string
	EventTimezone      string
}

// ExtractLLMTurnWithSource records the host-derived origin event and writes
// model-proposed candidates through the same governance path as rule
// extraction. Candidates with a non-whitelisted layer are dropped; numeric
// values are clamped to [0,1]; ForceStatus only ever becomes pending when
// review is required, so the model can never self-approve.
func (s *Store) ExtractLLMTurnWithSource(
	ctx context.Context,
	source ExtractSource,
	userText string,
	candidates []LLMCandidate,
	modelID, promptVersion string,
	turnAt time.Time,
	reviewRequired bool,
) ([]AddResult, error) {
	text := strings.TrimSpace(userText)
	if s == nil || text == "" {
		return nil, nil
	}
	if turnAt.IsZero() {
		turnAt = time.Now()
	}
	if err := s.normalizeExtractSource(ctx, &source, turnAt); err != nil {
		return nil, err
	}
	if err := s.RecordOriginEvent(ctx, OriginEvent{
		EventID: source.EventID, OriginRevision: source.OriginRevision,
		SourceBackend: source.Backend, SourceLocator: source.Locator,
		SessionKey: source.SessionKey, MessageID: source.MessageID, Role: source.Role,
		Available: true, EventAt: source.EventAt, DomainID: source.DomainID,
	}); err != nil {
		return nil, err
	}
	results := []AddResult{}
	add := s.newExtractionAdder(ctx, source, text, &results, SourceLLMInferred, reviewRequired)
	for _, candidate := range candidates {
		in, ok := normalizeLLMCandidateAt(candidate, modelID, promptVersion, text, turnAt)
		if !ok {
			continue
		}
		// Model output is untrusted data: when review is required, every
		// candidate waits for the owner instead of entering active memory.
		if reviewRequired {
			in.ForceStatus = StatusPending
		}
		add(in)
	}
	return results, nil
}

// normalizeLLMCandidate validates one model-proposed candidate without a
// reference timestamp. Kept for callers/tests that do not pass turn context.
func normalizeLLMCandidate(c LLMCandidate, modelID, promptVersion string) (AddInput, bool) {
	return normalizeLLMCandidateAt(c, modelID, promptVersion, "", time.Time{})
}

// normalizeLLMCandidateAt validates one model-proposed candidate. Layer is
// restricted to profile/episodic: persona, relationship, boundary and
// procedural writes stay owner-only. Importance and confidence are clamped so
// a model cannot claim certainty or criticality beyond the schema range.
// Optional ISO event times are deterministically parsed via ParseEventTimeISO;
// invalid time fields are safely dropped instead of rejecting the candidate.
// When no time was parsed for an episodic candidate, ParseRelativeTime is used
// as a deterministic fallback.
func normalizeLLMCandidateAt(
	c LLMCandidate,
	modelID, promptVersion, userText string,
	turnAt time.Time,
) (AddInput, bool) {
	text := strings.TrimSpace(c.Text)
	if text == "" {
		return AddInput{}, false
	}
	layer := strings.TrimSpace(c.Layer)
	kind := strings.TrimSpace(c.MilestoneKind)
	if kind != "" && !IsMilestoneKind(kind) {
		kind = ""
	}
	if kind != "" {
		layer = LayerEpisodic
	}
	switch layer {
	case "":
		layer = LayerProfile
	case LayerProfile, LayerEpisodic:
	default:
		return AddInput{}, false
	}
	in := AddInput{
		Text:          text,
		Subject:       strings.TrimSpace(c.Subject),
		Predicate:     strings.TrimSpace(c.Predicate),
		Facet:         strings.TrimSpace(c.Facet),
		Layer:         layer,
		Importance:    clampUnit(c.Importance),
		Confidence:    clampUnit(c.Confidence),
		ModelID:       modelID,
		PromptVersion: promptVersion,
	}
	applyCandidateEventTime(&in, c, userText, turnAt)
	if kind != "" {
		in.Layer = LayerEpisodic
		in.Facet = FacetMilestone
		in.Predicate = "事件·第一次"
		in.ForceStatus = StatusPending
		if in.Attributes == nil {
			in.Attributes = map[string]any{}
		}
		in.Attributes["milestone_kind"] = kind
		if c.MilestoneAt != nil && *c.MilestoneAt > 0 {
			in.EventAt = c.MilestoneAt
		}
		if in.Importance < 0.9 {
			in.Importance = 0.9
		}
	}
	return in, true
}

func applyCandidateEventTime(in *AddInput, c LLMCandidate, userText string, turnAt time.Time) {
	loc := time.UTC
	if !turnAt.IsZero() && turnAt.Location() != nil {
		loc = turnAt.Location()
	}
	if tz := strings.TrimSpace(c.EventTimezone); tz != "" {
		if loaded, err := time.LoadLocation(tz); err == nil {
			in.EventTimezone = tz
			loc = loaded
		}
	}

	var inferredPrecision string
	if raw := strings.TrimSpace(c.EventAtISO); raw != "" {
		if msVal, prec, err := ParseEventTimeISO(raw, in.EventTimezone); err == nil &&
			msVal >= minValidEventTimeMs && msVal <= maxValidEventTimeMs {
			v := msVal
			in.EventAt = &v
			inferredPrecision = prec
		}
	}
	if raw := strings.TrimSpace(c.EventStartISO); raw != "" {
		if msVal, _, err := ParseEventTimeISO(raw, in.EventTimezone); err == nil &&
			msVal >= minValidEventTimeMs && msVal <= maxValidEventTimeMs {
			v := msVal
			in.EventStart = &v
		}
	}
	if raw := strings.TrimSpace(c.EventEndISO); raw != "" {
		if msVal, _, err := ParseEventTimeISO(raw, in.EventTimezone); err == nil &&
			msVal >= minValidEventTimeMs && msVal <= maxValidEventTimeMs {
			v := msVal
			in.EventEnd = &v
		}
	}
	if in.EventStart != nil && in.EventEnd != nil && *in.EventStart > *in.EventEnd {
		in.EventStart = nil
		in.EventEnd = nil
	}
	if inferredPrecision == "" && (in.EventStart != nil || in.EventEnd != nil) {
		inferredPrecision = PrecisionRange
	}

	if prec := strings.TrimSpace(c.EventTimePrecision); prec != "" && isValidEventTimePrecision(prec) {
		in.EventTimePrecision = prec
	} else if inferredPrecision != "" {
		in.EventTimePrecision = inferredPrecision
	}

	// Approximate/narrative precision must not store a fabricated single EventAt.
	if (in.EventTimePrecision == PrecisionApproximate || in.EventTimePrecision == PrecisionNarrative) &&
		in.EventAt != nil && in.EventStart == nil && in.EventEnd == nil {
		in.EventAt = nil
		if strings.TrimSpace(c.EventTimePrecision) == "" {
			in.EventTimePrecision = ""
		}
	}

	// Fallback to deterministic relative-time parsing for episodic memories.
	if in.EventAt == nil && in.EventStart == nil && in.EventEnd == nil &&
		in.Layer == LayerEpisodic && !turnAt.IsZero() {
		var hint *TemporalHint
		if strings.TrimSpace(userText) != "" {
			hint = ParseRelativeTime(userText, turnAt, loc)
		}
		if hint == nil {
			hint = ParseRelativeTime(in.Text, turnAt, loc)
		}
		if hint != nil {
			if hint.EventAt != nil {
				v := *hint.EventAt
				in.EventAt = &v
			}
			if hint.ValidFrom != nil {
				v := *hint.ValidFrom
				in.ValidFrom = &v
			}
			if hint.ValidTo != nil {
				v := *hint.ValidTo
				in.ValidTo = &v
			}
			if in.EventTimePrecision == "" && isValidEventTimePrecision(hint.Precision) {
				in.EventTimePrecision = hint.Precision
			}
		}
	}
}

func clampUnit(v float64) float64 {
	switch {
	case v < 0:
		return 0
	case v > 1:
		return 1
	default:
		return v
	}
}

// normalizeExtractSource applies the same fail-closed defaults as
// ExtractTurnWithSource so both extraction paths record identical provenance.
func (s *Store) normalizeExtractSource(ctx context.Context, source *ExtractSource, turnAt time.Time) error {
	if err := s.RequireOperational(ctx); err != nil {
		return err
	}
	if strings.TrimSpace(source.EventID) == "" {
		return fmt.Errorf("memstore: extraction source needs an origin event")
	}
	if strings.TrimSpace(source.SessionKey) == "" {
		return fmt.Errorf("memstore: extraction source needs a session key")
	}
	if source.OriginRevision <= 0 {
		source.OriginRevision = 1
	}
	if source.Backend == "" {
		source.Backend = "jsonl"
	}
	if source.Role == "" {
		source.Role = "user"
	}
	if source.EventAt <= 0 {
		source.EventAt = turnAt.UnixMilli()
	}
	if source.DomainID == "" {
		source.DomainID = DomainLegacyUnassigned
	}
	return nil
}

// newExtractionAdder returns the governance-preserving add closure shared by
// rule extraction and LLM candidate writes: private audience, evidenced text,
// origin event, defaults and review status are applied identically.
func (s *Store) newExtractionAdder(
	ctx context.Context,
	source ExtractSource,
	evidenceText string,
	results *[]AddResult,
	defaultSourceType string,
	reviewRequired bool,
) func(AddInput) *AddResult {
	return func(in AddInput) *AddResult {
		if in.SourceType == "" {
			in.SourceType = defaultSourceType
		}
		// The host-routed domain rides on the source; rule and LLM candidates
		// both inherit it instead of silently falling back to legacy.
		if in.DomainID == "" {
			in.DomainID = source.DomainID
		}
		in.SessionKey = source.SessionKey
		in.OriginEventID = source.EventID
		in.OriginRevision = source.OriginRevision
		if source.MessageID != "" {
			in.SourceID = source.MessageID
		}
		in.EvidenceRootType = "jsonl.content"
		in.Audience = "private"
		if in.Confidence == 0 {
			in.Confidence = 0.8
		}
		if in.EvidenceText == "" {
			in.EvidenceText = evidenceText
		}
		if in.Realm == "" {
			in.Realm = RealmReal
		}
		if in.Layer == "" {
			in.Layer = LayerProfile
		}
		if in.Importance == 0 {
			in.Importance = 0.7
		}
		if in.Realm == RealmUnknown && reviewRequired {
			in.ForceStatus = StatusPending
		}
		if r, err := s.Add(ctx, in); err == nil && r != nil {
			*results = append(*results, *r)
			return r
		}
		return nil
	}
}

func (s *Store) extractTurnWithSource(
	ctx context.Context,
	source ExtractSource,
	userText, assistantText string,
	turnAt time.Time,
	reviewRequired bool,
) ([]AddResult, error) {
	text := strings.TrimSpace(userText)
	if text == "" || s == nil {
		return nil, nil
	}
	if turnAt.IsZero() {
		turnAt = time.Now()
	}
	results := []AddResult{}
	add := s.newExtractionAdder(ctx, source, text, &results, SourceInferred, reviewRequired)

	// 1. Emotional one-liners only update relationship state with a 24h TTL.
	if moodPattern.MatchString(text) {
		expires := turnAt.Add(24 * time.Hour).UnixMilli()
		_ = s.SetRelationshipWithTTL(ctx, "current_mood", text, 0.9, &expires)
		return results, nil
	}

	// 2. Role-play and setting documents never enter real/profile.
	if isRoleplayLike(text) {
		return results, nil
	}

	// 2b. Explicit first/shared experiences become owner-review milestones.
	// Rules only create a pending proposal; they never make it active.
	if s.narrativeEnabled.Load() && isExplicitMilestoneText(text) {
		add(AddInput{
			Text: text, Layer: LayerEpisodic, Facet: FacetMilestone,
			Predicate: "事件·第一次", Importance: 0.9, Confidence: 0.7,
			SourceType: SourceExplicit, ForceStatus: StatusPending,
			Attributes: map[string]any{"milestone_kind": MilestoneKindManual},
		})
	}

	// 3. Explicit "remember this".
	if imperativeRemember.MatchString(text) {
		add(AddInput{
			Text: text, Layer: LayerProfile, Predicate: "用户画像", Facet: "明确要求记住",
			Importance: 0.9, Confidence: 0.75, SourceType: SourceInferred, EvidenceText: text,
		})
		return results, nil
	}

	// 4. Preferred names. Dialogue such as 「你叫我什么？」 must not be read as
	// an instruction, so matches inside quotes or interrogatives are skipped.
	if idx := nicknamePat.FindStringSubmatchIndex(text); len(idx) == 4 {
		name := strings.TrimSpace(text[idx[2]:idx[3]])
		if validNickname(name) && !insideQuote(text, idx[0]) {
			r := add(AddInput{Text: "用户希望被称为「" + name + "」", Subject: "user", Predicate: "nickname",
				Facet: "称呼", Value: name, Importance: 0.95, SourceType: SourceExplicit})
			if r != nil && r.Entry != nil {
				_ = s.SetRelationshipFull(ctx, RelationshipUpdate{
					Key: "user_name", Value: name, Confidence: 0.9,
					SourceEventID: "entry:" + r.Entry.ID,
				})
			}
		}
	}
	if idx := aiNicknamePat.FindStringSubmatchIndex(text); len(idx) == 4 {
		name := strings.TrimSpace(text[idx[2]:idx[3]])
		if validNickname(name) && !insideQuote(text, idx[0]) {
			r := add(AddInput{Text: "用户希望 AI 被称为「" + name + "」", Subject: "ai", Predicate: "nickname",
				Facet: "称呼", Value: name, Importance: 0.95, SourceType: SourceExplicit})
			if r != nil && r.Entry != nil {
				_ = s.SetRelationshipFull(ctx, RelationshipUpdate{
					Key: "ai_name", Value: name, Confidence: 0.9,
					SourceEventID: "entry:" + r.Entry.ID,
				})
			}
		}
	}

	// 5. Preferences and allergies.
	if preferencePat.MatchString(text) {
		add(AddInput{Text: text, Layer: LayerProfile, Predicate: "偏好", Facet: "日常偏好",
			Importance: 0.9, SourceType: SourceExplicit})
	}

	// 6. Birthdays / anniversaries.
	if strings.Contains(text, "生日是") || strings.Contains(text, "纪念日是") {
		key := "birthday"
		if strings.Contains(text, "纪念日") {
			key = "anniversary"
		}
		r := add(AddInput{Text: text, Layer: LayerRelationship, Predicate: key, Facet: "日期",
			Importance: 0.9, SourceType: SourceExplicit})
		if r != nil && r.Entry != nil {
			_ = s.SetRelationshipFull(ctx, RelationshipUpdate{
				Key: key, Value: text, Confidence: 0.9,
				SourceEventID: "entry:" + r.Entry.ID,
			})
		}
	}

	// 7. Dated events with a short duration.
	if m := datePattern.FindStringSubmatch(text); len(m) == 4 {
		if !hasEventKeyword(text) {
			return results, nil
		}
		year, month, day := atoi(m[1]), atoi(m[2]), atoi(m[3])
		eventAt := time.Date(year, time.Month(month), day, 0, 0, 0, 0, turnAt.Location())
		addEvent(add, text, eventAt, PrecisionDate, turnAt)
		return results, nil
	}
	if hint := ParseRelativeTime(text, turnAt, turnAt.Location()); hint != nil && hint.EventAt != nil {
		if hasEventKeyword(text) {
			addEvent(add, text, time.UnixMilli(*hint.EventAt), hint.Precision, turnAt)
		}
	}

	return results, nil
}

func validNickname(name string) bool {
	if name == "" {
		return false
	}
	for _, bad := range []string{"什么", "谁", "啥", "哪", "怎么", "吗"} {
		if strings.Contains(name, bad) {
			return false
		}
	}
	return true
}

func insideQuote(text string, pos int) bool {
	for _, span := range quoteSpanPattern.FindAllStringIndex(text, -1) {
		if pos >= span[0] && pos < span[1] {
			return true
		}
	}
	return false
}

func hasEventKeyword(text string) bool {
	for _, word := range []string{"出差", "旅行", "会议", "考试", "生日", "约会", "见面", "搬家", "手术", "面试"} {
		if strings.Contains(text, word) {
			return true
		}
	}
	return false
}

func addEvent(add func(AddInput) *AddResult, text string, eventAt time.Time, precision string, turnAt time.Time) {
	var expires *int64
	switch {
	case weekPattern.MatchString(text):
		v := eventAt.AddDate(0, 0, 7).UnixMilli()
		expires = &v
	case dayPattern.MatchString(text):
		v := eventAt.AddDate(0, 0, 1).UnixMilli()
		expires = &v
	}
	ev := eventAt.UnixMilli()
	add(AddInput{
		Text: text, Layer: LayerEpisodic, Predicate: "时间线", Facet: "事件安排",
		Importance: 0.6, EventAt: &ev, ExpiresAt: expires, EmotionalWeight: 0.3,
		EventTimePrecision: precision, EventTimeSource: "user_stated",
	})
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

var milestoneEventWords = []string{
	"见面", "一起", "深夜", "聊天", "求助", "吵架", "和好", "约会", "旅行",
}

// isExplicitMilestoneText is deliberately narrow: only an explicit "第一次"
// plus a shared-experience word creates a pending milestone proposal.
func isExplicitMilestoneText(text string) bool {
	if !strings.Contains(text, "第一次") {
		return false
	}
	for _, word := range milestoneEventWords {
		if strings.Contains(text, word) {
			return true
		}
	}
	return false
}
