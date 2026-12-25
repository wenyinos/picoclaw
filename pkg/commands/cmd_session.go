package commands

import (
	"context"
	"fmt"
	"strings"

	"github.com/sipeed/picoclaw/pkg/bottext"
)

func sessionCommand() Definition {
	return Definition{
		Name:        "session",
		Aliases:     []string{"sessions", "sessionlist"},
		Description: "List sessions or bind this chat to one",
		Usage:       "/session [id]",
		DirectOnly:  true,
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil {
				return req.Reply(tr(req, "unavailable"))
			}
			language := bottext.Normalize(req.Language)
			arg := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(req.Text), nthToken(req.Text, 0)))
			if arg != "" && arg != "--all" {
				if rt.BindSession == nil {
					return req.Reply(bottext.T(language, "unavailable"))
				}
				if err := rt.BindSession(arg); err != nil {
					return req.Reply(bottext.T(language, "session.bind_failed", err.Error()))
				}
				return req.Reply(bottext.T(language, "session.bound", arg))
			}
			if rt.ListSessions == nil {
				return req.Reply(bottext.T(language, "unavailable"))
			}
			sessions := rt.ListSessions()
			if len(sessions) == 0 {
				return req.Reply(bottext.T(language, "session.empty"))
			}
			var b strings.Builder
			b.WriteString(bottext.T(language, "session.header"))
			b.WriteString("\n")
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
				b.WriteString(
					fmt.Sprintf("%s %s%s\n", marker, title, bottext.T(language, "session.messages", s.Messages)),
				)
			}
			if len(sessions) > limit {
				b.WriteString(bottext.T(language, "session.more", len(sessions)-limit))
				b.WriteString("\n")
			}
			b.WriteString(bottext.T(language, "session.hint"))
			return req.Reply(b.String())
		},
	}
}
