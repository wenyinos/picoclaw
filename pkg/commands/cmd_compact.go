package commands

import "context"

func compactCommand() Definition {
	return Definition{
		Name:        "compact",
		Description: "Compress the current session context",
		Usage:       "/compact",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.Compact == nil {
				return req.Reply(tr(req, "unavailable"))
			}
			if err := rt.Compact(); err != nil {
				return req.Reply(tr(req, "compact.failed", err.Error()))
			}
			return req.Reply(tr(req, "compact.done"))
		},
	}
}
