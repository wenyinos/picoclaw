package commands

import (
	"context"
	"strings"
)

func newCommand() Definition {
	return Definition{
		Name:        "new",
		Aliases:     []string{"reset"},
		Description: "Start a new session for this chat",
		Usage:       "/new [title]",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.NewSession == nil {
				return req.Reply(tr(req, "unavailable"))
			}
			title := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(req.Text), nthToken(req.Text, 0)))
			if _, err := rt.NewSession(title); err != nil {
				return req.Reply(tr(req, "new.failed", err.Error()))
			}
			if title != "" {
				return req.Reply(tr(req, "new.started_title", title))
			}
			return req.Reply(tr(req, "new.started"))
		},
	}
}
