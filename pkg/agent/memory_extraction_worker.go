package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/memstore"
)

// runExtractionJobs drains durable extraction references. The user message is
// reloaded from the persisted session and verified against the job's keyed
// digest; no chat text is stored in the job payload.
func (al *AgentLoop) runExtractionJobs(parent context.Context) {
	if al == nil || al.cfg == nil || !al.extractionRunning.CompareAndSwap(false, true) {
		return
	}
	defer al.extractionRunning.Store(false)
	workspace := strings.TrimSpace(al.cfg.Agents.Defaults.Workspace)
	if workspace == "" {
		return
	}
	store, err := memstore.OpenForWorkspace(workspace, memstoreConfigFrom(al.cfg.Memory))
	if err != nil {
		logger.WarnCF("memory", "extraction worker skipped: store unavailable", map[string]any{
			"error": err.Error(),
		})
		return
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	for i := 0; i < 20; i++ {
		job, err := store.LeaseExtractionJob(ctx, "agent-extraction")
		if err != nil {
			logger.WarnCF("memory", "extraction job lease failed", map[string]any{"error": err.Error()})
			return
		}
		if job == nil {
			return
		}
		var payload memstore.ExtractionJobPayload
		if err := json.Unmarshal([]byte(job.Payload), &payload); err != nil || payload.Version != 1 ||
			payload.SessionKey == "" || payload.OriginEventID == "" {
			_ = store.BlockJob(ctx, job.JobID, job.LeaseToken, "invalid extraction payload")
			_ = store.RecordExtractionReceipt(ctx, job.JobID, "blocked", 0, "extraction_payload_invalid")
			continue
		}
		agent := al.agentForSession(payload.SessionKey)
		if agent == nil || agent.Sessions == nil {
			_ = store.FailJob(ctx, job.JobID, job.LeaseToken, "extraction session owner unavailable", 30*time.Second, 5)
			continue
		}
		history := agent.Sessions.GetHistory(payload.SessionKey)
		sourceText := ""
		for i := len(history) - 1; i >= 0; i-- {
			msg := history[i]
			if msg.Role != "user" {
				continue
			}
			if store.MatchExtractionSource(payload, msg.Content) {
				sourceText = msg.Content
				break
			}
		}
		if sourceText == "" {
			_ = store.FailJob(ctx, job.JobID, job.LeaseToken, "extraction source message unavailable", 30*time.Second, 5)
			continue
		}
		eventAt := payload.EventAt
		if eventAt <= 0 {
			eventAt = time.Now().UnixMilli()
		}
		source := memstore.ExtractSource{
			EventID: payload.OriginEventID, OriginRevision: payload.OriginRevision,
			Backend: "jsonl", Locator: payload.SessionKey, SessionKey: payload.SessionKey,
			MessageID: payload.MessageID, Role: "user", EventAt: eventAt,
			DomainID: payload.DomainID,
		}
		var results []memstore.AddResult
		llmAttempted := false
		usedLLM := false
		// The rule guards run before the model: bare mood lines keep updating the
		// relationship TTL, and role-play/setting text never reaches the LLM.
		if al.cfg.Memory.LLMExtractionEnabled &&
			!memstore.IsMoodOnlyText(sourceText) && !memstore.IsRoleplayLikeText(sourceText) {
			llmAttempted = true
			llmResult, modelID, llmErr := al.extractWithLLM(ctx, agent, sourceText)
			if llmErr != nil {
				logger.DebugCF("memory", "llm extraction failed; falling back to rules", map[string]any{
					"error": llmErr.Error(),
				})
			} else {
				results, err = store.ExtractLLMTurnWithSource(ctx, source, sourceText,
					llmResult.Candidates, modelID, extractionPromptVersion,
					time.UnixMilli(eventAt), al.cfg.Memory.ReviewRequired)
				usedLLM = err == nil
				if err == nil && al.cfg.Memory.CompanionMoodEnabled {
					event := memstore.CompanionMoodEvent{At: time.UnixMilli(eventAt)}
					switch {
					case llmResult.UserValence >= 0.35:
						event.Reason = memstore.MoodReasonGoodNews
						event.ValenceDelta = llmResult.UserValence * 0.5
						if event.ValenceDelta > 0.4 {
							event.ValenceDelta = 0.4
						}
						event.EnergyDelta = 0.1
					case llmResult.UserValence <= -0.35:
						event.Reason = memstore.MoodReasonCold
						event.ValenceDelta = -0.3
						event.EnergyDelta = -0.1
					}
					if event.Reason != "" {
						if moodErr := store.RecordCompanionMood(ctx, payload.DomainID, event); moodErr != nil {
							logger.DebugCF("memory", "llm mood event failed", map[string]any{
								"reason": event.Reason, "error": moodErr.Error(),
							})
						}
					}
				}
				if err == nil && llmResult.MoodConcern != "none" && al.cfg.Memory.ProactiveRecallEnabled {
					// The mood signal rides on the extraction call; it only creates
					// a recall candidate, never a message. Dedup key is the origin
					// event so one message cannot spawn repeated check-ins.
					if _, recallErr := store.CreateRecall(ctx, memstore.Recall{
						DomainID:    payload.DomainID,
						Topic:       moodRecallTopic(llmResult.MoodConcern),
						DedupKey:    "mood:" + payload.OriginEventID,
						TriggerKind: "mood_check",
					}); recallErr != nil {
						logger.DebugCF("memory", "mood recall not created", map[string]any{
							"error": recallErr.Error(),
						})
					}
				}
			}
		}
		if !usedLLM {
			results, err = store.ExtractTurnWithSource(ctx, source, sourceText, "", time.UnixMilli(eventAt), al.cfg.Memory.ReviewRequired)
		}
		if err != nil {
			if errors.Is(err, memstore.ErrMemoryNotReady) {
				_ = store.FailJob(ctx, job.JobID, job.LeaseToken, "waiting for memory recovery", 2*time.Minute, 0)
			} else {
				_ = store.FailJob(ctx, job.JobID, job.LeaseToken, err.Error(), 30*time.Second, 5)
			}
			continue
		}
		receiptReason := "extraction_completed"
		switch {
		case usedLLM:
			receiptReason = "extraction_completed_llm"
		case llmAttempted:
			receiptReason = "llm_fallback_rules"
		}
		if err := store.RecordExtractionReceipt(ctx, job.JobID, "completed", len(results),
			receiptReason); err != nil {
			_ = store.FailJob(ctx, job.JobID, job.LeaseToken, "extraction receipt failed", 30*time.Second, 5)
			continue
		}
		if err := store.CompleteJob(ctx, job.JobID, job.LeaseToken); err != nil {
			logger.WarnCF("memory", "extraction job completion failed", map[string]any{
				"job_id": job.JobID, "error": err.Error(),
			})
			return
		}
		if len(results) > 0 {
			logger.InfoCF("memory", "memories extracted", map[string]any{
				"count": len(results), "session": payload.SessionKey,
			})
		}
	}
}
