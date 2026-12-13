package commands

import (
	"context"
	"fmt"
	"strings"
)

func listMCPServersHandler() Handler {
	return func(ctx context.Context, req Request, rt *Runtime) error {
		if rt == nil || rt.ListMCPServers == nil {
			return req.Reply(tr(req, "unavailable"))
		}

		servers := rt.ListMCPServers(ctx)
		if len(servers) == 0 {
			return req.Reply(tr(req, "mcp.none"))
		}

		header := tr(req, "mcp.header")
		if rt.Config != nil && !rt.Config.Tools.IsToolEnabled("mcp") {
			header = tr(req, "mcp.header_disabled")
		}

		lines := make([]string, 0, len(servers)*5+1)
		lines = append(lines, header)
		for idx, server := range servers {
			if idx > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, fmt.Sprintf("- `%s`", server.Name))
			lines = append(lines, fmt.Sprintf("  %s: %s", tr(req, "mcp.enabled"), yesNoLocalized(req, server.Enabled)))
			lines = append(lines, fmt.Sprintf("  %s: %s", tr(req, "mcp.deferred"), yesNoLocalized(req, server.Deferred)))
			lines = append(lines, fmt.Sprintf("  %s: %s", tr(req, "mcp.connected"), yesNoLocalized(req, server.Connected)))
			if server.Connected {
				lines = append(lines, fmt.Sprintf("  %s: %d", tr(req, "mcp.active_tools"), server.ToolCount))
				continue
			}
			lines = append(lines, fmt.Sprintf("  %s: %s", tr(req, "mcp.active_tools"), tr(req, "mcp.unavailable")))
		}

		return req.Reply(strings.Join(lines, "\n"))
	}
}

func showMCPToolsHandler() Handler {
	return func(ctx context.Context, req Request, rt *Runtime) error {
		if rt == nil || rt.ListMCPTools == nil {
			return req.Reply(tr(req, "unavailable"))
		}

		serverName := nthToken(req.Text, 2)
		if serverName == "" {
			return req.Reply(tr(req, "mcp.usage"))
		}

		tools, err := rt.ListMCPTools(ctx, serverName)
		if err != nil {
			return req.Reply(err.Error())
		}
		if len(tools) == 0 {
			return req.Reply(tr(req, "mcp.no_tools", serverName))
		}

		lines := make([]string, 0, len(tools)*6+1)
		lines = append(lines, tr(req, "mcp.active_header", serverName))
		for idx, tool := range tools {
			if idx > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, fmt.Sprintf("- `%s`", tool.Name))
			lines = append(lines, fmt.Sprintf("  %s: %s", tr(req, "mcp.description"), tool.Description))
			if len(tool.Parameters) == 0 {
				lines = append(lines, "  "+tr(req, "mcp.parameters_none"))
				continue
			}

			lines = append(lines, "  "+tr(req, "mcp.parameters"))
			for _, param := range tool.Parameters {
				line := fmt.Sprintf("    - `%s`", param.Name)
				requiredLabel := tr(req, "mcp.required")
				if param.Type != "" {
					line += fmt.Sprintf(" (%s", param.Type)
					if param.Required {
						line += ", " + requiredLabel
					}
					line += ")"
				} else if param.Required {
					line += " (" + requiredLabel + ")"
				}
				if param.Description != "" {
					line += ": " + param.Description
				}
				lines = append(lines, line)
			}
		}

		return req.Reply(strings.Join(lines, "\n"))
	}
}

func yesNoLocalized(req Request, v bool) string {
	if v {
		return tr(req, "mcp.yes")
	}
	return tr(req, "mcp.no")
}
