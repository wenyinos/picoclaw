package commands

import (
	"context"
	"fmt"
	"strings"
)

func workspaceCommand() Definition {
	return Definition{
		Name:        "workspace",
		Aliases:     []string{"workspaces", "ws", "wsl"},
		Description: "List or switch the agent workspace",
		Usage:       "/workspace [name]",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.GetWorkspace == nil {
				return req.Reply(unavailableMsg)
			}
			current, available := rt.GetWorkspace()
			arg := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(req.Text), nthToken(req.Text, 0)))
			if arg == "" {
				var b strings.Builder
				b.WriteString("Workspace: " + current + "\n")
				if len(available) > 1 {
					b.WriteString("Available:\n")
					for _, name := range available {
						marker := " "
						if name == current {
							marker = "*"
						}
						b.WriteString(fmt.Sprintf("%s %s\n", marker, name))
					}
				}
				return req.Reply(strings.TrimRight(b.String(), "\n"))
			}
			if rt.SwitchWorkspace == nil {
				return req.Reply(unavailableMsg)
			}
			if err := rt.SwitchWorkspace(arg); err != nil {
				return req.Reply("Failed to switch workspace: " + err.Error())
			}
			return req.Reply("Switched workspace to " + arg + ".")
		},
	}
}
