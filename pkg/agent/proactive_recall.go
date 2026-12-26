// PicoClaw - Ultra-lightweight personal AI agent

package agent

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/heartbeat"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/memstore"
)

// ProactiveRecallProvider returns a heartbeat proactive provider that
// evaluates the opt-in triggers in priority order:
//
//  1. a confirmed commitment whose due date passed;
//  2. an upcoming birthday or anniversary within the advance window;
//  3. a scheduled recall candidate (scheduled_at <= now);
//  4. a mood check noted by LLM extraction;
//  5. the silence greeting.
//
// At most one candidate is injected per heartbeat, and a per-day cap plus a
// per-topic cooldown apply across all triggers. Every decision is recorded in
// memory_recalls so restarts cannot double-send.
func (al *AgentLoop) ProactiveRecallProvider() heartbeat.ProactiveProvider {
	return func(ctx context.Context) (string, func(heartbeat.ProactiveOutcome)) {
		if al.state == nil {
			return "", nil
		}
		lastChannel, _, chatType := al.state.LastSnapshot()
		channel, chatID, ok := strings.Cut(lastChannel, ":")
		if !ok || channel == "" || chatID == "" {
			return "", nil
		}
		return al.evaluateProactiveForDest(ctx, heartbeat.Destination{
			Channel:  channel,
			ChatID:   chatID,
			ChatType: chatType,
		})
	}
}

// ProactiveRecallForDestProvider returns a destination-aware proactive provider
// so HeartbeatService can evaluate multiple private destinations with per-domain
// routing, budgets, and cooldowns.
func (al *AgentLoop) ProactiveRecallForDestProvider() heartbeat.ProactiveDestProvider {
	return func(ctx context.Context, dest heartbeat.Destination) (string, func(heartbeat.ProactiveOutcome)) {
		return al.evaluateProactiveForDest(ctx, dest)
	}
}

func (al *AgentLoop) evaluateProactiveForDest(
	ctx context.Context,
	dest heartbeat.Destination,
) (string, func(heartbeat.ProactiveOutcome)) {
	cfg := al.GetConfig()
	if cfg == nil || !cfg.Memory.Enabled || !cfg.Memory.ProactiveRecallEnabled {
		return "", nil
	}
	now := time.Now()
	if cfg.Heartbeat.QuietHours.InQuietHours(now) {
		return "", nil
	}
	// Shared/unknown conversations and missing destinations fail closed.
	channel := strings.TrimSpace(dest.Channel)
	chatID := strings.TrimSpace(dest.ChatID)
	if channel == "" || chatID == "" || !proactiveChatAllowed(dest.ChatType) {
		return "", nil
	}
	lastChannel := channel + ":" + chatID
	workspace := strings.TrimSpace(al.cfg.Agents.Defaults.Workspace)
	if workspace == "" {
		return "", nil
	}
	store, err := memstore.OpenForWorkspace(workspace, memstoreConfigFrom(cfg.Memory))
	if err != nil {
		logger.DebugCF("memory", "proactive recall skipped: store unavailable", map[string]any{
			"error": err.Error(),
		})
		return "", nil
	}
	// Proactive recall follows the same owner-configured domain routing as
	// chat memory: the destination channel and chat ID decide the domain.
	domainID := resolveDomainRoute(cfg.Memory.DomainRoutes, channel, chatID)
	gate := resolveProactiveGate(ctx, cfg, store, domainID)
	recalls, err := store.ListRecalls(ctx, domainID, 200)
	if err != nil {
		return "", nil
	}
	dailyLimit := cfg.Memory.ProactiveDailyLimit
	if gate.Enabled && gate.MaxDailyProactive > 0 &&
		(dailyLimit <= 0 || dailyLimit > gate.MaxDailyProactive) {
		dailyLimit = gate.MaxDailyProactive
	}
	if proactiveDailyBudgetExhausted(recalls, now, dailyLimit) {
		return "", nil
	}
	cooldown := cfg.Memory.ProactiveTopicCooldownDays
	if cooldown <= 0 {
		cooldown = 3
	}
	if gate.Enabled && gate.MinCooldownDays > cooldown {
		cooldown = gate.MinCooldownDays
	}

	// 1. Due commitments (confirmed, due, not yet recalled).
	if section, settle := dueCommitmentProactive(ctx, store, domainID, recalls, now, cooldown); section != "" {
		return section, settle
	}
	// 2. Upcoming birthdays and anniversaries.
	advanceDays := cfg.Memory.EffectiveProactiveAnniversaryAdvanceDays()
	if section, settle := anniversaryProactive(
		ctx,
		store,
		domainID,
		recalls,
		now,
		cooldown,
		advanceDays,
	); section != "" {
		return section, settle
	}
	// 3. Scheduled recall candidates.
	if section, settle := scheduledProactive(ctx, store, recalls, now, cooldown); section != "" {
		return section, settle
	}
	// 4. Mood checks noted during extraction.
	if section, settle := moodProactive(ctx, store, recalls, now, cooldown); section != "" {
		return section, settle
	}
	// 5. Silence greeting (lowest priority).
	return al.silenceProactive(ctx, store, cfg, lastChannel, domainID, now, recalls, cooldown, gate.MinSilenceHours)
}

// dueCommitmentProactive turns the first due, confirmed commitment into a
// single recall. The dedup key is the commitment ID, so one promise is only
// ever recalled once; due dates never become a breach verdict.
func dueCommitmentProactive(
	ctx context.Context,
	store *memstore.Store,
	domainID string,
	recalls []memstore.Recall,
	now time.Time,
	cooldownDays int,
) (string, func(heartbeat.ProactiveOutcome)) {
	commitments, err := store.ListCommitments(ctx, domainID, false)
	if err != nil {
		return "", nil
	}
	for _, c := range commitments {
		if c.Status != memstore.CommitmentConfirmed || c.DueAt == nil || *c.DueAt > now.UnixMilli() {
			continue
		}
		topic := commitmentTopic(c.Text)
		if topicCoolingDown(recalls, topic, now, cooldownDays) {
			continue
		}
		dedupKey := "commitment:" + c.ID
		existing := findRecallByDedup(recalls, dedupKey)
		var recallID string
		if existing != nil {
			if existing.Status != memstore.RecallFailed && existing.Status != memstore.RecallUnknown {
				continue
			}
			attempt, ok := prepareRecallRetry(ctx, store, *existing, now)
			if !ok {
				continue
			}
			logger.DebugCF("memory", "retrying failed proactive recall", map[string]any{
				"recall_id": existing.ID, "attempt": attempt,
			})
			recallID = existing.ID
		} else {
			recall, createErr := store.CreateRecall(ctx, memstore.Recall{
				DomainID:    domainID,
				Topic:       topic,
				DedupKey:    dedupKey,
				TriggerKind: "commitment",
				ScheduledAt: c.DueAt,
			})
			if createErr != nil {
				continue
			}
			recallID = recall.ID
		}
		section := fmt.Sprintf(`## Proactive check: due promise

You noted a promise to the user that is now due: %q.
Decide whether to bring it up gently in one short message, or stay silent if
the moment is wrong. Never frame it as a broken promise or blame the user.
If nothing feels right, respond ONLY with: HEARTBEAT_OK`, c.Text)
		return section, recallSettler(store, recallID)
	}
	return "", nil
}

var (
	anniversaryFullDateRe = regexp.MustCompile(`(?:\b|\D)(\d{4})[-/年](\d{1,2})[-/月](\d{1,2})(?:日|号|\b|\D|$)`)
	anniversaryMonthDayRe = regexp.MustCompile(`(?:\b|\D)(\d{1,2})[-/](\d{1,2})(?:\b|\D|$)`)
	anniversaryCNMonthDay = regexp.MustCompile(`(\d{1,2})\s*月\s*(\d{1,2})\s*[日号]?`)
)

// anniversaryProactive scans active private real memories for birthday or
// anniversary predicates and triggers a gentle reminder when the next yearly
// occurrence falls within [0, advanceDays].
func anniversaryProactive(
	ctx context.Context,
	store *memstore.Store,
	domainID string,
	recalls []memstore.Recall,
	now time.Time,
	cooldownDays int,
	advanceDays int,
) (string, func(heartbeat.ProactiveOutcome)) {
	if advanceDays < 0 {
		advanceDays = 0
	}
	entries, err := store.List(ctx, memstore.SearchOptions{
		DomainID: domainID,
		Status:   memstore.StatusActive,
		Realm:    memstore.RealmReal,
		Audience: "private",
		Limit:    500,
	})
	if err != nil {
		return "", nil
	}
	for _, e := range entries {
		if !isAnniversaryEntry(e) {
			continue
		}
		loc := now.Location()
		if tz := strings.TrimSpace(e.EventTimezone); tz != "" {
			if loaded, loadErr := time.LoadLocation(tz); loadErr == nil {
				loc = loaded
			}
		}
		month, day, ok := parseAnniversaryMonthDay(e, loc)
		if !ok {
			continue
		}
		targetYear, daysUntil := nextAnniversaryDistance(now.In(loc), month, day)
		if daysUntil < 0 || daysUntil > advanceDays {
			continue
		}
		topic := commitmentTopic(e.Text)
		if topic == "" {
			topic = strings.TrimSpace(e.Predicate)
		}
		if topicCoolingDown(recalls, topic, now, cooldownDays) {
			continue
		}
		dedupKey := fmt.Sprintf("anniversary:%s:%d", e.ID, targetYear)
		existing := findRecallByDedup(recalls, dedupKey)
		var recallID string
		if existing != nil {
			if existing.Status != memstore.RecallFailed && existing.Status != memstore.RecallUnknown {
				continue
			}
			attempt, retryOK := prepareRecallRetry(ctx, store, *existing, now)
			if !retryOK {
				continue
			}
			logger.DebugCF("memory", "retrying failed anniversary recall", map[string]any{
				"recall_id": existing.ID, "attempt": attempt,
			})
			recallID = existing.ID
		} else {
			scheduledAt := time.Date(targetYear, month, safeDayForYear(targetYear, month, day), 0, 0, 0, 0, loc).
				UnixMilli()
			recall, createErr := store.CreateRecall(ctx, memstore.Recall{
				DomainID:    domainID,
				Topic:       topic,
				DedupKey:    dedupKey,
				TriggerKind: "anniversary",
				ScheduledAt: &scheduledAt,
			})
			if createErr != nil {
				continue
			}
			recallID = recall.ID
		}
		timing := "today"
		if daysUntil > 0 {
			timing = fmt.Sprintf("in %d day(s)", daysUntil)
		}
		section := fmt.Sprintf(`## Proactive check: upcoming birthday/anniversary

A remembered date is coming up %s (%02d-%02d): %q.
Consider one short, warm, low-pressure message if it feels natural.
Do not mention that this came from a reminder scan.
If nothing feels right, respond ONLY with: HEARTBEAT_OK`, timing, month, day, e.Text)
		return section, recallSettler(store, recallID)
	}
	return "", nil
}

func isAnniversaryEntry(e memstore.Entry) bool {
	pred := strings.ToLower(strings.TrimSpace(e.Predicate))
	switch pred {
	case "birthday", "anniversary", "生日", "纪念日":
		return true
	case "日期", "date":
		combined := strings.ToLower(e.Facet + " " + e.Text)
		return strings.Contains(combined, "生日") ||
			strings.Contains(combined, "纪念日") ||
			strings.Contains(combined, "birthday") ||
			strings.Contains(combined, "anniversary")
	default:
		return false
	}
}

func parseAnniversaryMonthDay(e memstore.Entry, loc *time.Location) (time.Month, int, bool) {
	if e.EventAt != nil {
		t := time.UnixMilli(*e.EventAt).In(loc)
		return t.Month(), t.Day(), true
	}
	for _, raw := range []string{e.Value, e.Text} {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if m := anniversaryFullDateRe.FindStringSubmatch(raw); len(m) == 4 {
			if month, day, ok := validMonthDay(m[2], m[3]); ok {
				return month, day, true
			}
		}
		if m := anniversaryCNMonthDay.FindStringSubmatch(raw); len(m) == 3 {
			if month, day, ok := validMonthDay(m[1], m[2]); ok {
				return month, day, true
			}
		}
		if m := anniversaryMonthDayRe.FindStringSubmatch(raw); len(m) == 3 {
			if month, day, ok := validMonthDay(m[1], m[2]); ok {
				return month, day, true
			}
		}
	}
	return 0, 0, false
}

func validMonthDay(mStr, dStr string) (time.Month, int, bool) {
	m, err1 := strconv.Atoi(mStr)
	d, err2 := strconv.Atoi(dStr)
	if err1 != nil || err2 != nil || m < 1 || m > 12 || d < 1 || d > 31 {
		return 0, 0, false
	}
	// Reject impossible calendar dates like Feb 30 or Apr 31 (allow Feb 29).
	if time.Date(2024, time.Month(m), d, 0, 0, 0, 0, time.UTC).Month() != time.Month(m) {
		return 0, 0, false
	}
	return time.Month(m), d, true
}

func safeDayForYear(year int, month time.Month, day int) int {
	if month == time.February && day == 29 {
		if time.Date(year, time.February, 29, 0, 0, 0, 0, time.UTC).Month() != time.February {
			return 28
		}
	}
	return day
}

func nextAnniversaryDistance(now time.Time, month time.Month, day int) (targetYear int, daysUntil int) {
	loc := now.Location()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	candYear := now.Year()
	cand := time.Date(candYear, month, safeDayForYear(candYear, month, day), 0, 0, 0, 0, loc)
	if cand.Before(today) {
		candYear++
		cand = time.Date(candYear, month, safeDayForYear(candYear, month, day), 0, 0, 0, 0, loc)
	}
	return candYear, int(cand.Sub(today).Hours() / 24)
}

// scheduledProactive injects the first scheduled recall candidate that is due.
func scheduledProactive(
	ctx context.Context,
	store *memstore.Store,
	recalls []memstore.Recall,
	now time.Time,
	cooldownDays int,
) (string, func(heartbeat.ProactiveOutcome)) {
	for _, r := range recalls {
		if r.TriggerKind == "silence" || r.TriggerKind == "mood_check" || r.TriggerKind == "anniversary" {
			continue
		}
		switch r.Status {
		case memstore.RecallCandidate:
			if r.ScheduledAt == nil || *r.ScheduledAt > now.UnixMilli() {
				continue
			}
		case memstore.RecallFailed, memstore.RecallUnknown:
			if _, ok := prepareRecallRetry(ctx, store, r, now); !ok {
				continue
			}
		default:
			continue
		}
		if topicCoolingDown(recalls, r.Topic, now, cooldownDays) {
			_ = store.MarkRecallStatus(ctx, r.ID, memstore.RecallCancelled)
			continue
		}
		section := fmt.Sprintf(`## Proactive check: scheduled memory

A memory topic you planned to bring up is due now: %q.
You may mention it naturally in one short message, or stay silent if the
timing is wrong. Do not mention that this is a scheduled reminder.
If nothing feels right, respond ONLY with: HEARTBEAT_OK`, r.Topic)
		return section, recallSettler(store, r.ID)
	}
	return "", nil
}

// moodProactive injects a gentle check-in when extraction noted a low mood.
func moodProactive(
	ctx context.Context,
	store *memstore.Store,
	recalls []memstore.Recall,
	now time.Time,
	cooldownDays int,
) (string, func(heartbeat.ProactiveOutcome)) {
	for _, r := range recalls {
		if r.TriggerKind != "mood_check" {
			continue
		}
		level := moodLevelFromTopic(r.Topic)
		if level == "" {
			continue
		}
		switch r.Status {
		case memstore.RecallCandidate:
			if r.ScheduledAt != nil && *r.ScheduledAt > now.UnixMilli() {
				continue
			}
		case memstore.RecallFailed, memstore.RecallUnknown:
			if _, ok := prepareRecallRetry(ctx, store, r, now); !ok {
				continue
			}
		default:
			continue
		}
		if topicCoolingDown(recalls, r.Topic, now, cooldownDays) {
			_ = store.MarkRecallStatus(ctx, r.ID, memstore.RecallCancelled)
			continue
		}
		section := `## Proactive check: gentle check-in

A recent message suggested the user may be feeling low. Consider one short,
gentle check-in that gives them room to talk — or stay silent.
Rules:
- Never mention that a mood was detected or analysed.
- Do not ask "what is wrong"; offer presence, not interrogation.
- If nothing feels right, respond ONLY with: HEARTBEAT_OK`
		if level == "high" {
			section = `## Proactive check: give space

A recent message suggested the user may be going through something intense.
Consider one short, low-pressure message that gives them room — or stay silent.
Rules:
- Never mention mood detection or analysis.
- Do not ask for details or demand a reply.
- Do not frame their silence as a problem.
- If nothing feels right, respond ONLY with: HEARTBEAT_OK`
		}
		return section, recallSettler(store, r.ID)
	}
	return "", nil
}

// moodLevelFromTopic keeps compatibility with pre-0.9.22 recalls that stored
// the bare "mood_check" topic: those are treated as low concern.
func moodLevelFromTopic(topic string) string {
	topic = strings.TrimSpace(topic)
	if topic == "mood_check" {
		return "low"
	}
	if !strings.HasPrefix(topic, "mood_check:") {
		return ""
	}
	switch strings.TrimPrefix(topic, "mood_check:") {
	case "high":
		return "high"
	case "low":
		return "low"
	}
	return ""
}

// moodRecallTopic persists the concern level on the recall topic, because the
// recall table has no level column.
func moodRecallTopic(level string) string {
	if strings.EqualFold(strings.TrimSpace(level), "high") {
		return "mood_check:high"
	}
	return "mood_check:low"
}

// silenceProactive keeps the original silence greeting as the last candidate.
func (al *AgentLoop) silenceProactive(
	ctx context.Context,
	store *memstore.Store,
	cfg *config.Config,
	lastChannel, domainID string,
	now time.Time,
	recalls []memstore.Recall,
	cooldownDays int,
	minSilenceHours int,
) (string, func(heartbeat.ProactiveOutcome)) {
	lastSeen := al.LastSeenAt()
	if lastSeen.IsZero() {
		return "", nil
	}
	hours := cfg.Memory.EffectiveProactiveSilenceHours()
	if minSilenceHours > hours {
		hours = minSilenceHours
	}
	idle := time.Since(lastSeen)
	if idle < time.Duration(hours)*time.Hour {
		return "", nil
	}
	if topicCoolingDown(recalls, "silence_greeting", now, cooldownDays) {
		return "", nil
	}
	dedupKey := fmt.Sprintf("silence:%s:%s", lastChannel, now.Format("2006-01-02"))
	existing := findRecallByDedup(recalls, dedupKey)
	var recallID string
	if existing != nil {
		if existing.Status != memstore.RecallFailed && existing.Status != memstore.RecallUnknown {
			return "", nil
		}
		if _, ok := prepareRecallRetry(ctx, store, *existing, now); !ok {
			return "", nil
		}
		recallID = existing.ID
	} else {
		recall, err := store.CreateRecall(ctx, memstore.Recall{
			DomainID:    domainID,
			Topic:       "silence_greeting",
			DedupKey:    dedupKey,
			TriggerKind: "silence",
		})
		if err != nil {
			return "", nil
		}
		recallID = recall.ID
	}
	return buildSilencePromptSection(int(idle.Hours())), recallSettler(store, recallID)
}

const maxRecallRetries = 3

var recallRetryBackoff = 10 * time.Minute

func recallRetryAttempt(r memstore.Recall) int {
	if !strings.HasPrefix(r.TargetRef, "retry:") {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimPrefix(r.TargetRef, "retry:"))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func findRecallByDedup(recalls []memstore.Recall, dedupKey string) *memstore.Recall {
	for i := range recalls {
		if recalls[i].DedupKey == dedupKey {
			return &recalls[i]
		}
	}
	return nil
}

// prepareRecallRetry applies bounded backoff and increments the retry attempt
// before a failed/unknown recall is offered again.
func prepareRecallRetry(ctx context.Context, store *memstore.Store, r memstore.Recall, now time.Time) (int, bool) {
	if r.Status != memstore.RecallFailed && r.Status != memstore.RecallUnknown {
		return 0, false
	}
	if r.ScheduledAt != nil && *r.ScheduledAt > now.UnixMilli() {
		return 0, false
	}
	attempt := recallRetryAttempt(r)
	if attempt >= maxRecallRetries {
		return 0, false
	}
	nextAttempt := attempt + 1
	if err := store.ResetRecallForRetry(ctx, r.ID, nextAttempt, now.Add(recallRetryBackoff).UnixMilli()); err != nil {
		return 0, false
	}
	return nextAttempt, true
}

// recallSettler records the heartbeat delivery outcome on one recall row.
func recallSettler(store *memstore.Store, recallID string) func(heartbeat.ProactiveOutcome) {
	return func(outcome heartbeat.ProactiveOutcome) {
		status := recallStatusForOutcome(outcome)
		if status == "" {
			return
		}
		if err := store.MarkRecallStatus(context.Background(), recallID, status); err != nil {
			logger.DebugCF("memory", "proactive recall status update failed", map[string]any{
				"recall_id": recallID, "status": status, "error": err.Error(),
			})
		}
	}
}

// commitmentTopic derives a stable cooldown topic from commitment text.
func commitmentTopic(text string) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) > 32 {
		runes = runes[:32]
	}
	return string(runes)
}

// topicCoolingDown reports whether a topic was already sent within the cooldown
// window. Same-topic outreach must not repeat days in a row.
func topicCoolingDown(recalls []memstore.Recall, topic string, now time.Time, cooldownDays int) bool {
	topic = strings.TrimSpace(topic)
	if topic == "" {
		return false
	}
	window := time.Duration(cooldownDays) * 24 * time.Hour
	for _, r := range recalls {
		if r.Topic != topic || r.Status != memstore.RecallSent || r.SentAt == nil {
			continue
		}
		if now.Sub(time.UnixMilli(*r.SentAt)) < window {
			return true
		}
	}
	return false
}

// proactiveDailyBudgetExhausted enforces the per-local-day cap across all
// proactive triggers.
func proactiveDailyBudgetExhausted(recalls []memstore.Recall, now time.Time, limit int) bool {
	if limit <= 0 {
		limit = 3
	}
	today := now.Format("2006-01-02")
	sent := 0
	for _, r := range recalls {
		if r.Status != memstore.RecallSent || r.SentAt == nil {
			continue
		}
		if time.UnixMilli(*r.SentAt).Format("2006-01-02") == today {
			sent++
		}
	}
	return sent >= limit
}

// proactiveGate is the stage-specific tightening applied on top of the owner
// config. Disabled means the 0.9.21 behaviour is untouched.
type proactiveGate struct {
	Enabled           bool
	MaxDailyProactive int
	MinSilenceHours   int
	MinCooldownDays   int
}

func resolveProactiveGate(
	ctx context.Context,
	cfg *config.Config,
	store *memstore.Store,
	domainID string,
) proactiveGate {
	if cfg == nil || !cfg.Memory.RelationshipStageEnabled || store == nil {
		return proactiveGate{}
	}
	st, err := store.GetRelationshipStage(ctx, domainID)
	if err != nil {
		st = memstore.RelationshipStage{Stage: memstore.StageAcquaintance}
	}
	g := memstore.StageGate(st.Stage)
	return proactiveGate{
		Enabled:           true,
		MaxDailyProactive: g.MaxDailyProactive,
		MinSilenceHours:   g.MinSilenceHours,
		MinCooldownDays:   g.MinCooldownDays,
	}
}

// proactiveChatAllowed reports whether a chat type may receive private
// proactive messages. Only explicit direct/private chats pass; empty, unknown
// and shared types fail closed.
func proactiveChatAllowed(chatType string) bool {
	return bus.IsPrivateChatType(chatType)
}

// recallStatusForOutcome maps a heartbeat delivery outcome onto the explicit
// recall state machine. Unknown is preserved: a timeout must never look like
// success.
func recallStatusForOutcome(outcome heartbeat.ProactiveOutcome) string {
	switch outcome {
	case heartbeat.ProactiveSent:
		return memstore.RecallSent
	case heartbeat.ProactiveSilent:
		return memstore.RecallCancelled
	case heartbeat.ProactiveUnknown:
		return memstore.RecallUnknown
	case heartbeat.ProactiveFailed:
		return memstore.RecallFailed
	}
	return ""
}

// buildSilencePromptSection renders the proactive prompt block for one quiet
// outreach decision. The model may still answer HEARTBEAT_OK to stay silent.
func buildSilencePromptSection(idleHours int) string {
	if idleHours < 1 {
		idleHours = 1
	}
	return fmt.Sprintf(`## Proactive check: quiet outreach

The user has not sent a message for about %d hours. You may send one short,
warm, low-pressure greeting that gives them room to reply — or stay silent.
Rules:
- Do not mention that this is an automated check or a timer.
- Never guilt or pressure the user; no "you disappeared" framing.
- If a recent memory provides a natural, caring topic, you may reference it once.
- Keep it short. If nothing feels right, respond ONLY with: HEARTBEAT_OK`, idleHours)
}
