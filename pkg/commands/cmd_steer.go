package commands

import (
	"context"
	"strings"
)

func steerCommand() Definition {
	return Definition{
		Name:        "steer",
		Description: "Add an instruction to the running task",
		Usage:       "/steer <instruction>",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.Steer == nil {
				return req.Reply(unavailableMsg)
			}
			text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(req.Text), nthToken(req.Text, 0)))
			if text == "" {
				return req.Reply("Usage: /steer <instruction>")
			}
			if err := rt.Steer(text); err != nil {
				return req.Reply("Failed to steer task: " + err.Error())
			}
			return req.Reply("Instruction submitted. The agent will read it at the next step.")
		},
	}
}
