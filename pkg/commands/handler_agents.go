package commands

import (
	"context"
	"strings"
)

// agentsHandler returns a shared handler for both /show agents and /list agents.
func agentsHandler() Handler {
	return func(_ context.Context, req Request, rt *Runtime) error {
		if rt == nil || rt.ListAgentIDs == nil {
			return req.Reply(tr(req, "unavailable"))
		}
		ids := rt.ListAgentIDs()
		if len(ids) == 0 {
			return req.Reply(tr(req, "agents.none"))
		}
		return req.Reply(tr(req, "agents.list", strings.Join(ids, ", ")))
	}
}
