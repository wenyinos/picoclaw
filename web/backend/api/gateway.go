package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
	ppid "github.com/sipeed/picoclaw/pkg/pid"
	"github.com/sipeed/picoclaw/pkg/providers"
)

// gatewayLifecycleMu serializes gateway start, stop, restart, and auto-start
// transitions across concurrent callers without holding gateway.mu across
// blocking process waits or config operations.
var gatewayLifecycleMu sync.Mutex

// gateway holds the state for the managed gateway process.
var gateway = struct {
	mu                  sync.Mutex
	cmd                 *exec.Cmd
	done                chan struct{} // closed after pipes reach EOF and cmd.Wait returns (owned processes only)
	owned               bool          // true if we started the process, false if we attached to an existing one
	bootDefaultModel    string
	bootConfigSignature string
	runtimeStatus       string
	startupDeadline     time.Time
	logs                *LogBuffer
	pidData             *ppid.PidFileData // pid file data read from picoclaw.pid.json
	picoToken           string            // cached raw pico token for upstream gateway proxy injection
}{
	runtimeStatus: "stopped",
	logs:          NewLogBuffer(200),
}

// refreshPicoTokensLocked reads the pico token from config and caches it.
// Caller must hold gateway.mu (or be sole writer).
func refreshPicoTokensLocked(configPath string) {
	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		return
	}
	var picoCfg config.PicoSettings
	if bc := cfg.Channels.GetByType(config.ChannelPico); bc != nil {
		decoded, err := bc.GetDecoded()
		if err == nil && decoded != nil {
			if p, ok := decoded.(*config.PicoSettings); ok {
				picoCfg = *p
			}
		}
	}
	gateway.picoToken = picoCfg.Token.String()
}

// ensurePicoTokenCachedLocked lazily fills the in-memory pico token cache when
// the launcher has already discovered a running gateway via pidData, but has
// not yet refreshed the token into memory.
func ensurePicoTokenCachedLocked(configPath string) {
	if gateway.picoToken != "" {
		return
	}
	refreshPicoTokensLocked(configPath)
}

func (h *Handler) gatewayCommandArgs() []string {
	args := []string{"gateway", "-E"}
	if h.debug {
		args = append(args, "-d")
	}
	return args
}

const (
	protocolKey = "Sec-Websocket-Protocol"
	tokenPrefix = "token."
)

// picoGatewayProtocol returns the gateway-facing pico subprotocol that the
// launcher should inject when proxying browser traffic upstream.
func picoGatewayProtocol() string {
	gateway.mu.Lock()
	defer gateway.mu.Unlock()
	if gateway.picoToken == "" {
		return ""
	}
	return tokenPrefix + gateway.picoToken
}

var (
	gatewayStartupWindow          = 15 * time.Second
	gatewayRestartGracePeriod     = 5 * time.Second
	gatewayRestartForceKillWindow = 3 * time.Second
	gatewayRestartPollInterval    = 100 * time.Millisecond
	gatewayExecCommand            = exec.Command
)

var gatewayHealthGet = func(url string, timeout time.Duration) (*http.Response, error) {
	client := http.Client{Timeout: timeout}
	return client.Get(url)
}

var gatewayHealthGetAuth = func(url string, timeout time.Duration, token string) (*http.Response, error) {
	client := http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return client.Do(req)
}

var gatewayProcessMatcher = isLikelyGatewayProcess

// registerGatewayRoutes binds gateway lifecycle endpoints to the ServeMux.
func (h *Handler) registerGatewayRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/gateway/status", h.handleGatewayStatus)
	mux.HandleFunc("GET /api/gateway/logs", h.handleGatewayLogs)
	mux.HandleFunc("POST /api/gateway/logs/clear", h.handleGatewayClearLogs)
	mux.HandleFunc("POST /api/gateway/start", h.handleGatewayStart)
	mux.HandleFunc("POST /api/gateway/stop", h.handleGatewayStop)
	mux.HandleFunc("POST /api/gateway/restart", h.handleGatewayRestart)
	mux.HandleFunc("POST /api/gateway/reload", h.handleGatewayReload)
	mux.HandleFunc("GET /api/system/isolation", h.handleSystemIsolation)
}

func (h *Handler) handleGatewayReload(w http.ResponseWriter, r *http.Request) {
	pidData := ppid.ReadPidFileWithCheck(globalConfigDir())
	if pidData == nil || pidData.Token == "" {
		writeError(w, http.StatusServiceUnavailable, "gateway is not running")
		return
	}

	host := pidData.Host
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	targetURL := "http://" + net.JoinHostPort(host, strconv.Itoa(pidData.Port)) + "/reload"
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, targetURL, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("build gateway reload request: %v", err))
		return
	}
	req.Header.Set("Authorization", "Bearer "+pidData.Token)

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("failed to reach gateway: %v", err))
		return
	}
	defer func() { _ = resp.Body.Close() }()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

type systemIsolationResponse struct {
	OS                   string `json:"os"`
	Arch                 string `json:"arch"`
	IsolationEnabled     bool   `json:"isolation_enabled"`
	ExecIsolationEnabled bool   `json:"exec_isolation_enabled"`
	BwrapAvailable       bool   `json:"bwrap_available"`
	BwrapPath            string `json:"bwrap_path,omitempty"`
	Status               string `json:"status"`
}

func (h *Handler) handleSystemIsolation(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("failed to load config: %v", err))
		return
	}

	resp := systemIsolationResponse{
		OS:               runtime.GOOS,
		Arch:             runtime.GOARCH,
		IsolationEnabled: cfg.Isolation.Enabled,
	}

	if runtime.GOOS != "linux" {
		resp.Status = "unsupported"
		writeJSON(w, http.StatusOK, resp)
		return
	}

	if path, lookErr := exec.LookPath("bwrap"); lookErr == nil {
		resp.BwrapAvailable = true
		resp.BwrapPath = path
	}

	switch {
	case resp.IsolationEnabled && resp.BwrapAvailable:
		resp.Status = "active"
	case resp.IsolationEnabled && !resp.BwrapAvailable:
		resp.Status = "missing"
	case resp.BwrapAvailable:
		resp.Status = "available"
	default:
		resp.Status = "missing"
	}

	writeJSON(w, http.StatusOK, resp)
}

// TryAutoStartGateway checks whether gateway start preconditions are met and
// starts it when possible. Intended to be called by the backend at startup.
func (h *Handler) TryAutoStartGateway() {
	gatewayLifecycleMu.Lock()
	defer gatewayLifecycleMu.Unlock()

	// Check PID file first to detect an already-running gateway.
	pidData := h.sanitizeGatewayPidData(ppid.ReadPidFileWithCheck(globalConfigDir()), nil)
	if pidData != nil {
		gateway.mu.Lock()
		ready, reason, err := h.gatewayStartReady()
		if err != nil {
			logger.ErrorC("gateway", fmt.Sprintf("Skip auto-starting gateway: %v", err))
			gateway.mu.Unlock()
			return
		}
		logger.Infof("ready: %v, reason: %s", ready, reason)
		if !ready {
			logger.InfoC("gateway", fmt.Sprintf("Skip auto-starting gateway: %s", reason))
			gateway.mu.Unlock()
			return
		}
		pid := pidData.PID
		_, err = h.startGatewayLocked("starting", pid)
		if err != nil {
			logger.ErrorC("gateway", fmt.Sprintf("Failed to attach to running gateway (PID: %d): %v", pid, err))
		} else {
			gateway.pidData = pidData
			refreshPicoTokensLocked(h.configPath)
			logger.InfoC("gateway", fmt.Sprintf("Attached to running gateway via PID file (PID: %d)", pid))
		}
		gateway.mu.Unlock()
		return
	}

	ready, reason, err := h.gatewayStartReady()
	if err != nil {
		logger.ErrorC("gateway", fmt.Sprintf("Skip auto-starting gateway: %v", err))
		return
	}
	if !ready {
		logger.InfoC("gateway", fmt.Sprintf("Skip auto-starting gateway: %s", reason))
		return
	}

	// Ensure Pico Channel before acquiring gateway.mu to avoid configMu <-> gateway.mu inversion.
	changed, ensureErr := h.EnsurePicoChannel()
	if ensureErr != nil {
		logger.ErrorC("gateway", fmt.Sprintf("Warning: failed to ensure pico channel: %v", ensureErr))
	}

	gateway.mu.Lock()
	defer gateway.mu.Unlock()

	if gateway.cmd != nil && gateway.cmd.Process != nil {
		gateway.cmd = nil
	}
	if changed {
		refreshPicoTokensLocked(h.configPath)
	}

	pid, err := h.startGatewayLocked("starting", 0)
	if err != nil {
		logger.ErrorC("gateway", fmt.Sprintf("Failed to auto-start gateway: %v", err))
		return
	}
	logger.InfoC("gateway", fmt.Sprintf("Gateway auto-started (PID: %d)", pid))
}

// gatewayStartReady validates whether current config can start the gateway.
func (h *Handler) gatewayStartReady() (bool, string, error) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		return false, "", fmt.Errorf("failed to load config: %w", err)
	}
	normalizeStoredModelNames(cfg)

	modelName := strings.TrimSpace(cfg.Agents.Defaults.GetModelName())
	if modelName == "" {
		return false, "no default model configured", nil
	}
	if aliasModels := modelConfigsByName(cfg)[modelName]; len(aliasModels) > 1 {
		if err := validateDefaultChainModelSet(
			modelName,
			aliasModels,
			true,
			defaultChainProvider(cfg),
		); err != nil {
			// Validation failures are readiness reasons, not handler errors.
			//nolint:nilerr
			return false, err.Error(), nil
		}
	}

	modelCfg := lookupModelConfig(cfg, modelName)
	if modelCfg == nil {
		return false, fmt.Sprintf("default model %q is invalid", modelName), nil
	}
	if !defaultModelAllowedForModelConfig(modelCfg, defaultChainProvider(cfg)) {
		return false, fmt.Sprintf("default model %q is not usable for chat", modelName), nil
	}

	if !rawTemplateHasConfiguration(modelCfg) {
		return false, fmt.Sprintf("default model %q has no credentials configured", modelName), nil
	}
	if requiresRuntimeProbe(modelCfg) && !probeLocalModelAvailability(modelCfg) {
		return false, fmt.Sprintf("default model %q is not reachable", modelName), nil
	}

	return true, "", nil
}

func lookupModelConfig(cfg *config.Config, modelName string) *config.ModelConfig {
	modelCfg, err := providers.ResolveModelConfig(cfg, modelName)
	if err != nil {
		return nil
	}
	return modelCfg
}

func computeConfigSignature(cfg *config.Config) string {
	if cfg == nil {
		return ""
	}
	var parts []string
	parts = append(parts, "default_provider:"+defaultChainProvider(cfg))
	defaultModel := strings.TrimSpace(cfg.Agents.Defaults.GetModelName())
	if defaultModel != "" {
		parts = append(parts, "model:"+defaultModel)
	}
	modelStreamingSignatures := computeModelStreamingSignatures(cfg)
	if len(modelStreamingSignatures) > 0 {
		parts = append(parts, "model_streaming:"+strings.Join(modelStreamingSignatures, ","))
	}
	toolSignatures := []string{}
	if cfg.Tools.ReadFile.Enabled {
		toolSignatures = append(toolSignatures, "read_file")
	}
	if cfg.Tools.ReadOffice.Enabled {
		toolSignatures = append(toolSignatures, "read_office")
	}
	if cfg.Tools.WriteFile.Enabled {
		toolSignatures = append(toolSignatures, "write_file")
	}
	if cfg.Tools.ListDir.Enabled {
		toolSignatures = append(toolSignatures, "list_dir")
	}
	if cfg.Tools.EditFile.Enabled {
		toolSignatures = append(toolSignatures, "edit_file")
	}
	if cfg.Tools.AppendFile.Enabled {
		toolSignatures = append(toolSignatures, "append_file")
	}
	if cfg.Tools.SearchFiles.Enabled {
		toolSignatures = append(toolSignatures, "search_files")
	}
	if cfg.Tools.LoadImage.Enabled {
		toolSignatures = append(toolSignatures, "load_image")
	}
	if cfg.Tools.DownloadFile.Enabled {
		toolSignatures = append(toolSignatures, "download_file")
	}
	if cfg.Tools.Exec.Enabled {
		toolSignatures = append(toolSignatures, "exec")
		execConfig, err := json.Marshal(canonicalizeSignatureValue(reflect.ValueOf(cfg.Tools.Exec)))
		if err == nil {
			parts = append(parts, "execcfg:"+string(execConfig))
		}
	}
	if cfg.Tools.RunProgram.Enabled {
		toolSignatures = append(toolSignatures, "run_program")
		runProgramConfig, err := json.Marshal(canonicalizeSignatureValue(reflect.ValueOf(cfg.Tools.RunProgram)))
		if err == nil {
			parts = append(parts, "runprogramcfg:"+string(runProgramConfig))
		}
	}
	if cfg.Tools.Cron.Enabled {
		toolSignatures = append(toolSignatures, "cron")
	}
	if cfg.Tools.Web.Enabled {
		toolSignatures = append(toolSignatures, "web")
		webConfig, err := json.Marshal(canonicalizeSignatureValue(reflect.ValueOf(cfg.Tools.Web)))
		if err == nil {
			parts = append(parts, "webcfg:"+string(webConfig))
		}
	}
	if cfg.Tools.WebFetch.Enabled {
		toolSignatures = append(toolSignatures, "web_fetch")
	}
	if cfg.Tools.Message.Enabled {
		toolSignatures = append(toolSignatures, "message")
	}
	if cfg.Tools.Question.Enabled {
		toolSignatures = append(toolSignatures, "question")
	}
	if cfg.Tools.Todo.Enabled {
		toolSignatures = append(toolSignatures, "todo")
	}
	if cfg.Tools.SendFile.Enabled {
		toolSignatures = append(toolSignatures, "send_file")
	}
	if cfg.Tools.SendImage.Enabled {
		toolSignatures = append(toolSignatures, "send_image")
	}
	if cfg.Tools.SendTTS.Enabled {
		toolSignatures = append(toolSignatures, "send_tts")
	}
	if cfg.Tools.GenerateImage.Enabled || cfg.Tools.TranscribeAudio.Enabled {
		if imgCfg, err := json.Marshal(
			canonicalizeSignatureValue(reflect.ValueOf(cfg.Tools.GenerateImage)),
		); err == nil {
			toolSignatures = append(toolSignatures, "generate_image:"+string(imgCfg))
		} else {
			toolSignatures = append(toolSignatures, "generate_image")
		}
		if asrCfg, err := json.Marshal(
			canonicalizeSignatureValue(reflect.ValueOf(cfg.Tools.TranscribeAudio)),
		); err == nil {
			toolSignatures = append(toolSignatures, "transcribe_audio:"+string(asrCfg))
		} else {
			toolSignatures = append(toolSignatures, "transcribe_audio")
		}
	}
	if cfg.Tools.GroupHistory.Enabled {
		sig := "group_history"
		ghConfig, err := json.Marshal(canonicalizeSignatureValue(reflect.ValueOf(cfg.Tools.GroupHistory)))
		if err == nil {
			sig += ":" + string(ghConfig)
		}
		toolSignatures = append(toolSignatures, sig)
	}
	if cfg.Tools.Approval.Enabled {
		sig := "approval"
		approvalSnapshot := struct {
			Enabled        bool     `json:"enabled"`
			Tools          []string `json:"tools,omitempty"`
			TimeoutSeconds int      `json:"timeout_seconds"`
		}{
			Enabled:        cfg.Tools.Approval.Enabled,
			Tools:          cfg.Tools.Approval.Tools,
			TimeoutSeconds: cfg.Tools.Approval.EffectiveTimeoutSeconds(),
		}
		if approvalConfig, err := json.Marshal(approvalSnapshot); err == nil {
			sig += ":" + string(approvalConfig)
		}
		toolSignatures = append(toolSignatures, sig)
	}
	if cfg.Tools.GroupFile.Enabled {
		toolSignatures = append(toolSignatures, "group_file")
	}
	if cfg.Tools.Bilibili.Enabled {
		toolSignatures = append(toolSignatures, "bilibili")
	}
	if cfg.Tools.Xiaohongshu.Enabled {
		toolSignatures = append(toolSignatures, "xiaohongshu")
	}
	if cfg.Tools.ZhihuKnowledge.Enabled {
		toolSignatures = append(toolSignatures, "zhihu_knowledge")
	}
	if cfg.Tools.ZhihuTools.Enabled {
		toolSignatures = append(toolSignatures, "zhihu_tools")
	}
	if cfg.Tools.ZhihuSiteSearch.Enabled {
		toolSignatures = append(toolSignatures, "zhihu_site_search")
	}
	if cfg.Tools.ZhihuHotlist.Enabled {
		toolSignatures = append(toolSignatures, "zhihu_hotlist")
	}
	if cfg.Tools.ZhihuZhida.Enabled {
		toolSignatures = append(toolSignatures, "zhihu_zhida")
	}
	if cfg.Tools.ZhihuKnowledge.Enabled || cfg.Tools.ZhihuTools.Enabled ||
		cfg.Tools.ZhihuSiteSearch.Enabled || cfg.Tools.ZhihuHotlist.Enabled ||
		cfg.Tools.ZhihuZhida.Enabled {
		parts = append(parts, "zhihuapi:"+cfg.Tools.ZhihuAPI.EffectiveBaseURL())
	}
	if cfg.Tools.FindSkills.Enabled {
		toolSignatures = append(toolSignatures, "find_skills")
	}
	if cfg.Tools.InstallSkill.Enabled {
		toolSignatures = append(toolSignatures, "install_skill")
	}
	if cfg.Tools.Skills.Enabled {
		toolSignatures = append(toolSignatures, "skills")
	}
	if cfg.Tools.Spawn.Enabled {
		toolSignatures = append(toolSignatures, "spawn")
	}
	if cfg.Tools.SpawnStatus.Enabled {
		toolSignatures = append(toolSignatures, "spawn_status")
	}
	if cfg.Tools.Subagent.Enabled {
		toolSignatures = append(toolSignatures, "subagent")
	}
	if cfg.Tools.I2C.Enabled {
		toolSignatures = append(toolSignatures, "i2c")
	}
	if cfg.Tools.SPI.Enabled {
		toolSignatures = append(toolSignatures, "spi")
	}
	if cfg.Tools.Serial.Enabled {
		toolSignatures = append(toolSignatures, "serial")
	}
	if cfg.Tools.MCP.Enabled {
		toolSignatures = append(toolSignatures, "mcp")
	}
	if cfg.Tools.MCP.Discovery.Enabled {
		toolSignatures = append(toolSignatures, "mcp_discovery")
	}
	if cfg.Tools.MCP.Discovery.UseRegex {
		toolSignatures = append(toolSignatures, "mcp_discovery_regex")
	}
	if cfg.Tools.MCP.Discovery.UseBM25 {
		toolSignatures = append(toolSignatures, "mcp_discovery_bm25")
	}
	if len(toolSignatures) > 0 {
		parts = append(parts, "tools:"+strings.Join(toolSignatures, ","))
	}
	scopeParts := make([]string, 0, 32)
	for _, name := range []string{
		"read_file", "read_office", "write_file", "list_dir", "edit_file", "append_file",
		"download_file", "search_files", "exec", "run_program", "web_search",
		"web_fetch", "message", "reaction", "question", "todo", "send_file",
		"send_image", "send_tts", "generate_image", "transcribe_audio", "cron", "find_skills", "install_skill",
		"group_history", "group_file",
		"spawn", "spawn_status", "subagent", "load_image", "i2c", "spi",
		"serial", "zhihu_knowledge", "zhihu_tools", "zhihu_site_search",
		"zhihu_hotlist", "zhihu_zhida", "bilibili", "xiaohongshu",
		"tool_search_tool_regex", "tool_search_tool_bm25",
	} {
		private, group, _ := cfg.Tools.ChatScopeForTool(name)
		scopeParts = append(scopeParts, name+"="+strconv.FormatBool(private)+"/"+strconv.FormatBool(group))
	}
	parts = append(parts, "tool_scopes:"+strings.Join(scopeParts, ","))
	channelSignatures := computeChannelSignatures(cfg.Channels)
	if len(channelSignatures) > 0 {
		parts = append(parts, "channels:"+strings.Join(channelSignatures, ","))
	}
	return strings.Join(parts, ";")
}

func computeModelStreamingSignatures(cfg *config.Config) []string {
	if cfg == nil {
		return nil
	}
	defaultProvider := strings.TrimSpace(cfg.Agents.Defaults.Provider)
	if defaultProvider == "" {
		defaultProvider = "openai"
	}
	type streamingRef struct {
		scope string
		name  string
	}

	refs := []streamingRef{{
		scope: "defaults.primary",
		name:  strings.TrimSpace(cfg.Agents.Defaults.GetModelName()),
	}}
	for i, name := range cfg.Agents.Defaults.ModelFallbacks {
		refs = append(refs, streamingRef{
			scope: "defaults.fallback:" + strconv.Itoa(i),
			name:  name,
		})
	}
	if cfg.Agents.Defaults.Routing != nil {
		refs = append(refs, streamingRef{
			scope: "defaults.routing.light",
			name:  cfg.Agents.Defaults.Routing.LightModel,
		})
	}
	for agentIndex, agent := range cfg.Agents.List {
		if agent.Model == nil {
			continue
		}
		refs = append(refs, streamingRef{
			scope: "agent:" + strconv.Itoa(agentIndex) + ".primary",
			name:  agent.Model.Primary,
		})
		for i, name := range agent.Model.Fallbacks {
			refs = append(refs, streamingRef{
				scope: "agent:" + strconv.Itoa(agentIndex) + ".fallback:" + strconv.Itoa(i),
				name:  name,
			})
		}
	}

	seenEntries := make(map[string]bool)
	signatures := make([]string, 0, len(refs))
	for _, ref := range refs {
		ref.name = strings.TrimSpace(ref.name)
		if ref.name == "" {
			continue
		}
		referenceEntry := strings.Join([]string{ref.scope, ref.name}, ":")
		if !seenEntries[referenceEntry] {
			seenEntries[referenceEntry] = true
			signatures = append(signatures, referenceEntry)
		}
		for _, match := range modelConfigsMatchingSignatureRef(cfg.ModelList, ref.name, defaultProvider) {
			mc := match.model
			entry := strings.Join([]string{
				ref.scope,
				ref.name,
				strconv.Itoa(match.index),
				strings.TrimSpace(mc.Provider),
				strings.TrimSpace(mc.Model),
				strconv.FormatBool(mc.Streaming.Enabled),
			}, ":")
			if seenEntries[entry] {
				continue
			}
			seenEntries[entry] = true
			signatures = append(signatures, entry)
		}
	}
	sort.Strings(signatures)
	return signatures
}

type signatureModelConfigMatch struct {
	index int
	model *config.ModelConfig
}

func modelConfigsMatchingSignatureRef(
	modelList []*config.ModelConfig,
	raw string,
	defaultProvider string,
) []signatureModelConfigMatch {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	matches := make([]signatureModelConfigMatch, 0, 1)
	for i, mc := range modelList {
		if mc == nil || strings.TrimSpace(mc.ModelName) != raw {
			continue
		}
		matches = append(matches, signatureModelConfigMatch{index: i, model: mc})
	}
	if len(matches) > 0 {
		return matches
	}
	cfg := &config.Config{
		Agents: config.AgentsConfig{
			Defaults: config.AgentDefaults{Provider: defaultProvider},
		},
		ModelList: modelList,
	}
	resolved, err := providers.ResolveModelConfig(cfg, raw)
	if err != nil {
		return nil
	}
	for i, modelCfg := range modelList {
		if modelConfigsMatchResolvedEntry(modelCfg, resolved, defaultProvider) {
			return []signatureModelConfigMatch{{index: i, model: modelCfg}}
		}
	}
	return nil
}

func modelConfigsMatchResolvedEntry(
	left,
	right *config.ModelConfig,
	defaultProvider string,
) bool {
	if left == nil || right == nil || left.IsVirtual() {
		return false
	}
	leftProvider, leftModel := modelConfigProviderAndID(left, defaultProvider)
	rightProvider, rightModel := providers.ExtractProtocol(right)
	return left.ModelName == right.ModelName &&
		providers.ModelKey(leftProvider, leftModel) == providers.ModelKey(rightProvider, rightModel) &&
		left.APIBase == right.APIBase &&
		left.APIKey() == right.APIKey() &&
		left.Enabled == right.Enabled &&
		left.AuthMethod == right.AuthMethod &&
		left.ConnectMode == right.ConnectMode
}

func modelConfigProviderAndID(mc *config.ModelConfig, defaultProvider string) (string, string) {
	if mc == nil {
		return "", ""
	}
	if strings.TrimSpace(mc.Provider) != "" {
		return providers.ExtractProtocol(mc)
	}
	return providers.SplitModelProviderAndID(mc.Model, defaultProvider)
}

func computeChannelSignatures(channels config.ChannelsConfig) []string {
	if len(channels) == 0 {
		return nil
	}

	keys := make([]string, 0, len(channels))
	for name := range channels {
		keys = append(keys, name)
	}
	sort.Strings(keys)

	signatures := make([]string, 0, len(keys))
	for _, name := range keys {
		channel := channels[name]
		if channel == nil {
			signatures = append(signatures, name+":<nil>")
			continue
		}

		payload := struct {
			Enabled            bool                       `json:"enabled"`
			Type               string                     `json:"type"`
			AllowFrom          config.FlexibleStringSlice `json:"allow_from,omitempty"`
			DMPolicy           string                     `json:"dm_policy,omitempty"`
			ReasoningChannelID string                     `json:"reasoning_channel_id,omitempty"`
			GroupTrigger       config.GroupTriggerConfig  `json:"group_trigger,omitempty"`
			Typing             config.TypingConfig        `json:"typing,omitempty"`
			Placeholder        config.PlaceholderConfig   `json:"placeholder,omitempty"`
			Settings           json.RawMessage            `json:"settings,omitempty"`
		}{
			Enabled:            channel.Enabled,
			Type:               channel.Type,
			AllowFrom:          channel.AllowFrom,
			DMPolicy:           channel.EffectiveDMPolicy(),
			ReasoningChannelID: channel.ReasoningChannelID,
			GroupTrigger:       channel.GroupTrigger,
			Typing:             channel.Typing,
			Placeholder:        channel.Placeholder,
			Settings:           normalizeChannelSettings(channel),
		}

		encoded, err := json.Marshal(payload)
		if err != nil {
			signatures = append(signatures, name+":<invalid>")
			continue
		}
		signatures = append(signatures, name+":"+string(encoded))
	}

	return signatures
}

func normalizeChannelSettings(channel *config.Channel) json.RawMessage {
	if channel == nil {
		return nil
	}

	decoded, err := channel.GetDecoded()
	if err == nil && decoded != nil {
		normalized, err := json.Marshal(canonicalizeSignatureValue(reflect.ValueOf(decoded)))
		if err == nil {
			return normalized
		}
	}

	return normalizeRawJSON(channel.Settings)
}

func normalizeRawJSON(raw config.RawNode) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}

	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return bytes.TrimSpace(raw)
	}

	normalized, err := json.Marshal(value)
	if err != nil {
		return bytes.TrimSpace(raw)
	}
	return normalized
}

func canonicalizeSignatureValue(value reflect.Value) any {
	if !value.IsValid() {
		return nil
	}

	if value.CanInterface() {
		switch typed := value.Interface().(type) {
		case config.SecureString:
			return typed.String()
		case *config.SecureString:
			if typed == nil {
				return ""
			}
			return typed.String()
		case config.SecureStrings:
			return typed.Values()
		case *config.SecureStrings:
			if typed == nil {
				return nil
			}
			return typed.Values()
		}
	}

	switch value.Kind() {
	case reflect.Interface, reflect.Pointer:
		if value.IsNil() {
			return nil
		}
		return canonicalizeSignatureValue(value.Elem())
	case reflect.Struct:
		result := make(map[string]any)
		valueType := value.Type()
		for i := 0; i < value.NumField(); i++ {
			field := valueType.Field(i)
			if field.PkgPath != "" {
				continue
			}
			tag := field.Tag.Get("json")
			name := field.Name
			if tag != "" {
				if comma := strings.Index(tag, ","); comma >= 0 {
					tag = tag[:comma]
				}
				if tag == "-" {
					continue
				}
				if tag != "" {
					name = tag
				}
			}
			result[name] = canonicalizeSignatureValue(value.Field(i))
		}
		return result
	case reflect.Slice, reflect.Array:
		length := value.Len()
		result := make([]any, 0, length)
		for i := 0; i < length; i++ {
			result = append(result, canonicalizeSignatureValue(value.Index(i)))
		}
		return result
	case reflect.Map:
		if value.Type().Key().Kind() != reflect.String {
			return value.Interface()
		}
		result := make(map[string]any, value.Len())
		iter := value.MapRange()
		for iter.Next() {
			result[iter.Key().String()] = canonicalizeSignatureValue(iter.Value())
		}
		return result
	default:
		if value.CanInterface() {
			return value.Interface()
		}
		return nil
	}
}

func gatewayRestartRequiredBySignature(bootSignature, currentSignature, gatewayStatus string) bool {
	if gatewayStatus != "running" {
		return false
	}
	if bootSignature == "" || currentSignature == "" {
		return false
	}
	return bootSignature != currentSignature
}
