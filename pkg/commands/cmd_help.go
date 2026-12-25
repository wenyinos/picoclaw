package commands

import (
	"context"
	"fmt"
	"strings"

	"github.com/sipeed/picoclaw/pkg/bottext"
)

func helpCommand() Definition {
	return Definition{
		Name:        "help",
		Description: "Show this help message",
		Usage:       "/help",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			var defs []Definition
			language := bottext.Normalize(req.Language)
			if rt != nil {
				if rt.Language != "" {
					language = bottext.Normalize(rt.Language)
				}
				if rt.ListDefinitions != nil {
					defs = rt.ListDefinitions()
				} else {
					defs = BuiltinDefinitions()
				}
			} else {
				defs = BuiltinDefinitions()
			}
			defs = FilterDefinitionsForChatType(defs, req.ChatType)
			return req.Reply(formatHelpMessage(defs, language))
		},
	}
}

func formatHelpMessage(defs []Definition, language string) string {
	if len(defs) == 0 {
		return bottext.T(language, "no.commands")
	}

	lines := make([]string, 0, len(defs)+1)
	lines = append(lines, bottext.T(language, "help.header"))
	for _, def := range defs {
		usage := def.EffectiveUsage()
		if usage == "" {
			usage = "/" + def.Name
		}
		desc := def.DescriptionFor(language)
		if desc == "" {
			desc = def.Name
		}
		lines = append(lines, fmt.Sprintf("%s - %s", usage, desc))
	}
	return strings.Join(lines, "\n")
}
