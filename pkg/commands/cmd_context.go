package commands

import (
	"context"

	"github.com/sipeed/picoclaw/pkg/bottext"
)

func contextCommand() Definition {
	return Definition{
		Name:        "context",
		Description: "Show current session context and token usage",
		Usage:       "/context",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.GetContextStats == nil {
				return req.Reply(tr(req, "unavailable"))
			}
			stats := rt.GetContextStats()
			if stats == nil {
				return req.Reply(tr(req, "context.none"))
			}
			return req.Reply(formatContextStats(stats, req.Language))
		},
	}
}

func formatContextStats(s *ContextStats, language string) string {
	remaining := s.CompressAtTokens - s.UsedTokens
	if remaining < 0 {
		remaining = 0
	}
	usedWindowPercent := s.UsedTokens * 100 / max(s.TotalTokens, 1)
	return bottext.T(
		language,
		"context.usage",
		s.MessageCount,
		s.UsedTokens,
		s.TotalTokens,
		usedWindowPercent,
		s.HistoryTokens,
		s.CompressAtTokens,
		s.SummarizeAtTokens,
		s.UsedPercent,
		remaining,
	)
}
