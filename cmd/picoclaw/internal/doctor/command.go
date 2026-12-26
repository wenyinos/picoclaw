package doctor

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sipeed/picoclaw/cmd/picoclaw/internal"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/memstore"
	"github.com/sipeed/picoclaw/pkg/pid"
)

type checkStatus string

const (
	statusOK   checkStatus = "ok"
	statusWarn checkStatus = "warn"
	statusFail checkStatus = "fail"
)

type checkItem struct {
	Name   string      `json:"name"`
	Status checkStatus `json:"status"`
	Detail string      `json:"detail"`
}

type doctorReport struct {
	OK     bool        `json:"ok"`
	Checks []checkItem `json:"checks"`
}

// NewDoctorCommand returns the `picoclaw doctor` command.
func NewDoctorCommand() *cobra.Command {
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Run diagnostics on config, gateway, dependencies, memory, and permissions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			report := runDoctorChecks(cmd.Context(), internal.GetPicoclawHome(), internal.GetConfigPath())

			if jsonOutput {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				if err := enc.Encode(report); err != nil {
					return err
				}
			} else {
				for _, item := range report.Checks {
					fmt.Fprintf(
						cmd.OutOrStdout(),
						"[%-4s] %-24s %s\n",
						strings.ToUpper(string(item.Status)),
						item.Name,
						item.Detail,
					)
				}
			}

			if !report.OK {
				return fmt.Errorf("doctor checks failed")
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Output report as JSON")
	return cmd
}

func runDoctorChecks(ctx context.Context, homePath, configPath string) doctorReport {
	checks := make([]checkItem, 0, 11)

	cfg, cfgItem := checkConfig(configPath)
	checks = append(checks, cfgItem)
	checks = append(checks, checkGateway(ctx, homePath))
	checks = append(checks, checkDependencies()...)
	checks = append(checks, checkMemory(ctx, cfg))
	checks = append(checks, checkPermissions(homePath, configPath)...)

	ok := true
	for _, item := range checks {
		if item.Status == statusFail {
			ok = false
			break
		}
	}
	return doctorReport{
		OK:     ok,
		Checks: checks,
	}
}

func checkConfig(configPath string) (*config.Config, checkItem) {
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return nil, checkItem{
			Name:   "config",
			Status: statusFail,
			Detail: fmt.Sprintf("cannot read %s: %v", configPath, err),
		}
	}
	if err := config.ValidateConfigJSON(raw); err != nil {
		return nil, checkItem{
			Name:   "config",
			Status: statusFail,
			Detail: fmt.Sprintf("schema validation failed: %v", err),
		}
	}
	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		return nil, checkItem{
			Name:   "config",
			Status: statusFail,
			Detail: fmt.Sprintf("load failed: %v", err),
		}
	}
	if err := config.Validate(cfg); err != nil {
		return cfg, checkItem{
			Name:   "config",
			Status: statusFail,
			Detail: fmt.Sprintf("semantic validation failed: %v", err),
		}
	}
	return cfg, checkItem{
		Name:   "config",
		Status: statusOK,
		Detail: fmt.Sprintf("valid (%s)", configPath),
	}
}

func checkGateway(ctx context.Context, homePath string) checkItem {
	data := pid.ReadPidFileWithCheck(homePath)
	if data == nil {
		return checkItem{
			Name:   "gateway",
			Status: statusWarn,
			Detail: "not running (no active PID file)",
		}
	}
	host := strings.TrimSpace(data.Host)
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	endpoint := "http://" + net.JoinHostPort(host, strconv.Itoa(data.Port)) + "/health"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return checkItem{
			Name:   "gateway",
			Status: statusFail,
			Detail: fmt.Sprintf("build health request failed: %v", err),
		}
	}
	if strings.TrimSpace(data.Token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(data.Token))
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return checkItem{
			Name:   "gateway",
			Status: statusFail,
			Detail: fmt.Sprintf("PID %d running but /health unreachable: %v", data.PID, err),
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return checkItem{
			Name:   "gateway",
			Status: statusFail,
			Detail: fmt.Sprintf("PID %d /health returned HTTP %d", data.PID, resp.StatusCode),
		}
	}
	return checkItem{
		Name:   "gateway",
		Status: statusOK,
		Detail: fmt.Sprintf("running (PID %d, %s:%d)", data.PID, data.Host, data.Port),
	}
}

func checkDependencies() []checkItem {
	deps := []string{"bwrap", "ffmpeg", "bili", "xhs"}
	items := make([]checkItem, 0, len(deps))
	for _, bin := range deps {
		if path, err := exec.LookPath(bin); err == nil {
			items = append(items, checkItem{
				Name:   "dep:" + bin,
				Status: statusOK,
				Detail: path,
			})
		} else {
			items = append(items, checkItem{
				Name:   "dep:" + bin,
				Status: statusWarn,
				Detail: "not found in PATH (optional)",
			})
		}
	}
	return items
}

func checkMemory(ctx context.Context, cfg *config.Config) checkItem {
	if cfg == nil {
		return checkItem{
			Name:   "memory",
			Status: statusWarn,
			Detail: "skipped (config unavailable)",
		}
	}
	if !cfg.Memory.Enabled {
		return checkItem{
			Name:   "memory",
			Status: statusOK,
			Detail: "disabled",
		}
	}
	workspace := strings.TrimSpace(cfg.Agents.Defaults.Workspace)
	if workspace == "" {
		return checkItem{
			Name:   "memory",
			Status: statusFail,
			Detail: "agents.defaults.workspace is empty",
		}
	}
	store, err := memstore.OpenForWorkspace(workspace, memstore.Config{
		DBPath: cfg.Memory.DBPath,
	})
	if err != nil {
		return checkItem{
			Name:   "memory",
			Status: statusFail,
			Detail: fmt.Sprintf("open failed: %v", err),
		}
	}
	defer store.Close()

	st, err := store.RecoveryStatus(ctx)
	if err != nil {
		return checkItem{
			Name:   "memory",
			Status: statusFail,
			Detail: fmt.Sprintf("recovery status failed: %v", err),
		}
	}
	if !st.Ready || !st.LedgerReady {
		return checkItem{
			Name:   "memory",
			Status: statusFail,
			Detail: fmt.Sprintf("unhealthy (ready=%t, schema=%t, ledger=%t, blocked_intents=%d)",
				st.Ready, st.SchemaReady, st.LedgerReady, st.BlockedIntents),
		}
	}
	return checkItem{
		Name:   "memory",
		Status: statusOK,
		Detail: fmt.Sprintf("ready (schema=%t, ledger=%t, pending_intents=%d)",
			st.SchemaReady, st.LedgerReady, st.PendingIntents),
	}
}

func checkPermissions(homePath, configPath string) []checkItem {
	if runtime.GOOS == "windows" {
		return []checkItem{{
			Name:   "permissions",
			Status: statusOK,
			Detail: "skipped on windows",
		}}
	}

	var items []checkItem
	targets := []struct {
		name string
		path string
		want os.FileMode
	}{
		{"perm:home", homePath, 0o700},
		{"perm:config", configPath, 0o600},
		{"perm:security", filepath.Join(filepath.Dir(configPath), ".security.yml"), 0o600},
		{"perm:pid", filepath.Join(homePath, ".picoclaw.pid"), 0o600},
	}
	for _, target := range targets {
		info, err := os.Stat(target.path)
		if err != nil {
			if os.IsNotExist(err) {
				items = append(items, checkItem{
					Name:   target.name,
					Status: statusOK,
					Detail: fmt.Sprintf("absent (%s)", target.path),
				})
				continue
			}
			items = append(items, checkItem{
				Name:   target.name,
				Status: statusWarn,
				Detail: fmt.Sprintf("stat failed: %v", err),
			})
			continue
		}
		mode := info.Mode().Perm()
		if mode&^target.want != 0 {
			items = append(items, checkItem{
				Name:   target.name,
				Status: statusWarn,
				Detail: fmt.Sprintf("%s has mode %04o (recommend %04o)", target.path, mode, target.want),
			})
			continue
		}
		items = append(items, checkItem{
			Name:   target.name,
			Status: statusOK,
			Detail: fmt.Sprintf("%s mode %04o", target.path, mode),
		})
	}
	return items
}
