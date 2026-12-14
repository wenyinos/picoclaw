package agent

import (
	"context"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/constants"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/memstore"
)

func memstoreConfigFrom(cfg config.MemoryConfig) memstore.Config {
	return memstore.Config{
		Enabled:                    cfg.Enabled,
		DBPath:                     cfg.DBPath,
		BudgetTokens:               cfg.BudgetTokens,
		AutoExtract:                cfg.AutoExtract,
		ExtractModel:               cfg.ExtractModel,
		PrivateChannelExclusions:   append([]string(nil), cfg.PrivateChannelExclusions...),
		InjectFictional:            cfg.InjectFictional,
		ReviewRequired:             cfg.ReviewRequired,
		EpisodicRetentionDays:      cfg.EpisodicRetentionDays,
		SemanticMinSimilarity:      cfg.EffectiveSemanticMinSimilarity(),
		RetrievalMinScore:          cfg.EffectiveRetrievalMinScore(),
		CompanionMoodEnabled:       cfg.CompanionMoodEnabled,
		CompanionMoodHalfLifeHours: cfg.EffectiveCompanionMoodHalfLifeHours(),
		RelationshipStageEnabled:   cfg.RelationshipStageEnabled,
		NarrativeEnabled:           cfg.NarrativeEnabled,
		BackupRetention:            cfg.EffectiveBackupRetention(),
	}
}

// sharedChatKind reports whether this turn arrived from a group or public
// chat. Shared conversations must never feed the personal long-term profile:
// the text belongs to the group, not to the owner (0.7.3). A chat context with
// a missing or unknown ChatType fails closed as shared.
func sharedChatKind(ts *turnState) bool {
	if ts == nil {
		return false
	}
	req := ts.opts.Dispatch
	if req.InboundContext == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(req.InboundContext.ChatType)) {
	case "group", "channel", "public":
		return true
	case "direct", "private":
		return false
	}
	return strings.TrimSpace(req.InboundContext.Channel) != "" ||
		strings.TrimSpace(req.InboundContext.ChatID) != ""
}

// shouldAutoExtractMemory reports whether the turn text has trusted private
// provenance. Shared/unknown chats and session-derived async follow-ups are
// excluded from automatic learning.
func shouldAutoExtractMemory(ts *turnState) bool {
	if ts == nil {
		return false
	}
	return ts.depth == 0 && ts.parentTurnState == nil &&
		!sharedChatKind(ts) && !isAsyncFollowUpTurn(ts)
}

// shouldAutoExtractMemoryForConfig also honors the private-channel exclusion
// policy, so a channel excluded from private memory does not feed automatic
// long-term extraction even if its adapter reports a direct chat.
func shouldAutoExtractMemoryForConfig(ts *turnState, cfg config.MemoryConfig) bool {
	if !shouldAutoExtractMemory(ts) {
		return false
	}
	channel := strings.TrimSpace(ts.channel)
	if channel == "" {
		channel = strings.TrimSpace(ts.opts.Dispatch.Channel())
	}
	for _, excluded := range cfg.PrivateChannelExclusions {
		if strings.EqualFold(strings.TrimSpace(excluded), channel) {
			return false
		}
	}
	return true
}

// extractMemoryAsync persists a durable extraction reference after a turn. The
// message text stays in the session backend; a keyed digest identifies it when
// the worker runs. If the process dies, the job remains visible for the
// periodic recovery worker.
func (al *AgentLoop) extractMemoryAsync(
	workspace string,
	cfg config.MemoryConfig,
	source memstore.ExtractSource,
	userText string,
) {
	if !cfg.Enabled || !cfg.AutoExtract || strings.TrimSpace(userText) == "" {
		return
	}
	store, err := memstore.OpenForWorkspace(workspace, memstoreConfigFrom(cfg))
	if err != nil {
		logger.DebugCF("memory", "extraction skipped: store unavailable", map[string]any{
			"workspace": workspace,
			"error":     err.Error(),
		})
		return
	}
	materialize := func(ctx context.Context) {
		jobID, err := store.EnqueueExtractionJob(ctx, source, userText)
		if err != nil {
			logger.DebugCF("memory", "extraction enqueue failed", map[string]any{"error": err.Error()})
			return
		}
		if jobID != "" {
			logger.DebugCF("memory", "extraction job queued", map[string]any{"job_id": jobID})
			go al.runExtractionJobs(context.Background())
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	materialize(ctx)
	cancel()
}

// recordCompanionInbound updates opt-in companion state for one private
// inbound message. previousSeen must be captured before RecordLastChannel
// refreshes the state timestamp, otherwise the idle gap is always zero.
func (al *AgentLoop) recordCompanionInbound(opts processOptions, previousSeen time.Time) {
	cfg := al.GetConfig()
	if cfg == nil || !cfg.Memory.Enabled || opts.NoHistory {
		return
	}
	if !cfg.Memory.CompanionMoodEnabled && !cfg.Memory.RelationshipStageEnabled {
		return
	}
	// Continuations, heartbeats and internal turns have no user message; they
	// must not count as relationship evidence.
	text := strings.TrimSpace(opts.UserMessage)
	if text == "" {
		return
	}
	channel := opts.Dispatch.Channel()
	if channel == "" || constants.IsInternalChannel(channel) {
		return
	}
	chatType := ""
	if opts.Dispatch.InboundContext != nil {
		chatType = opts.Dispatch.InboundContext.ChatType
	}
	// Private chats only: group/public evidence must never feed the personal
	// relationship state.
	if !proactiveChatAllowed(chatType) {
		return
	}
	workspace := strings.TrimSpace(cfg.Agents.Defaults.Workspace)
	if workspace == "" {
		return
	}
	store, err := memstore.OpenForWorkspace(workspace, memstoreConfigFrom(cfg.Memory))
	if err != nil {
		logger.DebugCF("memory", "companion inbound skipped: store unavailable", map[string]any{
			"error": err.Error(),
		})
		return
	}
	domainID := strings.TrimSpace(opts.DomainID)
	if domainID == "" {
		domainID = memstore.DomainLegacyUnassigned
	}
	now := time.Now()

	if cfg.Memory.CompanionMoodEnabled {
		if ev, ok := companionMoodEvent(text, previousSeen, now,
			cfg.Memory.EffectiveProactiveSilenceHours()); ok {
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			if err := store.RecordCompanionMood(ctx, domainID, ev); err != nil {
				logger.DebugCF("memory", "companion mood event failed", map[string]any{
					"reason": ev.Reason, "error": err.Error(),
				})
			}
			cancel()
		}
	}
	if cfg.Memory.RelationshipStageEnabled {
		go al.updateCompanionEvidence(store, cfg, domainID, text, now)
	}
	go al.recordCompanionRecallFeedback(store, cfg, domainID, now)
}

func companionMoodEvent(text string, previousSeen, now time.Time, silenceHours int) (memstore.CompanionMoodEvent, bool) {
	if ev, ok := companionTextEvent(text, now); ok {
		return ev, true
	}
	if !previousSeen.IsZero() && now.Sub(previousSeen) >= time.Duration(silenceHours)*time.Hour {
		return memstore.CompanionMoodEvent{
			Reason: memstore.MoodReasonAbsent, ValenceDelta: -0.3, EnergyDelta: -0.2, At: now,
		}, true
	}
	return memstore.CompanionMoodEvent{}, false
}

func companionTextEvent(text string, now time.Time) (memstore.CompanionMoodEvent, bool) {
	lower := strings.ToLower(text)
	if lower == "" {
		return memstore.CompanionMoodEvent{}, false
	}
	switch {
	case containsAny(lower, "算了", "随便", "不想说", "别烦", "烦死", "走开", "没意思", "不开心", "难受", "难过", "失望", "生气"):
		return memstore.CompanionMoodEvent{
			Reason: memstore.MoodReasonCold, ValenceDelta: -0.3, EnergyDelta: -0.1, At: now,
		}, true
	case containsAny(lower, "考上", "升职", "加薪", "成功", "通过", "拿到", "太好了", "好开心", "开心", "好消息", "offer"):
		return memstore.CompanionMoodEvent{
			Reason: memstore.MoodReasonGoodNews, ValenceDelta: 0.4, EnergyDelta: 0.1, At: now,
		}, true
	case containsAny(lower, "谢谢", "感谢", "辛苦了", "有你真好", "爱你"):
		return memstore.CompanionMoodEvent{
			Reason: memstore.MoodReasonThanks, ValenceDelta: 0.2, EnergyDelta: 0.1, At: now,
		}, true
	}
	return memstore.CompanionMoodEvent{}, false
}

func (al *AgentLoop) updateCompanionEvidence(store *memstore.Store, cfg *config.Config, domainID, text string, now time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	delta := memstore.EvidenceDelta{Messages: 1, Night: now.Hour() < 5}
	if containsAny(strings.ToLower(text), "谢谢", "感谢", "辛苦了", "有你真好", "爱你") {
		delta.Thanks = 1
	}
	if containsAny(strings.ToLower(text), "你真好", "你懂我", "喜欢你", "想你") {
		delta.AIMentions = 1
	}
	delta.Intrusion = companionIntrusionHits(strings.ToLower(text))
	if err := store.BumpRelationshipEvidence(ctx, domainID, delta, now); err != nil {
		logger.DebugCF("memory", "relationship evidence update failed", map[string]any{"error": err.Error()})
		return
	}
	ev, err := store.GetRelationshipEvidence(ctx, domainID)
	if err != nil || ev.LastEvalDay == now.Format("2006-01-02") {
		return
	}
	if _, err := store.EvaluateRelationshipStage(ctx, domainID, now); err != nil {
		logger.DebugCF("memory", "relationship stage evaluation failed", map[string]any{"error": err.Error()})
	}
	if err := store.MarkRelationshipEvaluated(ctx, domainID, now); err != nil {
		logger.DebugCF("memory", "relationship evaluation marker failed", map[string]any{"error": err.Error()})
	}
}

func (al *AgentLoop) recordCompanionRecallFeedback(store *memstore.Store, cfg *config.Config, domainID string, now time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	recalls, err := store.ListSentRecallsWithoutFeedback(ctx, domainID,
		now.Add(-7*24*time.Hour).UnixMilli(), 5)
	if err != nil {
		return
	}
	for _, r := range recalls {
		if r.SentAt == nil {
			continue
		}
		feedback := "ignored"
		event := memstore.CompanionMoodEvent{
			Reason: memstore.MoodReasonRecallBad, ValenceDelta: -0.1, At: now,
		}
		if now.UnixMilli()-*r.SentAt <= int64(48*time.Hour/time.Millisecond) {
			feedback = "responded"
			event = memstore.CompanionMoodEvent{
				Reason: memstore.MoodReasonRecallOK, ValenceDelta: 0.1, At: now,
			}
		}
		if err := store.RecordRecallFeedback(ctx, r.ID, feedback); err != nil {
			logger.DebugCF("memory", "recall feedback failed", map[string]any{
				"recall_id": r.ID, "error": err.Error(),
			})
			continue
		}
		if cfg.Memory.CompanionMoodEnabled {
			if err := store.RecordCompanionMood(ctx, domainID, event); err != nil {
				logger.DebugCF("memory", "recall mood event failed", map[string]any{
					"recall_id": r.ID, "error": err.Error(),
				})
			}
		}
	}
}

func companionIntrusionHits(text string) int {
	hits := 0
	for _, phrase := range []string{
		"只有你懂我", "离不开你", "不想跟别人说", "你别去陪别人", "你是我唯一", "别离开我",
	} {
		if phrase != "" {
			hits += strings.Count(text, phrase)
		}
	}
	return hits
}

func containsAny(text string, needles ...string) bool {
	for _, needle := range needles {
		if needle != "" && strings.Contains(text, needle) {
			return true
		}
	}
	return false
}
