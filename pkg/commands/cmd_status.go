package commands

import (
	"context"
	"fmt"
	"strings"
)

func statusCommand() Definition {
	return Definition{
		Name:        "status",
		Description: "Show bot, model, session and task status",
		Usage:       "/status",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil {
				return req.Reply(unavailableMsg)
			}
			var b strings.Builder
			b.WriteString("Status\n")
			if rt.GetVersion != nil {
				b.WriteString("Version: " + rt.GetVersion() + "\n")
			}
			if rt.GetModelInfo != nil {
				name, provider := rt.GetModelInfo()
				if name != "" {
					if provider != "" {
						b.WriteString(fmt.Sprintf("Model: %s (%s)\n", name, provider))
					} else {
						b.WriteString("Model: " + name + "\n")
					}
				}
			}
			if rt.GetSessionInfo != nil {
				info := rt.GetSessionInfo()
				if info.Key != "" {
					b.WriteString("Session: " + info.Key + "\n")
					if info.Title != "" {
						b.WriteString("Title: " + info.Title + "\n")
					}
					b.WriteString(fmt.Sprintf("Messages: %d\n", info.Messages))
				}
			}
			if rt.GetWorkspace != nil {
				current, _ := rt.GetWorkspace()
				if current != "" {
					b.WriteString("Workspace: " + current + "\n")
				}
			}
			if rt.GetActiveTurn != nil {
				if rt.GetActiveTurn() != nil {
					b.WriteString("Task: running\n")
				} else {
					b.WriteString("Task: idle\n")
				}
			}
			if rt.GetContextStats != nil {
				if stats := rt.GetContextStats(); stats != nil {
					b.WriteString(fmt.Sprintf("Context: ~%d / %d tokens (%d%%)", stats.UsedTokens, stats.TotalTokens, stats.UsedPercent))
				}
			}
			return req.Reply(strings.TrimRight(b.String(), "\n"))
		},
	}
}
