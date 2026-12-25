package commands

import (
	"context"
	"fmt"
	"strings"

	"github.com/sipeed/picoclaw/pkg/bottext"
)

func batchCommand() Definition {
	return Definition{
		Name:        "batch",
		Description: "Start collecting up to 10 text messages (private chats)",
		Usage:       "/batch",
		DirectOnly:  true,
		Handler: func(_ context.Context, req Request, _ *Runtime) error {
			return req.Reply(tr(req, "batch.start"))
		},
	}
}

func sendCommand() Definition {
	return Definition{
		Name:        "send",
		Description: "Submit the collected batch messages",
		Usage:       "/send",
		DirectOnly:  true,
		Handler: func(_ context.Context, req Request, _ *Runtime) error {
			return req.Reply(tr(req, "batch.none"))
		},
	}
}

func cancelCommand() Definition {
	return Definition{
		Name:        "cancel",
		Description: "Cancel batch input and discard collected messages",
		Usage:       "/cancel",
		DirectOnly:  true,
		Handler: func(_ context.Context, req Request, _ *Runtime) error {
			return req.Reply(tr(req, "batch.none_short"))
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
				return req.Reply(tr(req, "unavailable"))
			}
			defs := FilterDefinitionsForChatType(rt.ListDefinitions(), req.ChatType)
			language := bottext.Normalize(rt.Language)
			var b strings.Builder
			b.WriteString(bottext.T(language, "menu.header"))
			b.WriteString("\n")
			for _, def := range defs {
				b.WriteString(fmt.Sprintf("/%s - %s\n", def.Name, def.DescriptionFor(language)))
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
			return req.Reply(tr(req, "permission.info"))
		},
	}
}
