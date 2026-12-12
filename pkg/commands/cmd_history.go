package commands

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

func historyCommand() Definition {
	return Definition{
		Name:        "history",
		Description: "Show recent messages in the current session",
		Usage:       "/history [count]",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.GetHistory == nil {
				return req.Reply(unavailableMsg)
			}
			limit := 3
			if arg := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(req.Text), nthToken(req.Text, 0))); arg != "" {
				n, err := strconv.Atoi(arg)
				if err != nil || n <= 0 {
					return req.Reply("Usage: /history [count] (1-5)")
				}
				limit = n
			}
			if limit > 5 {
				limit = 5
			}
			text, err := rt.GetHistory(limit)
			if err != nil {
				return req.Reply("Failed to read history: " + err.Error())
			}
			if strings.TrimSpace(text) == "" {
				return req.Reply("No history for this session yet.")
			}
			return req.Reply(fmt.Sprintf("Recent history (%d messages):\n%s", limit, text))
		},
	}
}
