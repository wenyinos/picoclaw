package commands

import (
	"context"
	"fmt"
	"strings"
)

func sessionCommand() Definition {
	return Definition{
		Name:        "session",
		Aliases:     []string{"sessions", "sessionlist"},
		Description: "List sessions or bind this chat to one",
		Usage:       "/session [id]",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil {
				return req.Reply(unavailableMsg)
			}
			arg := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(req.Text), nthToken(req.Text, 0)))
			if arg != "" && arg != "--all" {
				if rt.BindSession == nil {
					return req.Reply(unavailableMsg)
				}
				if err := rt.BindSession(arg); err != nil {
					return req.Reply("Failed to bind session: " + err.Error())
				}
				return req.Reply("This chat is now bound to session " + arg + ".")
			}
			if rt.ListSessions == nil {
				return req.Reply(unavailableMsg)
			}
			sessions := rt.ListSessions()
			if len(sessions) == 0 {
				return req.Reply("No sessions found.")
			}
			var b strings.Builder
			b.WriteString("Sessions:\n")
			limit := len(sessions)
			if limit > 30 {
				limit = 30
			}
			for i := 0; i < limit; i++ {
				s := sessions[i]
				marker := " "
				if s.Current {
					marker = "*"
				}
				title := s.Title
				if title == "" {
					title = s.Key
				}
				b.WriteString(fmt.Sprintf("%s %s (%d messages)\n", marker, title, s.Messages))
			}
			if len(sessions) > limit {
				b.WriteString(fmt.Sprintf("... and %d more\n", len(sessions)-limit))
			}
			b.WriteString("Use /session <id> to bind this chat.")
			return req.Reply(b.String())
		},
	}
}
