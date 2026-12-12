package commands

import (
	"context"
	"fmt"
	"strings"
)

func batchCommand() Definition {
	return Definition{
		Name:        "batch",
		Description: "Start collecting up to 10 text messages (private chats)",
		Usage:       "/batch",
		Handler: func(_ context.Context, req Request, _ *Runtime) error {
			return req.Reply("Start batch input with /batch in a private chat, then send up to 10 text messages and use /send to submit them together.")
		},
	}
}

func sendCommand() Definition {
	return Definition{
		Name:        "send",
		Description: "Submit the collected batch messages",
		Usage:       "/send",
		Handler: func(_ context.Context, req Request, _ *Runtime) error {
			return req.Reply("There is no active batch input. Start one with /batch.")
		},
	}
}

func cancelCommand() Definition {
	return Definition{
		Name:        "cancel",
		Description: "Cancel batch input and discard collected messages",
		Usage:       "/cancel",
		Handler: func(_ context.Context, req Request, _ *Runtime) error {
			return req.Reply("There is no active batch input.")
		},
	}
}

func menuCommand() Definition {
	return Definition{
		Name:        "menu",
		Aliases:     []string{"m"},
		Description: "Show the command menu",
		Usage:       "/menu",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.ListDefinitions == nil {
				return req.Reply(unavailableMsg)
			}
			defs := rt.ListDefinitions()
			var b strings.Builder
			b.WriteString("Commands:\n")
			for _, def := range defs {
				b.WriteString(fmt.Sprintf("/%s - %s\n", def.Name, def.Description))
			}
			return req.Reply(strings.TrimRight(b.String(), "\n"))
		},
	}
}

func permissionCommand() Definition {
	return Definition{
		Name:        "permission",
		Aliases:     []string{"permissionlist"},
		Description: "Show the permission model for this chat",
		Usage:       "/permission",
		Handler: func(_ context.Context, req Request, _ *Runtime) error {
			return req.Reply("This runtime enforces per-tool private/group chat scopes and channel allowlists. Per-session permission profiles are not available.")
		},
	}
}
