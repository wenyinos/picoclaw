package commands

import (
	"context"
	"strings"
)

func deliveryCommand() Definition {
	return Definition{
		Name:        "delivery",
		Description: "Bind this session to a proactive delivery target",
		Usage:       "/delivery bind <bot_id> <target_id> | /delivery unbind",
		DirectOnly:  true,
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil {
				return req.Reply(tr(req, "unavailable"))
			}
			args := strings.Fields(strings.TrimSpace(req.Text))
			if len(args) < 2 {
				return req.Reply(tr(req, "delivery.usage"))
			}
			switch strings.ToLower(args[1]) {
			case "bind":
				if len(args) < 4 {
					return req.Reply(tr(req, "delivery.bind_usage"))
				}
				if rt.BindProactive == nil {
					return req.Reply(tr(req, "unavailable"))
				}
				if err := rt.BindProactive(args[2], args[3]); err != nil {
					return req.Reply(tr(req, "delivery.failed", err.Error()))
				}
				return req.Reply(tr(req, "delivery.bound", args[2], args[3]))
			case "unbind":
				if rt.UnbindProactive == nil {
					return req.Reply(tr(req, "unavailable"))
				}
				rt.UnbindProactive()
				return req.Reply(tr(req, "delivery.unbound"))
			default:
				return req.Reply(tr(req, "delivery.usage"))
			}
		},
	}
}
