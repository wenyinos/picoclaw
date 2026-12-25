package commands

import (
	"context"
)

// TurnInfo is a mirrored struct from agent.TurnInfo to avoid circular dependencies.
type TurnInfo struct {
	TurnID       string
	ParentTurnID string
	Depth        int
	ChildTurnIDs []string
	IsFinished   bool
}

func subagentsCommand() Definition {
	return Definition{
		Name:        "subagents",
		Description: "Show running subagents and task tree",
		DirectOnly:  true,
		Handler: func(ctx context.Context, req Request, rt *Runtime) error {
			getTurnFn := rt.GetActiveTurn
			if getTurnFn == nil {
				return req.Reply(tr(req, "subagents.unsupported"))
			}

			turnRaw := getTurnFn()
			if turnRaw == nil {
				return req.Reply(tr(req, "subagents.none"))
			}

			if treeStr, ok := turnRaw.(string); ok {
				if treeStr == "" {
					return req.Reply(tr(req, "subagents.none"))
				}
				return req.Reply(tr(req, "subagents.tree", treeStr))
			}

			return req.Reply(tr(req, "subagents.list", turnRaw))
		},
	}
}
