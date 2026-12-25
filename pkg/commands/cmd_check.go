package commands

import (
	"context"
)

func checkCommand() Definition {
	return Definition{
		Name:        "check",
		Description: "Check channel availability",
		DirectOnly:  true,
		SubCommands: []SubCommand{
			{
				Name:        "channel",
				Description: "Check if a channel is available",
				ArgsUsage:   "<name>",
				Handler: func(_ context.Context, req Request, rt *Runtime) error {
					if rt == nil || rt.SwitchChannel == nil {
						return req.Reply(tr(req, "unavailable"))
					}
					value := nthToken(req.Text, 2)
					if value == "" {
						return req.Reply(tr(req, "check.usage"))
					}
					if err := rt.SwitchChannel(value); err != nil {
						return req.Reply(err.Error())
					}
					return req.Reply(tr(req, "check.available", value))
				},
			},
		},
	}
}
