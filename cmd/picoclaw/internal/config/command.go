package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sipeed/picoclaw/cmd/picoclaw/internal"
	"github.com/sipeed/picoclaw/pkg/config"
)

func NewConfigCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Manage configuration",
	}

	cmd.AddCommand(
		newResetCommand(),
		newValidateCommand(),
		newShowCommand(),
	)
	return cmd
}

func newResetCommand() *cobra.Command {
	var force bool

	cmd := &cobra.Command{
		Use:   "reset",
		Short: "Reset configuration to factory defaults",
		Args:  cobra.NoArgs,
		Example: `  picoclaw config reset
  picoclaw config reset --force`,
		RunE: func(_ *cobra.Command, _ []string) error {
			if !force {
				fmt.Print("Reset config to factory defaults? API keys will be preserved. (y/n): ")
				var response string
				fmt.Scanln(&response)
				if strings.ToLower(strings.TrimSpace(response)) != "y" {
					fmt.Println("Aborted.")
					return nil
				}
			}

			configPath := internal.GetConfigPath()
			if err := config.ResetToDefaults(configPath); err != nil {
				return fmt.Errorf("reset failed: %w", err)
			}
			fmt.Println("Configuration has been reset to factory defaults.")
			fmt.Println("A backup of the previous config was created in the same directory.")
			return nil
		},
	}

	cmd.Flags().BoolVarP(&force, "force", "f", false,
		"Skip confirmation prompt")

	return cmd
}

func newValidateCommand() *cobra.Command {
	var configPath string

	cmd := &cobra.Command{
		Use:   "validate",
		Short: "Validate configuration syntax and semantics",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path := strings.TrimSpace(configPath)
			if path == "" {
				path = internal.GetConfigPath()
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return fmt.Errorf("read config %s: %w", path, err)
			}
			if err := config.ValidateConfigJSON(raw); err != nil {
				return fmt.Errorf("config schema validation failed: %w", err)
			}
			cfg, err := config.LoadConfig(path)
			if err != nil {
				return fmt.Errorf("load config %s: %w", path, err)
			}
			if errs := config.ValidateAll(cfg); len(errs) > 0 {
				var b strings.Builder
				b.WriteString("config semantic validation failed:\n")
				for _, msg := range errs {
					fmt.Fprintf(&b, "  - %s\n", msg)
				}
				return fmt.Errorf("%s", strings.TrimRight(b.String(), "\n"))
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Configuration is valid: %s\n", path)
			return nil
		},
	}

	cmd.Flags().StringVar(&configPath, "path", "", "Path to config.json (defaults to active config path)")
	return cmd
}

func newShowCommand() *cobra.Command {
	var configPath string

	cmd := &cobra.Command{
		Use:   "show",
		Short: "Show effective configuration as redacted JSON",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path := strings.TrimSpace(configPath)
			if path == "" {
				path = internal.GetConfigPath()
			}
			cfg, err := config.LoadConfig(path)
			if err != nil {
				return fmt.Errorf("load config %s: %w", path, err)
			}
			// SecureString/SecureStrings/Channel MarshalJSON redact secrets automatically.
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			if err := enc.Encode(cfg); err != nil {
				return fmt.Errorf("encode config: %w", err)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&configPath, "path", "", "Path to config.json (defaults to active config path)")
	return cmd
}
