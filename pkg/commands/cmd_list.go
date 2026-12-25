package commands

import (
	"context"
	"strings"
)

func listCommand() Definition {
	return Definition{
		Name:        "list",
		Description: "List available options",
		DirectOnly:  true,
		SubCommands: []SubCommand{
			{
				Name:        "models",
				Description: "Configured models",
				Handler: func(_ context.Context, req Request, rt *Runtime) error {
					if rt == nil || rt.GetModelInfo == nil {
						return req.Reply(tr(req, "unavailable"))
					}
					name, provider := rt.GetModelInfo()
					if provider == "" {
						provider = "configured default"
					}
					return req.Reply(tr(req, "list.model", name, provider))
				},
			},
			{
				Name:        "channels",
				Description: "Enabled channels",
				Handler: func(_ context.Context, req Request, rt *Runtime) error {
					if rt == nil || rt.GetEnabledChannels == nil {
						return req.Reply(tr(req, "unavailable"))
					}
					enabled := rt.GetEnabledChannels()
					if len(enabled) == 0 {
						return req.Reply(tr(req, "list.no_channels"))
					}
					return req.Reply(tr(req, "list.channels", strings.Join(enabled, "\n- ")))
				},
			},
			{
				Name:        "agents",
				Description: "Registered agents",
				Handler:     agentsHandler(),
			},
			{
				Name:        "skills",
				Description: "Installed skills",
				Handler: func(_ context.Context, req Request, rt *Runtime) error {
					if rt == nil || rt.ListSkillNames == nil {
						return req.Reply(tr(req, "unavailable"))
					}
					names := rt.ListSkillNames()
					if len(names) == 0 {
						return req.Reply(tr(req, "list.no_skills"))
					}
					return req.Reply(tr(req, "list.skills", strings.Join(names, "\n- ")))
				},
			},
			{
				Name:        "mcp",
				Description: "Configured MCP servers",
				Handler:     listMCPServersHandler(),
			},
		},
	}
}
