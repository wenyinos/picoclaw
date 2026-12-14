package agent

import (
	"strings"

	"github.com/sipeed/picoclaw/pkg/commands"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/proactive"
)

// SetProactiveSync installs or replaces the session mirror coordinator.
func (al *AgentLoop) SetProactiveSync(sync *proactive.SessionSync) {
	if al == nil {
		return
	}
	al.proactiveSync = sync
}

// UpdateProactiveSyncConfig hot-updates mirror switches without dropping
// existing bindings unless mirroring is disabled.
func (al *AgentLoop) UpdateProactiveSyncConfig(cfg config.ProactiveDeliveryConfig) {
	if al == nil || al.proactiveSync == nil {
		return
	}
	al.proactiveSync.UpdateConfig(cfg)
}

// mirrorProactiveUser optionally mirrors one user input to a bound target.
// Commands and system messages are never mirrored.
func (al *AgentLoop) mirrorProactiveUser(sessionKey, channel, chatID, text string) {
	if al == nil || al.proactiveSync == nil {
		return
	}
	text = strings.TrimSpace(text)
	if sessionKey == "" || text == "" || commands.HasCommandPrefix(text) {
		return
	}
	if err := al.proactiveSync.OnUserMessage(sessionKey, channel, chatID, text); err != nil {
		logger.DebugCF("proactive", "Failed to mirror user message", map[string]any{
			"session_key": sessionKey,
			"error":       err.Error(),
		})
	}
}

// finishProactiveTurn mirrors the final answer when the turn completes. A
// failed or stopped turn passes completed=false and is not mirrored.
func (al *AgentLoop) finishProactiveTurn(sessionKey, finalText string, completed bool) {
	if al == nil || al.proactiveSync == nil || sessionKey == "" {
		return
	}
	if strings.TrimSpace(finalText) == "" {
		return
	}
	if err := al.proactiveSync.OnTurnEnd(sessionKey, finalText, completed); err != nil {
		logger.DebugCF("proactive", "Failed to mirror final answer", map[string]any{
			"session_key": sessionKey,
			"error":       err.Error(),
		})
	}
}

// bindProactiveTarget binds the current session to a saved target.
func (al *AgentLoop) bindProactiveTarget(sessionKey, botID, targetID string) error {
	if al == nil || al.proactiveSync == nil {
		return ErrProactiveSyncUnavailable
	}
	return al.proactiveSync.BindSession(botID, targetID, sessionKey)
}

// unbindProactiveTarget removes any mirror binding for the session.
func (al *AgentLoop) unbindProactiveTarget(sessionKey string) {
	if al == nil || al.proactiveSync == nil {
		return
	}
	al.proactiveSync.UnbindSession(sessionKey)
}

// ErrProactiveSyncUnavailable is returned when no session mirror is wired.
var ErrProactiveSyncUnavailable = proactiveSyncUnavailableError{}

type proactiveSyncUnavailableError struct{}

func (proactiveSyncUnavailableError) Error() string {
	return "proactive session sync is not enabled"
}
