package commands

import "context"

func reloadCommand() Definition {
	return Definition{
		Name:        "reload",
		Description: "Reload the configuration file",
		Usage:       "/reload",
		DirectOnly:  true,
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.ReloadConfig == nil {
				return req.Reply(tr(req, "unavailable"))
			}
			if err := rt.ReloadConfig(); err != nil {
				return req.Reply(tr(req, "reload.failed", err.Error()))
			}
			return req.Reply(tr(req, "reload.done"))
		},
	}
}
