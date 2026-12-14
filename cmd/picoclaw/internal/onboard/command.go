package onboard

import (
	"github.com/spf13/cobra"

	picoclaw "github.com/sipeed/picoclaw"
)

var embeddedFiles = picoclaw.OnboardWorkspace

func NewOnboardCommand() *cobra.Command {
	var encrypt bool
	var resetWorkspace bool

	cmd := &cobra.Command{
		Use:     "onboard",
		Aliases: []string{"o"},
		Short:   "Initialize picoclaw configuration and workspace",
		// Run without subcommands → original onboard flow
		Run: func(cmd *cobra.Command, args []string) {
			if len(args) == 0 {
				onboard(encrypt, resetWorkspace)
			} else {
				_ = cmd.Help()
			}
		},
	}

	cmd.Flags().BoolVar(&encrypt, "enc", false,
		"Enable credential encryption (generates SSH key and prompts for passphrase)")
	cmd.Flags().BoolVar(&resetWorkspace, "reset-workspace", false,
		"Overwrite workspace templates with defaults after backing up existing files")

	return cmd
}
