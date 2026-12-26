package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/sipeed/picoclaw/cmd/picoclaw/internal"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/gateway"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/netbind"
	"github.com/sipeed/picoclaw/pkg/pid"
	"github.com/sipeed/picoclaw/pkg/utils"
)

func resolveGatewayHostOverride(explicit bool, host string) (string, error) {
	if !explicit {
		return "", nil
	}
	normalized, err := netbind.NormalizeHostInput(host)
	if err != nil {
		return "", fmt.Errorf("invalid --host value: %w", err)
	}
	return normalized, nil
}

func NewGatewayCommand() *cobra.Command {
	var debug bool
	var noTruncate bool
	var allowEmpty bool
	var host string

	cmd := &cobra.Command{
		Use:     "gateway",
		Aliases: []string{"g"},
		Short:   "Start picoclaw gateway",
		Args:    cobra.NoArgs,
		PreRunE: func(_ *cobra.Command, _ []string) error {
			if noTruncate && !debug {
				return fmt.Errorf("the --no-truncate option can only be used in conjunction with --debug (-d)")
			}

			if noTruncate {
				utils.SetDisableTruncation(true)
				logger.Info("String truncation is globally disabled via 'no-truncate' flag")
			}

			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			resolvedHost, err := resolveGatewayHostOverride(cmd.Flags().Changed("host"), host)
			if err != nil {
				return err
			}
			if resolvedHost != "" {
				prevHost, hadPrev := os.LookupEnv(config.EnvGatewayHost)
				if err := os.Setenv(config.EnvGatewayHost, resolvedHost); err != nil {
					return fmt.Errorf("failed to set %s: %w", config.EnvGatewayHost, err)
				}
				defer func() {
					if hadPrev {
						_ = os.Setenv(config.EnvGatewayHost, prevHost)
						return
					}
					_ = os.Unsetenv(config.EnvGatewayHost)
				}()
			}

			return gateway.Run(debug, internal.GetPicoclawHome(), internal.GetConfigPath(), allowEmpty)
		},
	}

	cmd.Flags().BoolVarP(&debug, "debug", "d", false, "Enable debug logging")
	cmd.Flags().BoolVarP(&noTruncate, "no-truncate", "T", false, "Disable string truncation in debug logs")
	cmd.Flags().BoolVarP(
		&allowEmpty,
		"allow-empty",
		"E",
		false,
		"Continue starting even when no default model is configured",
	)
	cmd.Flags().StringVar(
		&host,
		"host",
		"",
		"Host address for gateway binding (overrides gateway.host for this run)",
	)

	cmd.AddCommand(
		newStatusCommand(),
		newReloadCommand(),
		newStopCommand(),
	)

	return cmd
}

func gatewayBaseURL(data *pid.PidFileData) string {
	host := strings.TrimSpace(data.Host)
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(data.Port))
}

func newStatusCommand() *cobra.Command {
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:   "status",
		Short: "Check running gateway status via /health and /ready",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			data := pid.ReadPidFileWithCheck(internal.GetPicoclawHome())
			if data == nil {
				if jsonOutput {
					return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
						"running": false,
					})
				}
				return fmt.Errorf("gateway is not running")
			}

			baseURL := gatewayBaseURL(data)
			client := &http.Client{Timeout: 5 * time.Second}

			healthCode, healthBody, healthErr := gatewayHTTPRequest(
				cmd.Context(), client, http.MethodGet, baseURL+"/health", data.Token,
			)
			readyCode, readyBody, readyErr := gatewayHTTPRequest(
				cmd.Context(), client, http.MethodGet, baseURL+"/ready", "",
			)

			status := map[string]any{
				"running": true,
				"pid":     data.PID,
				"host":    data.Host,
				"port":    data.Port,
				"version": data.Version,
				"health": map[string]any{
					"ok":          healthErr == nil && healthCode == http.StatusOK,
					"http_status": healthCode,
					"body":        strings.TrimSpace(healthBody),
				},
				"ready": map[string]any{
					"ok":          readyErr == nil && readyCode == http.StatusOK,
					"http_status": readyCode,
					"body":        strings.TrimSpace(readyBody),
				},
			}
			if healthErr != nil {
				status["health"].(map[string]any)["error"] = healthErr.Error()
			}
			if readyErr != nil {
				status["ready"].(map[string]any)["error"] = readyErr.Error()
			}

			if jsonOutput {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				if err := enc.Encode(status); err != nil {
					return err
				}
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "Gateway PID: %d (%s:%d, version %s)\n",
					data.PID, data.Host, data.Port, data.Version)
				if healthErr != nil {
					fmt.Fprintf(cmd.OutOrStdout(), "  /health: error (%v)\n", healthErr)
				} else {
					fmt.Fprintf(cmd.OutOrStdout(), "  /health: HTTP %d %s\n", healthCode, strings.TrimSpace(healthBody))
				}
				if readyErr != nil {
					fmt.Fprintf(cmd.OutOrStdout(), "  /ready:  error (%v)\n", readyErr)
				} else {
					fmt.Fprintf(cmd.OutOrStdout(), "  /ready:  HTTP %d %s\n", readyCode, strings.TrimSpace(readyBody))
				}
			}

			if healthErr != nil || healthCode != http.StatusOK {
				return fmt.Errorf("gateway health check failed")
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Output status as JSON")
	return cmd
}

func newReloadCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "reload",
		Short: "Reload configuration on the running gateway via POST /reload",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			data := pid.ReadPidFileWithCheck(internal.GetPicoclawHome())
			if data == nil {
				return fmt.Errorf("gateway is not running")
			}
			baseURL := gatewayBaseURL(data)
			client := &http.Client{Timeout: 15 * time.Second}
			code, body, err := gatewayHTTPRequest(
				cmd.Context(), client, http.MethodPost, baseURL+"/reload", data.Token,
			)
			if err != nil {
				return fmt.Errorf("reload request failed: %w", err)
			}
			if code < 200 || code >= 300 {
				return fmt.Errorf("gateway reload failed (HTTP %d): %s", code, strings.TrimSpace(body))
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Gateway reloaded (PID %d): %s\n", data.PID, strings.TrimSpace(body))
			return nil
		},
	}
}

func newStopCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop the running gateway process",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			data := pid.ReadPidFileWithCheck(internal.GetPicoclawHome())
			if data == nil {
				return fmt.Errorf("gateway is not running")
			}
			proc, err := os.FindProcess(data.PID)
			if err != nil {
				return fmt.Errorf("find gateway process %d: %w", data.PID, err)
			}
			if runtime.GOOS == "windows" {
				err = proc.Kill()
			} else {
				err = proc.Signal(syscall.SIGTERM)
			}
			if err != nil {
				return fmt.Errorf("stop gateway process %d: %w", data.PID, err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Sent stop signal to gateway (PID %d).\n", data.PID)
			return nil
		},
	}
}

func gatewayHTTPRequest(
	ctx context.Context,
	client *http.Client,
	method, url, token string,
) (int, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return 0, "", err
	}
	if strings.TrimSpace(token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return resp.StatusCode, "", err
	}
	return resp.StatusCode, string(body), nil
}
