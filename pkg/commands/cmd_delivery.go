package commands

import (
	"context"
	"fmt"
	"strings"
)

func deliveryCommand() Definition {
	return Definition{
		Name:        "delivery",
		Description: "Bind this session to a proactive delivery target",
		Usage:       "/delivery bind <bot_id> <target_id> | /delivery unbind",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil {
				return req.Reply(unavailableMsg)
			}
			args := strings.Fields(strings.TrimSpace(req.Text))
			if len(args) < 2 {
				return req.Reply("Usage: /delivery bind <bot_id> <target_id> or /delivery unbind")
			}
			switch strings.ToLower(args[1]) {
			case "bind":
				if len(args) < 4 {
					return req.Reply("Usage: /delivery bind <bot_id> <target_id>")
				}
				if rt.BindProactive == nil {
					return req.Reply(unavailableMsg)
				}
				if err := rt.BindProactive(args[2], args[3]); err != nil {
					return req.Reply("Failed to bind delivery target: " + err.Error())
				}
				return req.Reply(fmt.Sprintf("Bound this session to %s/%s.", args[2], args[3]))
			case "unbind":
				if rt.UnbindProactive == nil {
					return req.Reply(unavailableMsg)
				}
				rt.UnbindProactive()
				return req.Reply("Delivery binding removed.")
			default:
				return req.Reply("Usage: /delivery bind <bot_id> <target_id> or /delivery unbind")
			}
		},
	}
}
