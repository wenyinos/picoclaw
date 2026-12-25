package commands

import (
	"context"
	"fmt"
	"strings"
)

func modelCommand() Definition {
	return Definition{
		Name:        "model",
		Aliases:     []string{"models"},
		Description: "List or switch the model for the current session",
		Usage:       "/model [name]",
		DirectOnly:  true,
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil {
				return req.Reply(tr(req, "unavailable"))
			}
			value := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(req.Text), nthToken(req.Text, 0)))
			if value == "" {
				if rt.ListModels == nil {
					return req.Reply(tr(req, "unavailable"))
				}
				models := rt.ListModels()
				if len(models) == 0 {
					return req.Reply(tr(req, "model.none"))
				}
				var b strings.Builder
				b.WriteString(tr(req, "model.header") + "\n")
				for i, m := range models {
					marker := " "
					if m.Current {
						marker = "*"
					}
					if m.Provider != "" {
						b.WriteString(fmt.Sprintf("%s %d. %s (%s)\n", marker, i+1, m.Name, m.Provider))
					} else {
						b.WriteString(fmt.Sprintf("%s %d. %s\n", marker, i+1, m.Name))
					}
				}
				return req.Reply(strings.TrimRight(b.String(), "\n"))
			}
			if rt.SwitchModel == nil {
				return req.Reply(tr(req, "unavailable"))
			}
			oldModel, err := rt.SwitchModel(value)
			if err != nil {
				return req.Reply(err.Error())
			}
			return req.Reply(tr(req, "model.switched", oldModel, value))
		},
	}
}

func reasoningCommand() Definition {
	return Definition{
		Name:        "reasoning",
		Aliases:     []string{"reasonings", "reasoninglist"},
		Description: "Show model reasoning settings",
		Usage:       "/reasoning",
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil || rt.GetModelInfo == nil {
				return req.Reply(tr(req, "unavailable"))
			}
			name, provider := rt.GetModelInfo()
			if name == "" {
				return req.Reply(tr(req, "model.none_active"))
			}
			if provider != "" {
				return req.Reply(tr(req, "model.info", name, provider))
			}
			return req.Reply(tr(req, "model.info_plain", name))
		},
	}
}
