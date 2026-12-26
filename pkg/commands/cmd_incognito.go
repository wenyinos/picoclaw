package commands

import (
	"context"
	"strings"
)

func incognitoCommand() Definition {
	return Definition{
		Name:        "incognito",
		Description: "Toggle or inspect incognito mode for the current session",
		Usage:       "/incognito [on|off|status]",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.GetIncognito == nil || rt.SetIncognito == nil {
				return req.Reply(tr(req, "unavailable"))
			}

			arg := ""
			parts := strings.Fields(strings.TrimSpace(req.Text))
			if len(parts) >= 2 {
				arg = strings.ToLower(strings.TrimSpace(parts[1]))
			}

			switch arg {
			case "", "status":
				if rt.GetIncognito() {
					return req.Reply("Incognito mode is ON for this session. Resets to OFF on restart.")
				}
				return req.Reply("Incognito mode is OFF for this session.")
			case "on", "enable", "true":
				if err := rt.SetIncognito(true); err != nil {
					return err
				}
				return req.Reply(
					"Incognito mode enabled for this session. " +
						"History and memory writes are skipped until disabled or restart.",
				)
			case "off", "disable", "false":
				if err := rt.SetIncognito(false); err != nil {
					return err
				}
				return req.Reply("Incognito mode disabled for this session.")
			default:
				return req.Reply("Usage: /incognito [on|off|status]")
			}
		},
	}
}
