package commands

import "context"

func versionCommand() Definition {
	return Definition{
		Name:        "version",
		Description: "Show the running PicoClaw version",
		Usage:       "/version",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.GetVersion == nil {
				return req.Reply(tr(req, "unavailable"))
			}
			return req.Reply(rt.GetVersion())
		},
	}
}
