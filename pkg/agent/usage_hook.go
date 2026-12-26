package agent

import (
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/providers"
	"github.com/sipeed/picoclaw/pkg/usage"
)

var (
	// ErrTokenBudgetExceeded is returned when a turn or subturn exhausts its configured token budget.
	ErrTokenBudgetExceeded = errors.New("token budget exceeded for this turn")
	// ErrDailyTokenBudgetExceeded is returned when daily token usage reaches the configured limit.
	ErrDailyTokenBudgetExceeded = errors.New("daily token budget exceeded")
)

// SetUsageLedger attaches or replaces the standalone token usage ledger on the AgentLoop.
func (al *AgentLoop) SetUsageLedger(ledger *usage.Ledger) {
	if al == nil {
		return
	}
	al.mu.Lock()
	al.usageLedger = ledger
	al.mu.Unlock()
}

// UsageLedger returns the current standalone token usage ledger, or nil if unset.
func (al *AgentLoop) UsageLedger() *usage.Ledger {
	if al == nil {
		return nil
	}
	al.mu.RLock()
	defer al.mu.RUnlock()
	return al.usageLedger
}

func (al *AgentLoop) checkDailyTokenBudget() error {
	if al == nil {
		return nil
	}
	cfg := al.GetConfig()
	if cfg == nil || !cfg.UsageBudget.Enabled || cfg.UsageBudget.DailyTokenLimit <= 0 {
		return nil
	}
	ledger := al.UsageLedger()
	if ledger == nil {
		return nil
	}
	used := ledger.DailyTotal()
	if used >= cfg.UsageBudget.DailyTokenLimit {
		return fmt.Errorf(
			"%w (%d / %d tokens)",
			ErrDailyTokenBudgetExceeded,
			used,
			cfg.UsageBudget.DailyTokenLimit,
		)
	}
	return nil
}

func (al *AgentLoop) checkTurnBudgets(ts *turnState) error {
	if err := al.checkDailyTokenBudget(); err != nil {
		return err
	}
	if err := ts.checkTokenBudget(); err != nil {
		return err
	}
	return nil
}

func (al *AgentLoop) recordTokenUsage(
	providerName, model, agentID, channel, sessionKey, purpose string,
	resp *providers.LLMResponse,
) {
	if al == nil || resp == nil || resp.Usage == nil {
		return
	}
	al.recordUsageInfo(providerName, model, agentID, channel, sessionKey, purpose, resp.Usage)
}

func (al *AgentLoop) recordUsageInfo(
	providerName, model, agentID, channel, sessionKey, purpose string,
	info *providers.UsageInfo,
) {
	if al == nil || info == nil {
		return
	}
	ledger := al.UsageLedger()
	if ledger == nil {
		return
	}
	total := info.TotalTokens
	if total <= 0 {
		total = info.PromptTokens + info.CompletionTokens
	}
	if total <= 0 && info.PromptTokens <= 0 && info.CompletionTokens <= 0 {
		return
	}
	ledger.Record(usage.Record{
		Provider:            strings.TrimSpace(providerName),
		Model:               strings.TrimSpace(model),
		AgentID:             strings.TrimSpace(agentID),
		Channel:             strings.TrimSpace(channel),
		SessionKey:          strings.TrimSpace(sessionKey),
		Purpose:             strings.TrimSpace(purpose),
		PromptTokens:        info.PromptTokens,
		CompletionTokens:    info.CompletionTokens,
		TotalTokens:         total,
		CacheReadTokens:     info.CachedPromptTokens(),
		CacheCreationTokens: usageCacheCreationTokens(info),
	})
}

func usageCacheCreationTokens(info *providers.UsageInfo) int {
	if info == nil {
		return 0
	}
	if info.PromptTokensDetails != nil && info.PromptTokensDetails.CacheCreationTokens > 0 {
		return info.PromptTokensDetails.CacheCreationTokens
	}
	if info.InputTokensDetails != nil && info.InputTokensDetails.CacheCreationTokens > 0 {
		return info.InputTokensDetails.CacheCreationTokens
	}
	return 0
}

func (al *AgentLoop) recordTurnLLMUsage(
	ts *turnState,
	providerName, model, purpose string,
	resp *providers.LLMResponse,
) {
	if resp == nil || resp.Usage == nil {
		return
	}
	agentID := ""
	channel := ""
	sessionKey := ""
	if ts != nil {
		ts.SetLastUsage(resp.Usage)
		agentID = ts.agentID
		channel = ts.channel
		sessionKey = ts.sessionKey
		used := int64(resp.Usage.TotalTokens)
		if used <= 0 {
			used = int64(resp.Usage.PromptTokens + resp.Usage.CompletionTokens)
		}
		if remaining, exceeded := ts.consumeTokenBudget(used); exceeded {
			logger.WarnCF("agent", "Turn token budget exhausted", map[string]any{
				"agent_id":    agentID,
				"session_key": sessionKey,
				"model":       model,
				"used_tokens": used,
				"remaining":   remaining,
			})
		}
	}
	if al != nil {
		al.recordUsageInfo(providerName, model, agentID, channel, sessionKey, purpose, resp.Usage)
	}
}

func (ts *turnState) checkTokenBudget() error {
	if ts == nil || ts.tokenBudget == nil {
		return nil
	}
	if remaining := ts.tokenBudget.Load(); remaining <= 0 {
		return fmt.Errorf("%w (remaining: %d)", ErrTokenBudgetExceeded, remaining)
	}
	return nil
}

func (ts *turnState) consumeTokenBudget(tokens int64) (remaining int64, exceeded bool) {
	if ts == nil || ts.tokenBudget == nil || tokens <= 0 {
		return 0, false
	}
	rem := ts.tokenBudget.Add(-tokens)
	return rem, rem <= 0
}

func initTurnTokenBudget(ts *turnState, cfg *config.Config) {
	if ts == nil || cfg == nil || !cfg.UsageBudget.Enabled || cfg.UsageBudget.PerTurnTokenLimit <= 0 {
		return
	}
	if ts.tokenBudget != nil {
		return
	}
	budget := &atomic.Int64{}
	budget.Store(cfg.UsageBudget.PerTurnTokenLimit)
	ts.tokenBudget = budget
}
