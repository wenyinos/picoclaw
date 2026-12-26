package commands

import (
	"context"
	"fmt"
	"strings"
)

func whoamiCommand() Definition {
	return Definition{
		Name:        "whoami",
		Description: "Show your resolved identity, session key, and memory domain",
		Usage:       "/whoami",
		DirectOnly:  false,
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			info := WhoamiInfo{
				Channel:  strings.TrimSpace(req.Channel),
				ChatID:   strings.TrimSpace(req.ChatID),
				ChatType: strings.TrimSpace(req.ChatType),
				SenderID: strings.TrimSpace(req.SenderID),
			}
			if rt != nil && rt.GetWhoami != nil {
				info = rt.GetWhoami(req)
			}
			fallback := func(v string) string {
				if strings.TrimSpace(v) == "" {
					return "(none)"
				}
				return v
			}
			lines := []string{
				fmt.Sprintf("Channel: %s", fallback(info.Channel)),
				fmt.Sprintf("ChatID: %s", fallback(info.ChatID)),
				fmt.Sprintf("ChatType: %s", fallback(info.ChatType)),
				fmt.Sprintf("SenderID: %s", fallback(info.SenderID)),
				fmt.Sprintf("CanonicalID: %s", fallback(info.CanonicalID)),
				fmt.Sprintf("LinkedIdentity: %s", fallback(info.LinkedIdentity)),
				fmt.Sprintf("SessionKey: %s", fallback(info.SessionKey)),
				fmt.Sprintf("DomainID: %s", fallback(info.DomainID)),
			}
			return req.Reply(strings.Join(lines, "\n"))
		},
	}
}
