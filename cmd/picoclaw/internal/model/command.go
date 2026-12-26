package model

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/sipeed/picoclaw/cmd/picoclaw/internal"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/providers"
)

// LocalModel is a special model name that indicates that the model is local and with or without api_key.
const LocalModel = "local-model"

func NewModelCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "model [model_name]",
		Short: "Show or change the default model",
		Long: `Show or change the default model configuration.

If no argument is provided, shows the current default model.
If a model name is provided, sets it as the default model.

To onboard a model from a custom OpenAI-compatible endpoint (fetch the
available list online and pick one), use the 'add' subcommand:

  picoclaw model add --help

Examples:
  picoclaw model                    # Show current default model
  picoclaw model gpt-5.2           # Set gpt-5.2 as default
  picoclaw model claude-sonnet-4.6 # Set claude-sonnet-4.6 as default
  picoclaw model local-model       # Set local VLLM server as default
  picoclaw model add -b URL -k KEY # Add a model from a custom endpoint

Note: 'local-model' is a special value for using a local VLLM server
(running at localhost:8000 by default) which does not require an API key.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			configPath := internal.GetConfigPath()

			// Load current config
			cfg, err := config.LoadConfig(configPath)
			if err != nil {
				return fmt.Errorf("failed to load config: %w", err)
			}

			if len(args) == 0 {
				// Show current default model
				showCurrentModel(cfg)
				return nil
			}

			// Set new default model
			modelName := args[0]
			return setDefaultModel(configPath, cfg, modelName)
		},
	}

	cmd.AddCommand(
		newAddCommand(),
		newTestCommand(),
		newRemoveCommand(),
	)

	return cmd
}

func showCurrentModel(cfg *config.Config) {
	defaultModel := cfg.Agents.Defaults.ModelName

	if defaultModel == "" {
		fmt.Println("No default model is currently set.")
		fmt.Println("\nAvailable models in your config:")
		listAvailableModels(cfg)
	} else {
		fmt.Printf("Current default model: %s\n", defaultModel)
		fmt.Println("\nAvailable models in your config:")
		listAvailableModels(cfg)
	}

	fmt.Println("\nTip: 'picoclaw model add -b URL -k KEY' adds a model from a custom")
	fmt.Println("     OpenAI-compatible endpoint (see 'picoclaw model add --help').")
}

func listAvailableModels(cfg *config.Config) {
	if len(cfg.ModelList) == 0 {
		fmt.Println("  No models configured in model_list")
		return
	}

	defaultModel := cfg.Agents.Defaults.ModelName

	for _, model := range cfg.ModelList {
		marker := "  "
		if model.ModelName == defaultModel {
			marker = "> "
		}
		if !model.Enabled {
			continue
		}
		fmt.Printf("%s- %s (%s)\n", marker, model.ModelName, model.Model)
	}
}

func setDefaultModel(configPath string, cfg *config.Config, modelName string) error {
	// Validate that the model exists in model_list
	modelFound := false
	for _, model := range cfg.ModelList {
		if model.Enabled && model.ModelName == modelName {
			modelFound = true
			break
		}
	}

	if !modelFound && modelName != LocalModel {
		return fmt.Errorf("cannot found model '%s' in config", modelName)
	}

	// Update the default model inside the config write lock
	oldModel := cfg.Agents.Defaults.ModelName
	if err := config.UpdateConfig(context.Background(), configPath, func(latest *config.Config) error {
		if latest.Agents.Defaults.ModelName != "" {
			oldModel = latest.Agents.Defaults.ModelName
		}
		latest.Agents.Defaults.ModelName = modelName
		return nil
	}); err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}

	fmt.Printf("✓ Default model changed from '%s' to '%s'\n",
		formatModelName(oldModel), modelName)
	fmt.Println("\nThe new default model will be used for all agent interactions.")

	return nil
}

func formatModelName(name string) string {
	if name == "" {
		return "(none)"
	}
	return name
}

func newTestCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "test <name>",
		Short: "Probe connectivity for a configured model",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.LoadConfig(internal.GetConfigPath())
			if err != nil {
				return fmt.Errorf("failed to load config: %w", err)
			}
			name := args[0]
			res := providers.ProbeModel(cmd.Context(), cfg, name)
			if res.Success {
				fmt.Fprintf(cmd.OutOrStdout(), "[OK] %s (%s, %dms)\n", name, res.Status, res.LatencyMS)
				return nil
			}
			return fmt.Errorf("model probe failed for %q (%s): %s", name, res.Status, res.Error)
		},
	}
}

func newRemoveCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove a model from model_list and clean default/fallback references",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			configPath := internal.GetConfigPath()
			found := false
			if err := config.UpdateConfig(cmd.Context(), configPath, func(latest *config.Config) error {
				kept := make([]*config.ModelConfig, 0, len(latest.ModelList))
				for _, m := range latest.ModelList {
					if m != nil && m.ModelName == name {
						found = true
						continue
					}
					kept = append(kept, m)
				}
				if !found {
					return fmt.Errorf("model %q not found in model_list", name)
				}
				latest.ModelList = kept
				if latest.Agents.Defaults.ModelName == name {
					latest.Agents.Defaults.ModelName = ""
				}
				latest.Agents.Defaults.ModelFallbacks = filterStringSlice(latest.Agents.Defaults.ModelFallbacks, name)
				for i := range latest.Agents.List {
					if latest.Agents.List[i].Model != nil {
						if latest.Agents.List[i].Model.Primary == name {
							latest.Agents.List[i].Model.Primary = ""
						}
						latest.Agents.List[i].Model.Fallbacks = filterStringSlice(
							latest.Agents.List[i].Model.Fallbacks,
							name,
						)
					}
				}
				return nil
			}); err != nil {
				return fmt.Errorf("failed to remove model: %w", err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Removed model %q.\n", name)
			return nil
		},
	}
}

func filterStringSlice(items []string, exclude string) []string {
	if len(items) == 0 {
		return items
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item == exclude {
			continue
		}
		out = append(out, item)
	}
	return out
}
