package commands

import "context"

func compactCommand() Definition {
	return Definition{
		Name:        "compact",
		Description: "Compress the current session context",
		Usage:       "/compact",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.Compact == nil {
				return req.Reply(unavailableMsg)
			}
			if err := rt.Compact(); err != nil {
				return req.Reply("Failed to compact context: " + err.Error())
			}
			return req.Reply("Context compaction requested.")
		},
	}
}
