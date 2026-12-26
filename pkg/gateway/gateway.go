package gateway

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/sipeed/picoclaw/pkg/agent"
	"github.com/sipeed/picoclaw/pkg/audio/asr"
	"github.com/sipeed/picoclaw/pkg/audio/tts"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	_ "github.com/sipeed/picoclaw/pkg/channels/deltachat"
	_ "github.com/sipeed/picoclaw/pkg/channels/dingtalk"
	_ "github.com/sipeed/picoclaw/pkg/channels/discord"
	_ "github.com/sipeed/picoclaw/pkg/channels/email"
	_ "github.com/sipeed/picoclaw/pkg/channels/feishu"
	_ "github.com/sipeed/picoclaw/pkg/channels/imessage"
	_ "github.com/sipeed/picoclaw/pkg/channels/irc"
	_ "github.com/sipeed/picoclaw/pkg/channels/line"
	_ "github.com/sipeed/picoclaw/pkg/channels/maixcam"
	_ "github.com/sipeed/picoclaw/pkg/channels/matrix"
	_ "github.com/sipeed/picoclaw/pkg/channels/mqtt"
	_ "github.com/sipeed/picoclaw/pkg/channels/onebot"
	_ "github.com/sipeed/picoclaw/pkg/channels/pico"
	_ "github.com/sipeed/picoclaw/pkg/channels/qq"
	_ "github.com/sipeed/picoclaw/pkg/channels/slack"
	_ "github.com/sipeed/picoclaw/pkg/channels/slack_webhook"
	_ "github.com/sipeed/picoclaw/pkg/channels/teams_webhook"
	_ "github.com/sipeed/picoclaw/pkg/channels/telegram"
	_ "github.com/sipeed/picoclaw/pkg/channels/vk"
	_ "github.com/sipeed/picoclaw/pkg/channels/wecom"
	_ "github.com/sipeed/picoclaw/pkg/channels/wecomapp"
	_ "github.com/sipeed/picoclaw/pkg/channels/weixin"
	_ "github.com/sipeed/picoclaw/pkg/channels/whatsapp"
	_ "github.com/sipeed/picoclaw/pkg/channels/whatsapp_native"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/cron"
	"github.com/sipeed/picoclaw/pkg/devices"
	runtimeevents "github.com/sipeed/picoclaw/pkg/events"
	"github.com/sipeed/picoclaw/pkg/grouphistory"
	"github.com/sipeed/picoclaw/pkg/health"
	"github.com/sipeed/picoclaw/pkg/heartbeat"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/media"
	"github.com/sipeed/picoclaw/pkg/memstore"
	"github.com/sipeed/picoclaw/pkg/netbind"
	"github.com/sipeed/picoclaw/pkg/pid"
	"github.com/sipeed/picoclaw/pkg/proactive"
	"github.com/sipeed/picoclaw/pkg/providers"
	"github.com/sipeed/picoclaw/pkg/resourcelock"
	"github.com/sipeed/picoclaw/pkg/state"
	"github.com/sipeed/picoclaw/pkg/statebackup"
	"github.com/sipeed/picoclaw/pkg/tools"
	"github.com/sipeed/picoclaw/pkg/usage"
)

const (
	serviceShutdownTimeout  = 30 * time.Second
	providerReloadTimeout   = 30 * time.Second
	gracefulShutdownTimeout = 15 * time.Second

	logPath   = "logs"
	panicFile = "gateway_panic.log"
	logFile   = "gateway.log"
)

type services struct {
	CronService          *cron.CronService
	HeartbeatService     *heartbeat.HeartbeatService
	MediaStore           media.MediaStore
	PairingStore         *channels.PairingStore
	GroupHistory         *grouphistory.Store
	Proactive            *proactive.Service
	ProactiveHTTP        *proactive.HTTPHandler
	ProactiveTargetsHTTP *proactive.TargetsHTTPHandler
	ChannelManager       *channels.Manager
	DeviceService        *devices.Service
	HealthServer         *health.Server
	VoiceAgentCancel     context.CancelFunc
	manualReloadChan     chan struct{}
	reloading            atomic.Bool
	authToken            string
}

type startupBlockedProvider struct {
	reason string
}

func logChannelVoiceCapabilities(cm *channels.Manager, asrAvailable bool, ttsAvailable bool) {
	if cm == nil {
		return
	}

	names := cm.GetEnabledChannels()
	sort.Strings(names)
	for _, name := range names {
		ch, ok := cm.GetChannel(name)
		if !ok {
			continue
		}
		caps := channels.DetectVoiceCapabilities(name, ch, asrAvailable, ttsAvailable)
		logger.InfoCF("voice", "Channel voice capabilities", map[string]any{
			"channel": name,
			"asr":     caps.ASR,
			"tts":     caps.TTS,
		})
	}
}

func (p *startupBlockedProvider) Chat(
	_ context.Context,
	_ []providers.Message,
	_ []providers.ToolDefinition,
	_ string,
	_ map[string]any,
) (*providers.LLMResponse, error) {
	return nil, fmt.Errorf("%s", p.reason)
}

func (p *startupBlockedProvider) GetDefaultModel() string {
	return ""
}

// Run starts the gateway runtime using the configuration loaded from configPath.
func Run(debug bool, homePath, configPath string, allowEmptyStartup bool) (runErr error) {
	startedAt := time.Now()
	panicPath := filepath.Join(homePath, logPath, panicFile)
	panicFunc, err := logger.InitPanic(panicPath)
	if err != nil {
		return fmt.Errorf("error initializing panic log: %w", err)
	}
	defer panicFunc()

	if err = logger.EnableFileLogging(filepath.Join(homePath, logPath, logFile)); err != nil {
		logger.Fatal(fmt.Sprintf("error enabling file logging: %v", err))
	}
	defer logger.DisableFileLogging()

	if debug {
		logger.SetLevel(logger.DEBUG)
	} else {
		logger.SetLevelFromString(config.ResolveGatewayLogLevel(configPath))
	}
	defer func() {
		if runErr != nil {
			logger.ErrorCF("gateway", "Gateway startup failed", map[string]any{
				"config_path": configPath,
				"error":       runErr.Error(),
				"home_path":   homePath,
				"allow_empty": allowEmptyStartup,
				"debug":       debug,
			})
		}
	}()

	lockDir := resourcelock.LockDir(homePath)
	runtimeLock, lockErr := resourcelock.Acquire(context.Background(), lockDir, 5*time.Second,
		resourcelock.PathSpec(filepath.Join(homePath, ".gateway-runtime"), resourcelock.Exclusive))
	if lockErr != nil {
		return fmt.Errorf("gateway singleton lock: %w", lockErr)
	}
	defer runtimeLock.Release()

	if status, statusErr := statebackup.FullRestoreStatusFor(homePath); statusErr == nil && status.Pending {
		logger.WarnC(
			"statebackup",
			"A full-installation restore is pending; restart the PicoClaw launcher or run `picoclaw memory restore --full --archive <name> --yes --apply`",
		)
	}
	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		return fmt.Errorf("error loading config: %w", err)
	}

	if err = preCheckConfig(cfg); err != nil {
		return fmt.Errorf("config pre-check failed: %w", err)
	}

	// Debug mode permanently overrides the config log level to DEBUG.
	if debug {
		fmt.Println("🔍 Debug mode enabled")
	} else {
		effectiveLogLevel := config.EffectiveGatewayLogLevel(cfg)
		logger.SetLevelFromString(effectiveLogLevel)
		logger.Infof("Log level set to %q", effectiveLogLevel)
	}

	bindPlan, listenResult, err := openGatewayListeners(cfg.Gateway.Host, cfg.Gateway.Port)
	if err != nil {
		return fmt.Errorf("error opening gateway listeners: %w", err)
	}

	// Enforce singleton: write PID file with generated token.
	pidData, err := pid.WritePidFile(homePath, bindPlan.ProbeHost, cfg.Gateway.Port)
	if err != nil {
		logger.Warnf("write pid file failed: %v", err)
		for _, ln := range listenResult.Listeners {
			_ = ln.Close()
		}
		return fmt.Errorf("singleton check failed: %w", err)
	}
	defer pid.RemovePidFile(homePath)
	closeListeners := true
	defer func() {
		if !closeListeners {
			return
		}
		for _, ln := range listenResult.Listeners {
			_ = ln.Close()
		}
	}()

	// A memory restore queued from the dashboard is applied before any Store is
	// opened. The PID check above guarantees this is the only live gateway.
	if restoreReport, restoreErr := memstore.ApplyPendingRestore(
		context.Background(), cfg.Agents.Defaults.Workspace, cfg.Memory.DBPath,
	); restoreErr != nil {
		return fmt.Errorf("apply pending memory restore: %w", restoreErr)
	} else if restoreReport.Applied {
		logger.WarnCF("memory", "applied queued memory restore", map[string]any{
			"archive":         restoreReport.ArchiveName,
			"schema_version":  restoreReport.SchemaVersion,
			"migrated":        restoreReport.Migrated,
			"ledger_replaced": restoreReport.LedgerReplaced,
			"rollback_dir":    restoreReport.RollbackDir,
		})
	}

	resourceLock, lockErr := resourcelock.Acquire(
		context.Background(),
		lockDir,
		5*time.Second,
		resourcelock.PathSpec(homePath, resourcelock.Shared),
		resourcelock.PathSpec(configPath, resourcelock.Shared),
		resourcelock.PathSpec(cfg.Agents.Defaults.Workspace, resourcelock.Shared),
		resourcelock.PathSpec(
			memstore.ResolveDBPath(cfg.Agents.Defaults.Workspace, cfg.Memory.DBPath),
			resourcelock.Shared,
		),
	)
	if lockErr != nil {
		return fmt.Errorf("gateway resource lock: %w", lockErr)
	}
	defer resourceLock.Release()

	provider, modelID, err := createStartupProvider(cfg, allowEmptyStartup)
	if err != nil {
		return fmt.Errorf("error creating provider: %w", err)
	}

	if modelID != "" {
		cfg.Agents.Defaults.ModelName = modelID
	}

	msgBus := bus.NewMessageBus()
	var groupHistory *grouphistory.Store
	if cfg.Tools.IsToolEnabled("group_history") || cfg.Tools.IsToolEnabled("group_file") {
		store, ghErr := openGroupHistory(cfg)
		if ghErr != nil {
			logger.WarnCF("group-history", "failed to open group archive; feature disabled", map[string]any{
				"error": ghErr.Error(),
			})
		} else {
			groupHistory = store
			grouphistory.SetDefault(store)
		}
	}
	agentLoop := agent.NewAgentLoop(cfg, msgBus, provider, agent.WithGroupHistory(groupHistory))
	msgBus.SetEventPublisher(agentLoop.RuntimeEventBus())
	publishGatewayEvent(agentLoop, runtimeevents.KindGatewayStart, startedAt, nil)

	fmt.Println("\n📦 Agent Status:")
	startupStatus := collectGatewayStartupStatus(agentLoop.GetStartupInfo())
	fmt.Printf("  • Tools: %d loaded\n", startupStatus.toolsCount)
	fmt.Printf("  • Skills: %d/%d available\n", startupStatus.skillsAvailable, startupStatus.skillsTotal)

	logger.InfoCF("agent", "Agent initialized", startupStatus.logFields)

	runningServices, err := setupAndStartServices(
		homePath,
		cfg,
		agentLoop,
		msgBus,
		pidData.Token,
		listenResult,
		groupHistory,
	)
	if err != nil {
		return err
	}
	// Register dynamic readiness probes evaluated on each GET /ready request.
	runningServices.HealthServer.RegisterDynamicCheck("config", func(_ context.Context) (bool, string) {
		info, statErr := os.Stat(configPath)
		if statErr != nil {
			return false, "config file unavailable: " + statErr.Error()
		}
		if info.IsDir() {
			return false, "config path is a directory"
		}
		return true, "ok"
	})
	runningServices.HealthServer.RegisterDynamicCheck("channels", func(_ context.Context) (bool, string) {
		if runningServices.ChannelManager == nil {
			return false, "channel manager unavailable"
		}
		return true, fmt.Sprintf("%d enabled", len(runningServices.ChannelManager.GetEnabledChannels()))
	})
	runningServices.HealthServer.RegisterDynamicCheck("memstore", func(_ context.Context) (bool, string) {
		if !cfg.Memory.Enabled {
			return true, "disabled"
		}
		dbPath := memstore.ResolveDBPath(cfg.Agents.Defaults.Workspace, cfg.Memory.DBPath)
		if _, statErr := os.Stat(dbPath); statErr != nil {
			if os.IsNotExist(statErr) {
				if _, dirErr := os.Stat(filepath.Dir(dbPath)); dirErr != nil {
					return false, "memory dir unavailable: " + dirErr.Error()
				}
				return true, "not initialized"
			}
			return false, "memory db unavailable: " + statErr.Error()
		}
		return true, "ok"
	})

	// All services (channels + shared HTTP server) are up; mark the health
	// server ready so GET /ready reports "ready". The health endpoints are
	// mounted on the shared gateway mux, so Health.Server.Start() (which would
	// otherwise set this) is never called — we flip the flag explicitly here.
	runningServices.HealthServer.SetReady(true)
	publishGatewayEvent(agentLoop, runtimeevents.KindGatewayReady, startedAt, nil)
	closeListeners = false
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	stopMemoryAutoBackup := startMemoryAutoBackup(ctx, configPath)
	defer stopMemoryAutoBackup()

	// Setup manual reload channel for /reload endpoint
	manualReloadChan := make(chan struct{}, 1)
	runningServices.manualReloadChan = manualReloadChan
	reloadTrigger := func() error {
		if !runningServices.reloading.CompareAndSwap(false, true) {
			return fmt.Errorf("reload already in progress")
		}
		select {
		case manualReloadChan <- struct{}{}:
			return nil
		default:
			// Should not happen, but reset flag if channel is full
			runningServices.reloading.Store(false)
			return fmt.Errorf("reload already queued")
		}
	}
	runningServices.HealthServer.SetReloadFunc(reloadTrigger)
	agentLoop.SetReloadFunc(reloadTrigger)

	for _, bindHost := range listenResult.BindHosts {
		fmt.Printf("✓ Gateway started on %s\n", net.JoinHostPort(bindHost, strconv.Itoa(cfg.Gateway.Port)))
	}
	fmt.Println("Press Ctrl+C to stop")

	go agentLoop.Run(ctx)

	reloadState := newConfigReloadState(configPath)
	var configReloadChan <-chan struct{}
	stopWatch := func() {}
	if cfg.Gateway.HotReload {
		configReloadChan, stopWatch = setupConfigWatcherPolling(configPath, debug, reloadState)
		logger.Info("Config hot reload enabled")
	}
	defer stopWatch()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	for {
		select {
		case <-sigChan:
			logger.Info("Shutting down...")
			cancel()
			stopMemoryAutoBackup()
			shutdownGateway(runningServices, agentLoop, provider, msgBus, true)
			return nil
		case <-configReloadChan:
			if !runningServices.reloading.CompareAndSwap(false, true) {
				continue
			}
			reloadSig, sigErr := computeConfigFileSignature(configPath)
			newCfg, loadErr := config.LoadConfig(configPath)
			if loadErr != nil {
				logger.Errorf("Error loading changed config: %v", loadErr)
				runningServices.reloading.Store(false)
				continue
			}
			if valErr := newCfg.ValidateModelList(); valErr != nil {
				logger.Errorf("Config validation failed: %v", valErr)
				runningServices.reloading.Store(false)
				continue
			}
			reloadErr := executeReload(
				ctx,
				agentLoop,
				newCfg,
				&provider,
				runningServices,
				msgBus,
				allowEmptyStartup,
				debug,
			)
			if reloadErr != nil {
				logger.Errorf("Config reload failed: %v", reloadErr)
				continue
			}
			if sigErr == nil {
				reloadState.markApplied(reloadSig)
			}
			logger.Info("Config reload completed successfully")
		case <-manualReloadChan:
			logger.Info("Manual reload triggered via /reload endpoint")
			reloadSig, sigErr := computeConfigFileSignature(configPath)
			newCfg, err := config.LoadConfig(configPath)
			if err != nil {
				logger.Errorf("Error loading config for manual reload: %v", err)
				runningServices.reloading.Store(false)
				continue
			}
			if err = newCfg.ValidateModelList(); err != nil {
				logger.Errorf("Config validation failed: %v", err)
				runningServices.reloading.Store(false)
				continue
			}
			err = executeReload(ctx, agentLoop, newCfg, &provider, runningServices, msgBus, allowEmptyStartup, debug)
			if err != nil {
				logger.Errorf("Manual reload failed: %v", err)
			} else {
				if sigErr == nil {
					reloadState.markApplied(reloadSig)
				}
				logger.Info("Manual reload completed successfully")
			}
		}
	}
}

func preCheckConfig(cfg *config.Config) error {
	if cfg.Gateway.Port <= 0 || cfg.Gateway.Port > 65535 {
		return fmt.Errorf("invalid gateway port: %d, port must be between 1 and 65535", cfg.Gateway.Port)
	}
	return nil
}

type gatewayStartupStatus struct {
	toolsCount      int
	skillsAvailable int
	skillsTotal     int
	logFields       map[string]any
}

func collectGatewayStartupStatus(startupInfo map[string]any) gatewayStartupStatus {
	status := gatewayStartupStatus{logFields: map[string]any{}}

	if toolsInfo, ok := startupInfo["tools"].(map[string]any); ok {
		if count, ok := startupInfoInt(toolsInfo["count"]); ok {
			status.toolsCount = count
			status.logFields["tools_count"] = count
		}
	}

	if skillsInfo, ok := startupInfo["skills"].(map[string]any); ok {
		if total, ok := startupInfoInt(skillsInfo["total"]); ok {
			status.skillsTotal = total
			status.logFields["skills_total"] = total
		}
		if available, ok := startupInfoInt(skillsInfo["available"]); ok {
			status.skillsAvailable = available
			status.logFields["skills_available"] = available
		}
	}

	return status
}

func startupInfoInt(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int32:
		return int(v), true
	case int64:
		return int(v), true
	case float32:
		return int(v), true
	case float64:
		return int(v), true
	default:
		return 0, false
	}
}

func executeReload(
	ctx context.Context,
	agentLoop *agent.AgentLoop,
	newCfg *config.Config,
	provider *providers.LLMProvider,
	runningServices *services,
	msgBus *bus.MessageBus,
	allowEmptyStartup bool,
	debug bool,
) (err error) {
	startedAt := time.Now()
	publishGatewayEvent(agentLoop, runtimeevents.KindGatewayReloadStarted, startedAt, nil)
	defer runningServices.reloading.Store(false)
	defer func() {
		if err != nil {
			publishGatewayEvent(agentLoop, runtimeevents.KindGatewayReloadFailed, startedAt, err)
			return
		}
		publishGatewayEvent(agentLoop, runtimeevents.KindGatewayReloadCompleted, startedAt, nil)
	}()

	err = handleConfigReload(ctx, agentLoop, newCfg, provider, runningServices, msgBus, allowEmptyStartup, debug)
	return err
}

func createStartupProvider(
	cfg *config.Config,
	allowEmptyStartup bool,
) (providers.LLMProvider, string, error) {
	modelName := cfg.Agents.Defaults.GetModelName()
	if modelName == "" && allowEmptyStartup {
		reason := "no default model configured; gateway started in limited mode"
		fmt.Printf("⚠ Warning: %s\n", reason)
		logger.WarnCF("gateway", "Gateway started without default model", map[string]any{
			"limited_mode": true,
		})
		return &startupBlockedProvider{reason: reason}, "", nil
	}

	provider, modelID, err := providers.CreateProvider(cfg)
	if err != nil {
		return nil, "", err
	}
	return provider, modelID, nil
}

func proactiveAuthorize(token string) proactive.Authorize {
	return func(r *http.Request) bool {
		if r == nil {
			return false
		}
		supplied := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer"))
		if supplied == "" {
			supplied = strings.TrimSpace(r.Header.Get("X-PicoClaw-Token"))
		}
		if supplied == "" {
			supplied = strings.TrimSpace(r.URL.Query().Get("token"))
		}
		if supplied == "" || token == "" {
			return false
		}
		return subtle.ConstantTimeCompare([]byte(supplied), []byte(token)) == 1
	}
}

func newInternalSessionResetHandler(agentLoop *agent.AgentLoop, authToken string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
		supplied := ""
		if strings.HasPrefix(authHeader, "Bearer ") {
			supplied = strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
		}
		if authToken == "" || supplied == "" || subtle.ConstantTimeCompare([]byte(supplied), []byte(authToken)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if agentLoop == nil || agentLoop.GetRegistry() == nil {
			http.Error(w, "agent loop unavailable", http.StatusServiceUnavailable)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		defer func() { _ = r.Body.Close() }()

		var req struct {
			SessionKey string              `json:"session_key"`
			Messages   []providers.Message `json:"messages"`
			HasMsgs    bool                `json:"has_messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		sessionKey := strings.TrimSpace(req.SessionKey)
		if sessionKey == "" {
			http.Error(w, "session_key is required", http.StatusBadRequest)
			return
		}

		reg := agentLoop.GetRegistry()
		updated := 0
		for _, agentID := range reg.ListAgentIDs() {
			ag, ok := reg.GetAgent(agentID)
			if !ok || ag == nil || ag.Sessions == nil {
				continue
			}
			if req.HasMsgs {
				ag.Sessions.SetHistory(sessionKey, req.Messages)
			} else {
				ag.Sessions.SetHistory(sessionKey, nil)
				ag.Sessions.SetSummary(sessionKey, "")
			}
			updated++
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":          true,
			"session_key": sessionKey,
			"updated":     updated,
		})
	})
}

func newInternalCronRunHandler(runningServices *services, authToken string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
		supplied := ""
		if strings.HasPrefix(authHeader, "Bearer ") {
			supplied = strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
		}
		if authToken == "" || supplied == "" || subtle.ConstantTimeCompare([]byte(supplied), []byte(authToken)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if runningServices == nil || runningServices.CronService == nil {
			http.Error(w, "cron service unavailable", http.StatusServiceUnavailable)
			return
		}

		var req struct {
			ID string `json:"id"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		jobID := strings.TrimSpace(req.ID)
		if jobID == "" {
			http.Error(w, "id is required", http.StatusBadRequest)
			return
		}

		job, err := runningServices.CronService.RunJobNow(r.Context(), jobID)
		if err != nil {
			status := http.StatusInternalServerError
			errMsg := err.Error()
			switch {
			case strings.Contains(errMsg, "not found"):
				status = http.StatusNotFound
			case strings.Contains(errMsg, "already running"):
				status = http.StatusConflict
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": errMsg})
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{"job": job})
	})
}

func openGroupHistory(cfg *config.Config) (*grouphistory.Store, error) {
	workspace := cfg.WorkspacePath()
	root := filepath.Join(workspace, "group-history")
	dbPath := strings.TrimSpace(cfg.Tools.GroupHistory.DBPath)
	if dbPath != "" {
		if !filepath.IsAbs(dbPath) {
			dbPath = filepath.Join(workspace, dbPath)
		}
		root = filepath.Dir(dbPath)
	}
	return grouphistory.Open(grouphistory.Options{
		DBPath:        dbPath,
		Root:          root,
		RetentionDays: cfg.Tools.GroupHistory.EffectiveRetentionDays(),
		MaxFileBytes:  cfg.Tools.GroupHistory.EffectiveMaxFileBytes(),
	})
}

func setupAndStartServices(
	homePath string,
	cfg *config.Config,
	agentLoop *agent.AgentLoop,
	msgBus *bus.MessageBus,
	authToken string,
	listenResult netbind.OpenResult,
	groupHistory *grouphistory.Store,
) (*services, error) {
	runningServices := &services{
		GroupHistory: groupHistory,
		PairingStore: channels.NewPairingStore(homePath),
	}

	var err error
	runningServices.CronService, err = setupCronTool(agentLoop, msgBus, cfg)
	if err != nil {
		return nil, fmt.Errorf("error setting up cron service: %w", err)
	}
	if err = runningServices.CronService.Start(); err != nil {
		return nil, fmt.Errorf("error starting cron service: %w", err)
	}
	fmt.Println("✓ Cron service started")

	runningServices.MediaStore = media.NewFileMediaStoreWithCleanup(media.MediaCleanerConfig{
		Enabled:  cfg.Tools.MediaCleanup.Enabled,
		MaxAge:   time.Duration(cfg.Tools.MediaCleanup.MaxAge) * time.Minute,
		Interval: time.Duration(cfg.Tools.MediaCleanup.Interval) * time.Minute,
		Dir:      media.WorkspaceMediaDir(cfg.WorkspacePath()),
	})
	if fms, ok := runningServices.MediaStore.(*media.FileMediaStore); ok {
		fms.Start()
	}

	runningServices.ChannelManager, err = channels.NewManager(
		cfg,
		msgBus,
		runningServices.MediaStore,
		channels.WithRuntimeEvents(agentLoop.RuntimeEventBus()),
		channels.WithPairingStore(runningServices.PairingStore),
	)
	if err != nil {
		if fms, ok := runningServices.MediaStore.(*media.FileMediaStore); ok {
			fms.Stop()
		}
		return nil, fmt.Errorf("error creating channel manager: %w", err)
	}

	agentLoop.SetChannelManager(runningServices.ChannelManager)
	agentLoop.SetMediaStore(runningServices.MediaStore)

	runningServices.HeartbeatService = heartbeat.NewHeartbeatService(
		cfg.WorkspacePath(),
		cfg.Heartbeat.Interval,
		cfg.Heartbeat.Enabled,
	)
	runningServices.HeartbeatService.SetBus(msgBus)
	runningServices.HeartbeatService.SetQuietHours(cfg.Heartbeat.QuietHours)
	runningServices.HeartbeatService.SetMetaHandler(createHeartbeatHandler(agentLoop))
	runningServices.HeartbeatService.SetResponseSender(createHeartbeatResponseSender(runningServices.ChannelManager))
	runningServices.HeartbeatService.SetProactiveProvider(agentLoop.ProactiveRecallProvider())
	runningServices.HeartbeatService.SetProactiveDestProvider(agentLoop.ProactiveRecallForDestProvider())
	if err = runningServices.HeartbeatService.Start(); err != nil {
		return nil, fmt.Errorf("error starting heartbeat service: %w", err)
	}
	fmt.Println("✓ Heartbeat service started")

	if service, serviceErr := buildProactiveService(runningServices.ChannelManager, cfg); serviceErr != nil {
		logger.WarnCF("proactive", "failed to load delivery targets; proactive API disabled", map[string]any{
			"error": serviceErr.Error(),
		})
	} else {
		runningServices.Proactive = service
		runningServices.HeartbeatService.SetProactiveTargetProvider(proactivePrivateTargetProvider(service.Registry()))
		agentLoop.SetProactiveSync(proactive.NewSessionSyncFromConfig(service, cfg.ProactiveDelivery))
	}

	transcriber := asr.DetectTranscriber(cfg)
	if transcriber != nil {
		if amt, ok := transcriber.(*asr.AudioModelTranscriber); ok {
			amt.SetUsageRecorder(func(model string, info *providers.UsageInfo) {
				if ledger := agentLoop.UsageLedger(); ledger != nil && info != nil {
					total := info.TotalTokens
					if total <= 0 {
						total = info.PromptTokens + info.CompletionTokens
					}
					ledger.Record(usage.Record{
						Model:            model,
						Purpose:          "asr",
						PromptTokens:     info.PromptTokens,
						CompletionTokens: info.CompletionTokens,
						TotalTokens:      total,
						CacheReadTokens:  info.CachedPromptTokens(),
					})
				}
			})
		}
		agentLoop.SetTranscriber(transcriber)
		logger.InfoCF("voice", "Transcription enabled (agent-level)", map[string]any{"provider": transcriber.Name()})
	}

	ttsAvailable := tts.DetectTTS(cfg) != nil

	enabledChannels := runningServices.ChannelManager.GetEnabledChannels()
	if len(enabledChannels) > 0 {
		fmt.Printf("✓ Channels enabled: %s\n", enabledChannels)
	} else {
		fmt.Println("⚠ Warning: No channels enabled")
	}

	runningServices.authToken = authToken
	runningServices.HealthServer = health.NewServer(listenResult.ProbeHost, cfg.Gateway.Port, authToken)

	var listenAddr string
	if len(listenResult.Listeners) > 0 {
		listenAddr = listenResult.Listeners[0].Addr().String()
	} else {
		listenAddr = net.JoinHostPort(listenResult.ProbeHost, strconv.Itoa(cfg.Gateway.Port))
	}
	runningServices.ChannelManager.SetupHTTPServerListeners(
		listenResult.Listeners,
		listenAddr,
		runningServices.HealthServer,
	)

	runningServices.ChannelManager.RegisterHTTPHandler(
		"/api/internal/cron/run",
		newInternalCronRunHandler(runningServices, authToken),
	)
	runningServices.ChannelManager.RegisterHTTPHandler(
		"/api/internal/events/stream",
		newInternalEventsStreamHandler(agentLoop, authToken),
	)
	runningServices.ChannelManager.RegisterHTTPHandler(
		"/api/internal/logs/stream",
		newInternalLogsStreamHandler(gatewayLogFilePath(), authToken),
	)
	runningServices.ChannelManager.RegisterHTTPHandler(
		"/api/internal/usage/summary",
		newInternalUsageSummaryHandler(agentLoop, authToken),
	)
	runningServices.ChannelManager.RegisterHTTPHandler(
		"/api/internal/session/reset",
		newInternalSessionResetHandler(agentLoop, authToken),
	)

	if runningServices.Proactive != nil {
		allowHTTP := cfg.ProactiveDelivery.Enabled && cfg.ProactiveDelivery.AllowHTTP
		authorize := proactiveAuthorize(authToken)
		runningServices.ProactiveHTTP = proactive.NewHTTPHandler(runningServices.Proactive, authorize, allowHTTP)
		runningServices.ProactiveTargetsHTTP = proactive.NewTargetsHTTPHandler(
			runningServices.Proactive.Registry(), authorize, allowHTTP,
		)
		runningServices.ChannelManager.RegisterHTTPHandler("/api/proactive/send", runningServices.ProactiveHTTP)
		runningServices.ChannelManager.RegisterHTTPHandler(
			"/api/proactive/targets",
			runningServices.ProactiveTargetsHTTP,
		)
	}

	if err = runningServices.ChannelManager.StartAll(context.Background()); err != nil {
		return nil, fmt.Errorf("error starting channels: %w", err)
	}
	agentLoop.NotifyInterruptedTurns(context.Background())

	logChannelVoiceCapabilities(runningServices.ChannelManager, transcriber != nil, ttsAvailable)

	if transcriber != nil {
		// Start Voice Agent Orchestrator after channels are ready.
		vaCtx, vaCancel := context.WithCancel(context.Background())
		runningServices.VoiceAgentCancel = vaCancel
		voiceAgent := asr.NewAgent(msgBus, transcriber)
		voiceAgent.Start(vaCtx)
	}

	healthAddr := net.JoinHostPort(listenResult.ProbeHost, strconv.Itoa(cfg.Gateway.Port))
	fmt.Printf(
		"✓ Health endpoints available at http://%s/health, /ready and /reload (POST)\n",
		healthAddr,
	)

	stateManager := state.NewManager(cfg.WorkspacePath())
	runningServices.DeviceService = devices.NewService(devices.Config{
		Enabled:       cfg.Devices.Enabled,
		MonitorUSB:    cfg.Devices.MonitorUSB,
		NotifyChannel: cfg.Devices.NotifyChannel,
		NotifyChatID:  cfg.Devices.NotifyChatID,
		RevealSerial:  cfg.Devices.RevealSerial,
	}, stateManager)
	runningServices.DeviceService.SetBus(msgBus)
	if err = runningServices.DeviceService.Start(context.Background()); err != nil {
		logger.ErrorCF("device", "Error starting device service", map[string]any{"error": err.Error()})
	} else if cfg.Devices.Enabled {
		fmt.Println("✓ Device event service started")
	}

	return runningServices, nil
}

func stopAndCleanupServices(runningServices *services, shutdownTimeout time.Duration, isReload bool) {
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer shutdownCancel()

	// reload should not stop channel manager
	if !isReload && runningServices.ChannelManager != nil {
		runningServices.ChannelManager.StopAll(shutdownCtx)
	}
	if runningServices.VoiceAgentCancel != nil {
		runningServices.VoiceAgentCancel()
	}
	if runningServices.DeviceService != nil {
		runningServices.DeviceService.Stop()
	}
	if runningServices.HeartbeatService != nil {
		runningServices.HeartbeatService.Stop()
	}
	if runningServices.CronService != nil {
		runningServices.CronService.Stop()
	}
	if runningServices.MediaStore != nil {
		if fms, ok := runningServices.MediaStore.(*media.FileMediaStore); ok {
			fms.Stop()
		}
	}
	if !isReload && runningServices.GroupHistory != nil {
		grouphistory.SetDefault(nil)
		_ = runningServices.GroupHistory.Close()
		runningServices.GroupHistory = nil
	}
}

func shutdownGateway(
	runningServices *services,
	agentLoop *agent.AgentLoop,
	provider providers.LLMProvider,
	msgBus *bus.MessageBus,
	fullShutdown bool,
) {
	publishGatewayEvent(agentLoop, runtimeevents.KindGatewayShutdown, time.Time{}, nil)

	stopAndCleanupServices(runningServices, gracefulShutdownTimeout, false)

	if agentLoop != nil {
		agentLoop.Stop()
	}

	if fullShutdown && msgBus != nil {
		msgBus.Close()
	}

	if agentLoop != nil {
		agentLoop.Close()
	}

	if cp, ok := provider.(providers.StatefulProvider); ok && fullShutdown {
		cp.Close()
	}

	logger.Info("✓ Gateway stopped")
}

type reloadCandidate struct {
	provider         providers.LLMProvider
	cronService      *cron.CronService
	cronTool         *tools.CronTool
	heartbeatService *heartbeat.HeartbeatService
	mediaStore       media.MediaStore
	deviceService    *devices.Service
	proactiveService *proactive.Service
	transcriber      asr.Transcriber
	startedCron      bool
	startedHeartbeat bool
	startedMedia     bool
	startedDevice    bool
}

func closeReloadProvider(provider providers.LLMProvider) {
	if provider == nil {
		return
	}
	if stateful, ok := provider.(providers.StatefulProvider); ok {
		stateful.Close()
	}
}

func prepareReloadCandidate(
	al *agent.AgentLoop,
	msgBus *bus.MessageBus,
	cfg *config.Config,
	allowEmptyStartup bool,
	runningServices *services,
) (*reloadCandidate, error) {
	newModel := cfg.Agents.Defaults.ModelName
	newProvider, newModelID, err := createStartupProvider(cfg, allowEmptyStartup)
	if err != nil {
		return nil, fmt.Errorf("error creating new provider: %w", err)
	}
	if newModelID != "" {
		cfg.Agents.Defaults.ModelName = newModelID
	}
	logger.Infof(" New model is '%s'", newModel)
	cand := &reloadCandidate{
		provider:    newProvider,
		transcriber: asr.DetectTranscriber(cfg),
	}
	cleanup := func() {
		cand.cleanup()
	}

	cronSvc, cronTool, err := buildCronService(al, msgBus, cfg)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("error setting up cron service: %w", err)
	}
	cand.cronService = cronSvc
	cand.cronTool = cronTool

	hb := heartbeat.NewHeartbeatService(
		cfg.WorkspacePath(),
		cfg.Heartbeat.Interval,
		cfg.Heartbeat.Enabled,
	)
	hb.SetBus(msgBus)
	hb.SetQuietHours(cfg.Heartbeat.QuietHours)
	hb.SetMetaHandler(createHeartbeatHandler(al))
	hb.SetResponseSender(createHeartbeatResponseSender(runningServices.ChannelManager))
	hb.SetProactiveProvider(al.ProactiveRecallProvider())
	hb.SetProactiveDestProvider(al.ProactiveRecallForDestProvider())
	cand.heartbeatService = hb

	cand.mediaStore = media.NewFileMediaStoreWithCleanup(media.MediaCleanerConfig{
		Enabled:  cfg.Tools.MediaCleanup.Enabled,
		MaxAge:   time.Duration(cfg.Tools.MediaCleanup.MaxAge) * time.Minute,
		Interval: time.Duration(cfg.Tools.MediaCleanup.Interval) * time.Minute,
		Dir:      media.WorkspaceMediaDir(cfg.WorkspacePath()),
	})

	stateManager := state.NewManager(cfg.WorkspacePath())
	dev := devices.NewService(devices.Config{
		Enabled:       cfg.Devices.Enabled,
		MonitorUSB:    cfg.Devices.MonitorUSB,
		NotifyChannel: cfg.Devices.NotifyChannel,
		NotifyChatID:  cfg.Devices.NotifyChatID,
		RevealSerial:  cfg.Devices.RevealSerial,
	}, stateManager)
	dev.SetBus(msgBus)
	cand.deviceService = dev

	if runningServices.ChannelManager != nil {
		svc, svcErr := buildProactiveService(runningServices.ChannelManager, cfg)
		if svcErr != nil {
			cleanup()
			return nil, fmt.Errorf("error building proactive service: %w", svcErr)
		}
		svc.SetEnabled(cfg.ProactiveDelivery.Enabled)
		hb.SetProactiveTargetProvider(proactivePrivateTargetProvider(svc.Registry()))
		cand.proactiveService = svc
	}
	return cand, nil
}

func proactivePrivateTargetProvider(reg *proactive.Registry) heartbeat.ProactiveTargetProvider {
	if reg == nil {
		return nil
	}
	return func(_ context.Context) []heartbeat.Destination {
		targets := reg.List()
		out := make([]heartbeat.Destination, 0, len(targets))
		for _, t := range targets {
			if !bus.IsPrivateChatType(t.ChatType) {
				continue
			}
			out = append(out, heartbeat.Destination{
				Channel:  t.Channel,
				ChatID:   t.ChatID,
				ChatType: t.ChatType,
			})
		}
		return out
	}
}

func (c *reloadCandidate) start(ctx context.Context) error {
	if err := c.cronService.Start(); err != nil {
		return fmt.Errorf("error starting cron service: %w", err)
	}
	c.startedCron = true
	if err := c.heartbeatService.Start(); err != nil {
		return fmt.Errorf("error starting heartbeat service: %w", err)
	}
	c.startedHeartbeat = true
	if fms, ok := c.mediaStore.(*media.FileMediaStore); ok {
		fms.Start()
		c.startedMedia = true
	}
	if c.deviceService != nil {
		if err := c.deviceService.Start(ctx); err != nil {
			return fmt.Errorf("error starting device service: %w", err)
		}
		c.startedDevice = true
	}
	return nil
}

func (c *reloadCandidate) cleanup() {
	if c == nil {
		return
	}
	if c.startedDevice && c.deviceService != nil {
		c.deviceService.Stop()
	}
	if c.startedHeartbeat && c.heartbeatService != nil {
		c.heartbeatService.Stop()
	}
	if c.startedCron && c.cronService != nil {
		c.cronService.Stop()
	}
	if c.startedMedia {
		if fms, ok := c.mediaStore.(*media.FileMediaStore); ok {
			fms.Stop()
		}
	}
	if c.provider != nil {
		closeReloadProvider(c.provider)
		c.provider = nil
	}
}

func handleConfigReload(
	ctx context.Context,
	al *agent.AgentLoop,
	newCfg *config.Config,
	providerRef *providers.LLMProvider,
	runningServices *services,
	msgBus *bus.MessageBus,
	allowEmptyStartup bool,
	debug bool,
) error {
	logger.Info("🔄 Config file changed, reloading...")
	if runningServices.ChannelManager == nil {
		return fmt.Errorf("channel manager is unavailable")
	}
	oldCfg := al.GetConfig()
	if oldCfg == nil {
		return fmt.Errorf("current agent config is unavailable")
	}

	// Prepare the full candidate set before touching the live generation.
	// Failures during preparation leave the old generation untouched.
	cand, err := prepareReloadCandidate(al, msgBus, newCfg, allowEmptyStartup, runningServices)
	if err != nil {
		return err
	}

	// Stop the old Cron and Heartbeat services before starting the new
	// generation so overlapping instances never duplicate scheduled triggers
	// or leak background goroutines.
	var stoppedOldHeartbeat, stoppedOldCron bool
	if runningServices.HeartbeatService != nil {
		runningServices.HeartbeatService.Stop()
		stoppedOldHeartbeat = true
	}
	if runningServices.CronService != nil {
		runningServices.CronService.Stop()
		stoppedOldCron = true
	}
	restartOldSchedulers := func() {
		if stoppedOldCron && runningServices.CronService != nil {
			if restartErr := runningServices.CronService.Start(); restartErr != nil {
				logger.Errorf("  ⚠ Failed to restart previous cron service: %v", restartErr)
			}
		}
		if stoppedOldHeartbeat && runningServices.HeartbeatService != nil {
			if restartErr := runningServices.HeartbeatService.Start(); restartErr != nil {
				logger.Errorf("  ⚠ Failed to restart previous heartbeat service: %v", restartErr)
			}
		}
	}

	if err = cand.start(ctx); err != nil {
		cand.cleanup()
		restartOldSchedulers()
		return fmt.Errorf("error starting reload candidates: %w", err)
	}

	if err = runningServices.ChannelManager.Reload(ctx, newCfg); err != nil {
		cand.cleanup()
		restartOldSchedulers()
		return fmt.Errorf("error reload channels: %w", err)
	}

	reloadCtx, reloadCancel := context.WithTimeout(context.Background(), providerReloadTimeout)
	defer reloadCancel()
	if err = al.ReloadProviderAndConfig(reloadCtx, cand.provider, newCfg); err != nil {
		if rollbackErr := runningServices.ChannelManager.Reload(ctx, oldCfg); rollbackErr != nil {
			logger.Errorf("  ⚠ Failed to restore previous channels: %v", rollbackErr)
			cand.cleanup()
			restartOldSchedulers()
			return fmt.Errorf("error reloading agent loop: %w (channel rollback failed: %v)", err, rollbackErr)
		}
		cand.cleanup()
		restartOldSchedulers()
		return fmt.Errorf("error reloading agent loop: %w", err)
	}

	// Agent now owns the new provider.
	*providerRef = cand.provider
	cand.provider = nil

	// Retire remaining services from the old generation after the new one is live.
	if runningServices.VoiceAgentCancel != nil {
		runningServices.VoiceAgentCancel()
		runningServices.VoiceAgentCancel = nil
	}
	if runningServices.DeviceService != nil {
		runningServices.DeviceService.Stop()
	}
	if fms, ok := runningServices.MediaStore.(*media.FileMediaStore); ok {
		fms.Stop()
	}

	runningServices.CronService = cand.cronService
	runningServices.HeartbeatService = cand.heartbeatService
	runningServices.MediaStore = cand.mediaStore
	runningServices.DeviceService = cand.deviceService
	cand.cronService = nil
	cand.heartbeatService = nil
	cand.mediaStore = nil
	cand.deviceService = nil

	if cand.cronTool != nil && newCfg.Tools.IsToolEnabled("cron") {
		al.RegisterTool(cand.cronTool)
	}
	runningServices.ChannelManager.SetMediaStore(runningServices.MediaStore)
	al.SetMediaStore(runningServices.MediaStore)
	al.SetChannelManager(runningServices.ChannelManager)

	if cand.proactiveService != nil {
		runningServices.Proactive = cand.proactiveService
		allowHTTP := newCfg.ProactiveDelivery.Enabled && newCfg.ProactiveDelivery.AllowHTTP
		authorize := proactiveAuthorize(runningServices.authToken)
		runningServices.ProactiveHTTP = proactive.NewHTTPHandler(cand.proactiveService, authorize, allowHTTP)
		runningServices.ProactiveTargetsHTTP = proactive.NewTargetsHTTPHandler(
			cand.proactiveService.Registry(), authorize, allowHTTP,
		)
		runningServices.ChannelManager.RegisterHTTPHandler("/api/proactive/send", runningServices.ProactiveHTTP)
		runningServices.ChannelManager.RegisterHTTPHandler(
			"/api/proactive/targets",
			runningServices.ProactiveTargetsHTTP,
		)
		registerProactiveBots(cand.proactiveService, runningServices.ChannelManager)
		al.SetProactiveSync(proactive.NewSessionSyncFromConfig(cand.proactiveService, newCfg.ProactiveDelivery))
	}

	al.SetTranscriber(cand.transcriber)
	if cand.transcriber != nil {
		logger.InfoCF(
			"voice",
			"Transcription re-enabled (agent-level)",
			map[string]any{"provider": cand.transcriber.Name()},
		)
		vaCtx, vaCancel := context.WithCancel(context.Background())
		runningServices.VoiceAgentCancel = vaCancel
		voiceAgent := asr.NewAgent(msgBus, cand.transcriber)
		voiceAgent.Start(vaCtx)
	} else {
		logger.InfoCF("voice", "Transcription disabled", nil)
	}

	ttsAvailable := tts.DetectTTS(newCfg) != nil
	logChannelVoiceCapabilities(runningServices.ChannelManager, cand.transcriber != nil, ttsAvailable)
	fmt.Println("  ✓ Services, channels and agent reloaded successfully")
	logger.Info("  ✓ Provider, configuration, and services reloaded successfully (thread-safe)")

	if !debug {
		effectiveLogLevel := config.EffectiveGatewayLogLevel(newCfg)
		logger.SetLevelFromString(effectiveLogLevel)
		logger.Infof("Log level changing from current to %q", effectiveLogLevel)
	}
	return nil
}

type configReloadState struct {
	configPath string
	mu         sync.Mutex
	appliedSig string
}

func newConfigReloadState(configPath string) *configReloadState {
	state := &configReloadState{configPath: configPath}
	if sig, err := computeConfigFileSignature(configPath); err == nil {
		state.appliedSig = sig
	}
	return state
}

func (s *configReloadState) markApplied(sig string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.appliedSig = sig
	s.mu.Unlock()
}

func (s *configReloadState) applied() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.appliedSig
}

// computeConfigFileSignature hashes the main config and paired security file
// so credential-only rotations are observed as a new configuration generation.
func computeConfigFileSignature(configPath string) (string, error) {
	h := sha256.New()
	paths := []string{configPath, config.SecurityPath(configPath)}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err == nil {
			_, _ = h.Write([]byte("present:"))
			_, _ = h.Write(data)
		} else if os.IsNotExist(err) {
			_, _ = h.Write([]byte("missing:"))
		} else {
			return "", err
		}
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func setupConfigWatcherPolling(
	configPath string,
	debug bool,
	state *configReloadState,
) (chan struct{}, func()) {
	return setupConfigWatcherPollingInterval(configPath, debug, state, 2*time.Second)
}

func setupConfigWatcherPollingInterval(
	configPath string,
	debug bool,
	state *configReloadState,
	interval time.Duration,
) (chan struct{}, func()) {
	configChan := make(chan struct{}, 1)
	stop := make(chan struct{})
	done := make(chan struct{})

	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				sig, err := computeConfigFileSignature(configPath)
				if err != nil {
					if debug {
						logger.Debugf("Config watcher failed to read config generation: %v", err)
					}
					continue
				}
				if sig == state.applied() {
					continue
				}
				if debug {
					logger.Debugf("🔍 Config file change detected")
				}
				select {
				case configChan <- struct{}{}:
				default:
				}
			case <-stop:
				return
			}
		}
	}()

	stopFunc := func() {
		close(stop)
		<-done
	}
	return configChan, stopFunc
}

func buildCronService(
	agentLoop *agent.AgentLoop,
	msgBus *bus.MessageBus,
	cfg *config.Config,
) (*cron.CronService, *tools.CronTool, error) {
	workspace := cfg.WorkspacePath()
	execTimeout := time.Duration(cfg.Tools.Cron.ExecTimeoutMinutes) * time.Minute
	cronStorePath := filepath.Join(workspace, "cron", "jobs.json")

	cronService := cron.NewCronService(cronStorePath, nil)

	// Always construct the executor so already-persisted jobs still run when
	// the agent-facing cron tool is disabled. Disabling the tool only hides
	// creation/management from the agent; it must not turn scheduled jobs into
	// silent no-ops.
	cronTool, err := tools.NewCronTool(
		cronService, agentLoop, msgBus, workspace, cfg.Agents.Defaults.RestrictToWorkspace, execTimeout, cfg,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("critical error during CronTool initialization: %w", err)
	}
	cronService.SetOnJob(func(job *cron.CronJob) (string, error) {
		return cronTool.ExecuteJob(context.Background(), job)
	})
	return cronService, cronTool, nil
}

func setupCronTool(
	agentLoop *agent.AgentLoop,
	msgBus *bus.MessageBus,
	cfg *config.Config,
) (*cron.CronService, error) {
	cronService, cronTool, err := buildCronService(agentLoop, msgBus, cfg)
	if err != nil {
		return nil, err
	}
	if cfg.Tools.IsToolEnabled("cron") {
		agentLoop.RegisterTool(cronTool)
	}
	return cronService, nil
}

func registerProactiveBots(service *proactive.Service, cm *channels.Manager) {
	if service == nil || cm == nil {
		return
	}
	for _, name := range cm.GetEnabledChannels() {
		channelName := name
		service.RegisterBot(
			channelName,
			func(ctx context.Context, msg bus.OutboundMessage) error {
				return cm.SendMessage(ctx, msg)
			},
			func(ctx context.Context, msg bus.OutboundMediaMessage) error {
				return cm.SendMedia(ctx, msg)
			},
		)
	}
}

func buildProactiveService(cm *channels.Manager, cfg *config.Config) (*proactive.Service, error) {
	if cfg == nil || cm == nil {
		return nil, fmt.Errorf("proactive service requires config and channel manager")
	}
	registry, err := proactive.NewRegistryFromConfig(cfg.ProactiveDelivery, cfg.WorkspacePath())
	if err != nil {
		return nil, err
	}
	service := proactive.NewService(
		registry,
		func(ctx context.Context, msg bus.OutboundMessage) error {
			return cm.SendMessage(ctx, msg)
		},
		func(ctx context.Context, msg bus.OutboundMediaMessage) error {
			return cm.SendMedia(ctx, msg)
		},
	)
	service.SetSendReceiptFunc(func(ctx context.Context, msg bus.OutboundMessage) (proactive.DeliveryReceipt, error) {
		res := cm.SendMessageResult(ctx, msg)
		receipt := proactive.DeliveryReceipt{}
		if len(res.MessageIDs) > 0 {
			receipt.MessageID = res.MessageIDs[0]
		}
		switch res.State {
		case channels.DeliveryConfirmed:
			receipt.Outcome = proactive.OutcomeSent
			return receipt, nil
		case channels.DeliveryPartial:
			receipt.Outcome = proactive.OutcomePartial
			return receipt, nil
		case channels.DeliveryUnknown:
			receipt.Outcome = proactive.OutcomeUnknown
			return receipt, nil
		default:
			receipt.Outcome = proactive.OutcomeFailed
			if res.Err != nil {
				return receipt, res.Err
			}
			return receipt, channels.ErrSendFailed
		}
	})
	registerProactiveBots(service, cm)
	service.SetEnabled(cfg.ProactiveDelivery.Enabled)
	return service, nil
}

func createHeartbeatHandler(agentLoop *agent.AgentLoop) heartbeat.HeartbeatMetaHandler {
	return func(prompt string, dest heartbeat.Destination) *tools.ToolResult {
		response, err := agentLoop.ProcessHeartbeatWithDestination(
			context.Background(), prompt, dest.Channel, dest.ChatID, dest.ChatType,
		)
		if err != nil {
			return tools.ErrorResult(fmt.Sprintf("Heartbeat error: %v", err))
		}
		if strings.TrimSpace(response) == "HEARTBEAT_OK" {
			return tools.SilentResult("Heartbeat OK")
		}
		// Normal replies flow through the synchronous, failure-aware send path.
		return &tools.ToolResult{ForUser: response}
	}
}

func heartbeatOutcomeForDelivery(state channels.DeliveryState) heartbeat.ProactiveOutcome {
	switch state {
	case channels.DeliveryConfirmed:
		return heartbeat.ProactiveSent
	case channels.DeliveryUnknown, channels.DeliveryPartial:
		return heartbeat.ProactiveUnknown
	default:
		return heartbeat.ProactiveFailed
	}
}

func createHeartbeatResponseSender(cm *channels.Manager) heartbeat.ResponseSender {
	if cm == nil {
		return nil
	}
	return func(ctx context.Context, dest heartbeat.Destination, content string) heartbeat.ProactiveOutcome {
		outCtx := bus.NewOutboundContext(dest.Channel, dest.ChatID, "")
		outCtx.ChatType = dest.ChatType
		msg := bus.NormalizeOutboundMessage(bus.OutboundMessage{
			Context: outCtx,
			Content: content,
		})
		res := cm.SendMessageResult(ctx, msg)
		return heartbeatOutcomeForDelivery(res.State)
	}
}
