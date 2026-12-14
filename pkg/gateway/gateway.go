package gateway

import (
	"context"
	"crypto/subtle"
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
		logger.WarnC("statebackup", "A full-installation restore is pending; restart the PicoClaw launcher or run `picoclaw memory restore --full --archive <name> --yes --apply`")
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

	resourceLock, lockErr := resourcelock.Acquire(context.Background(), lockDir, 5*time.Second,
		resourcelock.PathSpec(homePath, resourcelock.Shared),
		resourcelock.PathSpec(configPath, resourcelock.Shared),
		resourcelock.PathSpec(cfg.Agents.Defaults.Workspace, resourcelock.Shared),
		resourcelock.PathSpec(memstore.ResolveDBPath(cfg.Agents.Defaults.Workspace, cfg.Memory.DBPath), resourcelock.Shared))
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

	runningServices, err := setupAndStartServices(cfg, agentLoop, msgBus, pidData.Token, listenResult, groupHistory)
	if err != nil {
		return err
	}
	// All services (channels + shared HTTP server) are up; mark the health
	// server ready so GET /ready reports "ready". The health endpoints are
	// mounted on the shared gateway mux, so Health.Server.Start() (which would
	// otherwise set this) is never called — we flip the flag explicitly here.
	runningServices.HealthServer.SetReady(true)
	publishGatewayEvent(agentLoop, runtimeevents.KindGatewayReady, startedAt, nil)
	closeListeners = false
	stopMemoryAutoBackup := startMemoryAutoBackup(configPath)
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

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go agentLoop.Run(ctx)

	var configReloadChan <-chan *config.Config
	stopWatch := func() {}
	if cfg.Gateway.HotReload {
		configReloadChan, stopWatch = setupConfigWatcherPolling(configPath, debug)
		logger.Info("Config hot reload enabled")
	}
	defer stopWatch()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	for {
		select {
		case <-sigChan:
			logger.Info("Shutting down...")
			shutdownGateway(runningServices, agentLoop, provider, msgBus, true)
			return nil
		case newCfg := <-configReloadChan:
			if !runningServices.reloading.CompareAndSwap(false, true) {
				logger.Warn("Config reload skipped: another reload is in progress")
				continue
			}
			err := executeReload(ctx, agentLoop, newCfg, &provider, runningServices, msgBus, allowEmptyStartup, debug)
			if err != nil {
				logger.Errorf("Config reload failed: %v", err)
			}
		case <-manualReloadChan:
			logger.Info("Manual reload triggered via /reload endpoint")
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
	cfg *config.Config,
	agentLoop *agent.AgentLoop,
	msgBus *bus.MessageBus,
	authToken string,
	listenResult netbind.OpenResult,
	groupHistory *grouphistory.Store,
) (*services, error) {
	runningServices := &services{GroupHistory: groupHistory}

	execTimeout := time.Duration(cfg.Tools.Cron.ExecTimeoutMinutes) * time.Minute
	var err error
	runningServices.CronService, err = setupCronTool(
		agentLoop,
		msgBus,
		cfg.WorkspacePath(),
		cfg.Agents.Defaults.RestrictToWorkspace,
		execTimeout,
		cfg,
	)
	if err != nil {
		return nil, fmt.Errorf("error setting up cron service: %w", err)
	}
	if err = runningServices.CronService.Start(); err != nil {
		return nil, fmt.Errorf("error starting cron service: %w", err)
	}
	fmt.Println("✓ Cron service started")

	runningServices.HeartbeatService = heartbeat.NewHeartbeatService(
		cfg.WorkspacePath(),
		cfg.Heartbeat.Interval,
		cfg.Heartbeat.Enabled,
	)
	runningServices.HeartbeatService.SetBus(msgBus)
	runningServices.HeartbeatService.SetMetaHandler(createHeartbeatHandler(agentLoop))
	runningServices.HeartbeatService.SetResponseSender(createHeartbeatResponseSender(runningServices.ChannelManager))
	runningServices.HeartbeatService.SetProactiveProvider(agentLoop.ProactiveRecallProvider())
	if err = runningServices.HeartbeatService.Start(); err != nil {
		return nil, fmt.Errorf("error starting heartbeat service: %w", err)
	}
	fmt.Println("✓ Heartbeat service started")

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
	)
	if err != nil {
		if fms, ok := runningServices.MediaStore.(*media.FileMediaStore); ok {
			fms.Stop()
		}
		return nil, fmt.Errorf("error creating channel manager: %w", err)
	}

	agentLoop.SetChannelManager(runningServices.ChannelManager)
	agentLoop.SetMediaStore(runningServices.MediaStore)

	if service, serviceErr := buildProactiveService(runningServices.ChannelManager, cfg); serviceErr != nil {
		logger.WarnCF("proactive", "failed to load delivery targets; proactive API disabled", map[string]any{
			"error": serviceErr.Error(),
		})
	} else {
		runningServices.Proactive = service
		agentLoop.SetProactiveSync(proactive.NewSessionSyncFromConfig(service, cfg.ProactiveDelivery))
	}

	transcriber := asr.DetectTranscriber(cfg)
	if transcriber != nil {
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

	if runningServices.Proactive != nil {
		allowHTTP := cfg.ProactiveDelivery.Enabled && cfg.ProactiveDelivery.AllowHTTP
		authorize := proactiveAuthorize(authToken)
		runningServices.ProactiveHTTP = proactive.NewHTTPHandler(runningServices.Proactive, authorize, allowHTTP)
		runningServices.ProactiveTargetsHTTP = proactive.NewTargetsHTTPHandler(
			runningServices.Proactive.Registry(), authorize, allowHTTP,
		)
		runningServices.ChannelManager.RegisterHTTPHandler("/api/proactive/send", runningServices.ProactiveHTTP)
		runningServices.ChannelManager.RegisterHTTPHandler("/api/proactive/targets", runningServices.ProactiveTargetsHTTP)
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

	if cp, ok := provider.(providers.StatefulProvider); ok && fullShutdown {
		cp.Close()
	}

	stopAndCleanupServices(runningServices, gracefulShutdownTimeout, false)

	if fullShutdown && msgBus != nil {
		msgBus.Close()
	}

	agentLoop.Stop()
	agentLoop.Close()

	logger.Info("✓ Gateway stopped")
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

	newModel := newCfg.Agents.Defaults.ModelName

	logger.Infof(" New model is '%s', recreating provider...", newModel)

	logger.Info("  Stopping all services...")
	stopAndCleanupServices(runningServices, serviceShutdownTimeout, true)

	newProvider, newModelID, err := createStartupProvider(newCfg, allowEmptyStartup)
	if err != nil {
		logger.Errorf("  ⚠ Error creating new provider: %v", err)
		logger.Warn("  Attempting to restart services with old provider and config...")
		if restartErr := restartServices(al, runningServices, msgBus); restartErr != nil {
			logger.Errorf("  ⚠ Failed to restart services: %v", restartErr)
		}
		return fmt.Errorf("error creating new provider: %w", err)
	}

	if newModelID != "" {
		newCfg.Agents.Defaults.ModelName = newModelID
	}

	reloadCtx, reloadCancel := context.WithTimeout(context.Background(), providerReloadTimeout)
	defer reloadCancel()

	if err := al.ReloadProviderAndConfig(reloadCtx, newProvider, newCfg); err != nil {
		logger.Errorf("  ⚠ Error reloading agent loop: %v", err)
		if cp, ok := newProvider.(providers.StatefulProvider); ok {
			cp.Close()
		}
		logger.Warn("  Attempting to restart services with old provider and config...")
		if restartErr := restartServices(al, runningServices, msgBus); restartErr != nil {
			logger.Errorf("  ⚠ Failed to restart services: %v", restartErr)
		}
		return fmt.Errorf("error reloading agent loop: %w", err)
	}

	*providerRef = newProvider

	logger.Info("  Restarting all services with new configuration...")
	if err := restartServices(al, runningServices, msgBus); err != nil {
		logger.Errorf("  ⚠ Error restarting services: %v", err)
		return fmt.Errorf("error restarting services: %w", err)
	}

	logger.Info("  ✓ Provider, configuration, and services reloaded successfully (thread-safe)")

	// Debug mode permanently overrides the config log level to DEBUG.
	if !debug {
		// Update log level last so that reload-related info/warn logs above are not suppressed.
		effectiveLogLevel := config.EffectiveGatewayLogLevel(newCfg)
		logger.SetLevelFromString(effectiveLogLevel)
		logger.Infof("Log level changing from current to %q", effectiveLogLevel)
	}

	return nil
}

func restartServices(
	al *agent.AgentLoop,
	runningServices *services,
	msgBus *bus.MessageBus,
) error {
	cfg := al.GetConfig()

	// Stop the old schedulers before replacing them. Otherwise both the old
	// and new CronService/HeartbeatService loops keep running and can execute
	// the same job twice after a config reload.
	if runningServices.CronService != nil {
		runningServices.CronService.Stop()
		runningServices.CronService = nil
	}
	if runningServices.HeartbeatService != nil {
		runningServices.HeartbeatService.Stop()
		runningServices.HeartbeatService = nil
	}

	execTimeout := time.Duration(cfg.Tools.Cron.ExecTimeoutMinutes) * time.Minute
	var err error
	runningServices.CronService, err = setupCronTool(
		al,
		msgBus,
		cfg.WorkspacePath(),
		cfg.Agents.Defaults.RestrictToWorkspace,
		execTimeout,
		cfg,
	)
	if err != nil {
		return fmt.Errorf("error restarting cron service: %w", err)
	}
	if err = runningServices.CronService.Start(); err != nil {
		return fmt.Errorf("error restarting cron service: %w", err)
	}
	fmt.Println("  ✓ Cron service restarted")

	runningServices.HeartbeatService = heartbeat.NewHeartbeatService(
		cfg.WorkspacePath(),
		cfg.Heartbeat.Interval,
		cfg.Heartbeat.Enabled,
	)
	runningServices.HeartbeatService.SetBus(msgBus)
	runningServices.HeartbeatService.SetMetaHandler(createHeartbeatHandler(al))
	runningServices.HeartbeatService.SetResponseSender(createHeartbeatResponseSender(runningServices.ChannelManager))
	runningServices.HeartbeatService.SetProactiveProvider(al.ProactiveRecallProvider())
	if err = runningServices.HeartbeatService.Start(); err != nil {
		return fmt.Errorf("error restarting heartbeat service: %w", err)
	}
	fmt.Println("  ✓ Heartbeat service restarted")

	runningServices.MediaStore = media.NewFileMediaStoreWithCleanup(media.MediaCleanerConfig{
		Enabled:  cfg.Tools.MediaCleanup.Enabled,
		MaxAge:   time.Duration(cfg.Tools.MediaCleanup.MaxAge) * time.Minute,
		Interval: time.Duration(cfg.Tools.MediaCleanup.Interval) * time.Minute,
		Dir:      media.WorkspaceMediaDir(cfg.WorkspacePath()),
	})
	if fms, ok := runningServices.MediaStore.(*media.FileMediaStore); ok {
		fms.Start()
	}
	if runningServices.ChannelManager != nil {
		runningServices.ChannelManager.SetMediaStore(runningServices.MediaStore)
	}
	al.SetMediaStore(runningServices.MediaStore)

	al.SetChannelManager(runningServices.ChannelManager)

	if err = runningServices.ChannelManager.Reload(context.Background(), cfg); err != nil {
		return fmt.Errorf("error reload channels: %w", err)
	}
	fmt.Println("  ✓ Channels restarted.")

	enabledChannels := runningServices.ChannelManager.GetEnabledChannels()
	if len(enabledChannels) > 0 {
		fmt.Printf("  ✓ Channels enabled: %s\n", enabledChannels)
	} else {
		fmt.Println("  ⚠ Warning: No channels enabled")
	}

	stateManager := state.NewManager(cfg.WorkspacePath())
	runningServices.DeviceService = devices.NewService(devices.Config{
		Enabled:       cfg.Devices.Enabled,
		MonitorUSB:    cfg.Devices.MonitorUSB,
		NotifyChannel: cfg.Devices.NotifyChannel,
		NotifyChatID:  cfg.Devices.NotifyChatID,
		RevealSerial:  cfg.Devices.RevealSerial,
	}, stateManager)
	runningServices.DeviceService.SetBus(msgBus)
	if err := runningServices.DeviceService.Start(context.Background()); err != nil {
		logger.WarnCF("device", "Failed to restart device service", map[string]any{"error": err.Error()})
	} else if cfg.Devices.Enabled {
		fmt.Println("  ✓ Device event service restarted")
	}

	refreshProactiveRuntime(runningServices, al, cfg)

	transcriber := asr.DetectTranscriber(cfg)
	al.SetTranscriber(transcriber)
	if transcriber != nil {
		logger.InfoCF("voice", "Transcription re-enabled (agent-level)", map[string]any{"provider": transcriber.Name()})

		// Start Voice Agent Orchestrator on reload
		vaCtx, vaCancel := context.WithCancel(context.Background())
		runningServices.VoiceAgentCancel = vaCancel
		voiceAgent := asr.NewAgent(msgBus, transcriber)
		voiceAgent.Start(vaCtx)
	} else {
		logger.InfoCF("voice", "Transcription disabled", nil)
	}

	ttsAvailable := tts.DetectTTS(cfg) != nil
	logChannelVoiceCapabilities(runningServices.ChannelManager, transcriber != nil, ttsAvailable)
	// NOTE: PID file is written once at startup and not updated on reload.
	// Changing the gateway listen address requires a full restart.

	return nil
}

func setupConfigWatcherPolling(configPath string, debug bool) (chan *config.Config, func()) {
	configChan := make(chan *config.Config, 1)
	stop := make(chan struct{})
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()

		lastModTime := getFileModTime(configPath)
		lastSize := getFileSize(configPath)

		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				currentModTime := getFileModTime(configPath)
				currentSize := getFileSize(configPath)

				if currentModTime.After(lastModTime) || currentSize != lastSize {
					if debug {
						logger.Debugf("🔍 Config file change detected")
					}

					time.Sleep(500 * time.Millisecond)

					lastModTime = currentModTime
					lastSize = currentSize

					newCfg, err := config.LoadConfig(configPath)
					if err != nil {
						logger.Errorf("⚠ Error loading new config: %v", err)
						logger.Warn("  Using previous valid config")
						continue
					}

					if err := newCfg.ValidateModelList(); err != nil {
						logger.Errorf("  ⚠ New config validation failed: %v", err)
						logger.Warn("  Using previous valid config")
						continue
					}

					logger.Info("✓ Config file validated and loaded")

					select {
					case configChan <- newCfg:
					default:
						logger.Warn("⚠ Previous config reload still in progress, skipping")
					}
				}
			case <-stop:
				return
			}
		}
	}()

	stopFunc := func() {
		close(stop)
		wg.Wait()
	}

	return configChan, stopFunc
}

func getFileModTime(path string) time.Time {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

func getFileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func setupCronTool(
	agentLoop *agent.AgentLoop,
	msgBus *bus.MessageBus,
	workspace string,
	restrict bool,
	execTimeout time.Duration,
	cfg *config.Config,
) (*cron.CronService, error) {
	cronStorePath := filepath.Join(workspace, "cron", "jobs.json")

	cronService := cron.NewCronService(cronStorePath, nil)

	// Always construct the executor so already-persisted jobs still run when
	// the agent-facing cron tool is disabled. Disabling the tool only hides
	// creation/management from the agent; it must not turn scheduled jobs into
	// silent no-ops.
	cronTool, err := tools.NewCronTool(cronService, agentLoop, msgBus, workspace, restrict, execTimeout, cfg)
	if err != nil {
		return nil, fmt.Errorf("critical error during CronTool initialization: %w", err)
	}
	if cfg.Tools.IsToolEnabled("cron") {
		agentLoop.RegisterTool(cronTool)
	}
	cronService.SetOnJob(func(job *cron.CronJob) (string, error) {
		return cronTool.ExecuteJob(context.Background(), job)
	})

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

func refreshProactiveRuntime(s *services, al *agent.AgentLoop, cfg *config.Config) {
	if s == nil || s.ChannelManager == nil || cfg == nil {
		return
	}
	needBuild := s.Proactive == nil
	if s.Proactive != nil {
		wantedPath := proactive.ResolveTargetsPath(cfg.ProactiveDelivery, cfg.WorkspacePath())
		if filepath.Clean(s.Proactive.Registry().Path()) != filepath.Clean(wantedPath) {
			needBuild = true
		}
	}
	if needBuild {
		service, err := buildProactiveService(s.ChannelManager, cfg)
		if err != nil {
			logger.WarnCF("proactive", "failed to rebuild proactive service", map[string]any{"error": err.Error()})
			return
		}
		s.Proactive = service
		allowHTTP := cfg.ProactiveDelivery.Enabled && cfg.ProactiveDelivery.AllowHTTP
		authorize := proactiveAuthorize(s.authToken)
		s.ProactiveHTTP = proactive.NewHTTPHandler(service, authorize, allowHTTP)
		s.ProactiveTargetsHTTP = proactive.NewTargetsHTTPHandler(service.Registry(), authorize, allowHTTP)
		s.ChannelManager.RegisterHTTPHandler("/api/proactive/send", s.ProactiveHTTP)
		s.ChannelManager.RegisterHTTPHandler("/api/proactive/targets", s.ProactiveTargetsHTTP)
		al.SetProactiveSync(proactive.NewSessionSyncFromConfig(service, cfg.ProactiveDelivery))
		return
	}
	s.Proactive.SetEnabled(cfg.ProactiveDelivery.Enabled)
	registerProactiveBots(s.Proactive, s.ChannelManager)
	allowHTTP := cfg.ProactiveDelivery.Enabled && cfg.ProactiveDelivery.AllowHTTP
	if s.ProactiveHTTP != nil {
		s.ProactiveHTTP.SetEnabled(allowHTTP)
	}
	if s.ProactiveTargetsHTTP != nil {
		s.ProactiveTargetsHTTP.SetEnabled(allowHTTP)
	}
	al.UpdateProactiveSyncConfig(cfg.ProactiveDelivery)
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
