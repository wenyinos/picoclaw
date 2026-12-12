package commands

import (
	"context"
	"fmt"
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
				return req.Reply(unavailableMsg)
			}
			title := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(req.Text), nthToken(req.Text, 0)))
			if _, err := rt.NewSession(title); err != nil {
				return req.Reply("Failed to start a new session: " + err.Error())
			}
			if title != "" {
				return req.Reply(fmt.Sprintf("Started a new session %q.", title))
			}
			return req.Reply("Started a new session.")
		},
	}
}
