package channel

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sipeed/picoclaw/cmd/picoclaw/internal"
	"github.com/sipeed/picoclaw/pkg/channels/probe"
	"github.com/sipeed/picoclaw/pkg/config"
)

// NewChannelCommand returns the `picoclaw channel` command group.
func NewChannelCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "channel",
		Short: "Inspect and test configured channels",
	}

	cmd.AddCommand(
		newListCommand(),
		newTestCommand(),
	)
	return cmd
}

type channelListItem struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Enabled  bool   `json:"enabled"`
	DMPolicy string `json:"dm_policy"`
}

func newListCommand() *cobra.Command {
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List all configured channels",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.LoadConfig(internal.GetConfigPath())
			if err != nil {
				return fmt.Errorf("load config: %w", err)
			}

			names := make([]string, 0, len(cfg.Channels))
			for name, bc := range cfg.Channels {
				if bc != nil {
					names = append(names, name)
				}
			}
			sort.Strings(names)

			items := make([]channelListItem, 0, len(names))
			for _, name := range names {
				bc := cfg.Channels[name]
				dmPolicy := strings.TrimSpace(bc.DMPolicy)
				if dmPolicy == "" {
					dmPolicy = "pairing"
				}
				items = append(items, channelListItem{
					Name:     name,
					Type:     bc.Type,
					Enabled:  bc.Enabled,
					DMPolicy: dmPolicy,
				})
			}

			if jsonOutput {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(items)
			}

			if len(items) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No channels configured.")
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%-24s %-16s %-8s %s\n", "NAME", "TYPE", "ENABLED", "DM_POLICY")
			for _, item := range items {
				fmt.Fprintf(cmd.OutOrStdout(), "%-24s %-16s %-8t %s\n",
					item.Name, item.Type, item.Enabled, item.DMPolicy)
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Output channel list as JSON")
	return cmd
}

func newTestCommand() *cobra.Command {
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:   "test [name]",
		Short: "Probe connectivity for a channel (or all enabled channels if omitted)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.LoadConfig(internal.GetConfigPath())
			if err != nil {
				return fmt.Errorf("load config: %w", err)
			}

			var names []string
			if len(args) == 1 {
				names = []string{strings.TrimSpace(args[0])}
			} else {
				for name, bc := range cfg.Channels {
					if bc != nil && bc.Enabled {
						names = append(names, name)
					}
				}
				sort.Strings(names)
			}

			if len(names) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No enabled channels to test.")
				return nil
			}

			results := make(map[string]probe.Result, len(names))
			failed := false
			for _, name := range names {
				res := probe.ProbeChannel(cmd.Context(), cfg, name)
				results[name] = res
				if !res.OK {
					failed = true
				}
			}

			if jsonOutput {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				if err := enc.Encode(results); err != nil {
					return err
				}
			} else {
				for _, name := range names {
					res := results[name]
					status := "OK"
					if !res.OK {
						status = "FAIL"
					}
					detail := res.Detail
					if detail == "" {
						detail = res.ReasonCode
					}
					fmt.Fprintf(cmd.OutOrStdout(), "[%s] %s (%s, %dms): %s\n",
						status, name, res.Stage, res.LatencyMS, detail)
				}
			}

			if failed {
				return fmt.Errorf("one or more channel probes failed")
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Output probe results as JSON")
	return cmd
}
