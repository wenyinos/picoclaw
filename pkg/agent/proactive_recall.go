// PicoClaw - Ultra-lightweight personal AI agent

package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/heartbeat"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/memstore"
)

// SilenceProactiveProvider returns a heartbeat proactive provider that greets
// the user after a long silence. It is opt-in via
// memory.proactive_recall_enabled and records every decision as a recall row so
// restarts cannot produce duplicate greetings for the same day.
func (al *AgentLoop) SilenceProactiveProvider() heartbeat.ProactiveProvider {
	return func(ctx context.Context) (string, func(heartbeat.ProactiveOutcome)) {
		cfg := al.GetConfig()
		if cfg == nil || !cfg.Memory.Enabled || !cfg.Memory.ProactiveRecallEnabled {
			return "", nil
		}
		// Shared conversations are not the owner's private channel: never
		// deliver a private proactive greeting into a group or public chat.
		if !proactiveChatAllowed(al.LastChatType()) {
			return "", nil
		}
		lastSeen := al.LastSeenAt()
		if lastSeen.IsZero() {
			return "", nil
		}
		hours := cfg.Memory.EffectiveProactiveSilenceHours()
		idle := time.Since(lastSeen)
		if idle < time.Duration(hours)*time.Hour {
			return "", nil
		}
		lastChannel := ""
		if al.state != nil {
			lastChannel = al.state.GetLastChannel()
		}
		if lastChannel == "" {
			return "", nil
		}
		workspace := strings.TrimSpace(al.cfg.Agents.Defaults.Workspace)
		if workspace == "" {
			return "", nil
		}
		store, err := memstore.OpenForWorkspace(workspace, memstoreConfigFrom(cfg.Memory))
		if err != nil {
			logger.DebugCF("memory", "proactive silence skipped: store unavailable", map[string]any{
				"error": err.Error(),
			})
			return "", nil
		}
		now := time.Now()
		dedupKey := fmt.Sprintf("silence:%s:%s", lastChannel, now.Format("2006-01-02"))
		recall, err := store.CreateRecall(ctx, memstore.Recall{
			DomainID:    memstore.DomainLegacyUnassigned,
			Topic:       "silence_greeting",
			DedupKey:    dedupKey,
			TriggerKind: "silence",
		})
		if err != nil {
			// Duplicate key means today's greeting was already decided
			// (sent, silent or failed); do not retry in the same day.
			return "", nil
		}
		section := buildSilencePromptSection(int(idle.Hours()))
		settle := func(outcome heartbeat.ProactiveOutcome) {
			status := recallStatusForOutcome(outcome)
			if status == "" {
				return
			}
			if err := store.MarkRecallStatus(context.Background(), recall.ID, status); err != nil {
				logger.DebugCF("memory", "proactive recall status update failed", map[string]any{
					"recall_id": recall.ID, "status": status, "error": err.Error(),
				})
			}
		}
		return section, settle
	}
}

// proactiveChatAllowed reports whether a chat type may receive private
// proactive messages. Unknown or empty types are treated as direct because most
// private channels do not set one; explicit shared types always fail closed.
func proactiveChatAllowed(chatType string) bool {
	switch strings.ToLower(strings.TrimSpace(chatType)) {
	case "group", "guild", "channel", "channel_group", "room", "public":
		return false
	}
	return true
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