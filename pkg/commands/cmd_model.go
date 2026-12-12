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
		Handler: func(_ context.Context, req Request, rt *Runtime) error {
			if rt == nil {
				return req.Reply(unavailableMsg)
			}
			value := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(req.Text), nthToken(req.Text, 0)))
			if value == "" {
				if rt.ListModels == nil {
					return req.Reply(unavailableMsg)
				}
				models := rt.ListModels()
				if len(models) == 0 {
					return req.Reply("No models configured.")
				}
				var b strings.Builder
				b.WriteString("Models:\n")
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
				return req.Reply(unavailableMsg)
			}
			oldModel, err := rt.SwitchModel(value)
			if err != nil {
				return req.Reply(err.Error())
			}
			return req.Reply(fmt.Sprintf("Switched model from %s to %s.", oldModel, value))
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
				return req.Reply(unavailableMsg)
			}
			name, provider := rt.GetModelInfo()
			if name == "" {
				return req.Reply("No model is active.")
			}
			if provider != "" {
				return req.Reply(fmt.Sprintf("Model %s (%s). This runtime does not expose separate reasoning levels.", name, provider))
			}
			return req.Reply(fmt.Sprintf("Model %s. This runtime does not expose separate reasoning levels.", name))
		},
	}
}
