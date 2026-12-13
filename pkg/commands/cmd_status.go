package commands

import (
	"context"
	"strings"
)

func statusCommand() Definition {
	return Definition{
		Name:        "status",
		Description: "Show bot, model, session and task status",
		Usage:       "/status",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil {
				return req.Reply(tr(req, "unavailable"))
			}
			var b strings.Builder
			b.WriteString(tr(req, "status.header") + "\n")
			if rt.GetVersion != nil {
				b.WriteString(tr(req, "status.version", rt.GetVersion()) + "\n")
			}
			if rt.GetModelInfo != nil {
				name, provider := rt.GetModelInfo()
				if name != "" {
					if provider != "" {
						b.WriteString(tr(req, "status.model", name, provider) + "\n")
					} else {
						b.WriteString(tr(req, "status.model_plain", name) + "\n")
					}
				}
			}
			if rt.GetSessionInfo != nil {
				info := rt.GetSessionInfo()
				if info.Key != "" {
					b.WriteString(tr(req, "status.session", info.Key) + "\n")
					if info.Title != "" {
						b.WriteString(tr(req, "status.title", info.Title) + "\n")
					}
					b.WriteString(tr(req, "status.messages", info.Messages) + "\n")
				}
			}
			if rt.GetWorkspace != nil {
				current, _ := rt.GetWorkspace()
				if current != "" {
					b.WriteString(tr(req, "status.workspace", current) + "\n")
				}
			}
			if rt.GetActiveTurn != nil {
				if rt.GetActiveTurn() != nil {
					b.WriteString(tr(req, "status.task_running") + "\n")
				} else {
					b.WriteString(tr(req, "status.task_idle") + "\n")
				}
			}
			if rt.GetContextStats != nil {
				if stats := rt.GetContextStats(); stats != nil {
					b.WriteString(tr(req, "status.context", stats.UsedTokens, stats.TotalTokens, stats.UsedPercent))
				}
			}
			return req.Reply(strings.TrimRight(b.String(), "\n"))
		},
	}
}
