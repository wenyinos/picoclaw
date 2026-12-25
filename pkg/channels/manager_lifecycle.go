package channels

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"runtime/debug"
	"sort"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	runtimeevents "github.com/sipeed/picoclaw/pkg/events"
	"github.com/sipeed/picoclaw/pkg/health"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/media"
)

// buildChannelInstance creates a channel instance and injects shared
// dependencies without modifying the manager maps.
func (m *Manager) buildChannelInstance(typeName, channelName string) (Channel, error) {
	return m.buildChannelInstanceWithConfig(typeName, channelName, m.config, m.mediaStore)
}

func (m *Manager) buildChannelInstanceWithConfig(
	typeName, channelName string,
	cfg *config.Config,
	store media.MediaStore,
) (Channel, error) {
	f, ok := getFactory(typeName)
	if !ok {
		return nil, fmt.Errorf("channel factory %q is not registered", typeName)
	}
	ch, err := f(channelName, typeName, cfg, m.bus)
	if err != nil {
		return nil, err
	}
	if channelName != "" {
		if setter, ok := ch.(interface{ SetName(name string) }); ok {
			setter.SetName(channelName)
		}
	}
	if store != nil {
		if setter, ok := ch.(mediaStoreSetter); ok {
			setter.SetMediaStore(store)
		}
	}
	if setter, ok := ch.(interface{ SetPlaceholderRecorder(r PlaceholderRecorder) }); ok {
		setter.SetPlaceholderRecorder(m)
	}
	if setter, ok := ch.(interface{ SetOwner(ch Channel) }); ok {
		setter.SetOwner(ch)
	}
	if cfg != nil {
		if setter, ok := ch.(botLanguageSetter); ok {
			setter.SetBotLanguage(cfg.Agents.Defaults.BotLanguage)
		}
		if bc := cfg.Channels.Get(channelName); bc != nil {
			if setter, ok := ch.(pairingConfigSetter); ok {
				setter.SetPairingConfig(channelName, bc.EffectiveDMPolicy(), m.pairingStore)
			}
		}
	}
	return ch, nil
}

// initChannel is a helper that looks up a factory by type name and creates the channel.
// typeName is the channel type used for factory lookup (e.g., "telegram").
// channelName is the config map key used as the channel's runtime name (e.g., "my_telegram").
func (m *Manager) initChannel(typeName, channelName string) {
	logger.DebugCF("channels", "Attempting to initialize channel", map[string]any{
		"channel": channelName,
		"type":    typeName,
	})
	ch, err := m.buildChannelInstance(typeName, channelName)
	if err != nil {
		logger.ErrorCF("channels", "Failed to initialize channel", map[string]any{
			"channel": channelName,
			"type":    typeName,
			"error":   err.Error(),
		})
		return
	}
	m.channels[channelName] = ch
	m.publishChannelEvent(
		runtimeevents.KindChannelLifecycleInitialized,
		channelName,
		runtimeevents.Scope{Channel: channelName},
		runtimeevents.SeverityInfo,
		ChannelLifecyclePayload{Type: typeName},
	)
	logger.InfoCF("channels", "Channel enabled successfully", map[string]any{
		"channel": channelName,
		"type":    typeName,
	})
}

func (m *Manager) getChannelConfigAndEnabled(channelName string) (*config.Channel, bool) {
	bc, ok := m.config.Channels[channelName]
	if !ok || bc == nil {
		return nil, false
	}
	if !bc.Enabled {
		return bc, false
	}

	// Use Type to determine the config struct for validation.
	// The map key (channelName) is the config key, which may differ from the type.
	channelType := bc.Type
	if channelType == "" {
		channelType = channelName
	}

	// Settings have already been decoded by InitChannelList, so we just need to
	// type-assert and check the relevant fields.
	decoded, err := bc.GetDecoded()
	if err != nil {
		return bc, false
	}
	//nolint:revive
	switch settings := decoded.(type) {
	case *config.WhatsAppSettings:
		if channelType == config.ChannelWhatsApp {
			return bc, settings.BridgeURL != ""
		}
		return bc, channelType == config.ChannelWhatsAppNative && settings.UseNative
	case *config.WeComAppSettings:
		return bc, settings.CorpID != "" && settings.AgentID != "" &&
			settings.Secret.String() != "" && settings.Token.String() != "" &&
			settings.EncodingAESKey.String() != ""
	case *config.EmailSettings:
		return bc, settings.IMAPHost != "" && settings.SMTPHost != "" &&
			settings.Username != "" && settings.Password.String() != ""
	case *config.IMessageSettings:
		return bc, true
	case *config.MatrixSettings:
		return bc, settings.Homeserver != "" && settings.UserID != "" &&
			(settings.AccessToken.String() != "" || settings.Password.String() != "")
	case *config.WeComSettings:
		return bc, settings.BotID != "" && settings.Secret.String() != ""
	case *config.PicoClientSettings:
		return bc, settings.URL != ""
	case *config.DingTalkSettings:
		return bc, settings.ClientID != ""
	case *config.SlackSettings:
		return bc, settings.BotToken.String() != ""
	case *config.WeixinSettings:
		return bc, settings.Token.String() != ""
	case *config.PicoSettings:
		return bc, settings.Token.String() != ""
	case *config.IRCSettings:
		return bc, settings.Server != ""
	case *config.LINESettings:
		return bc, settings.ChannelAccessToken.String() != ""
	case *config.OneBotSettings:
		return bc, settings.WSUrl != ""
	case *config.QQSettings:
		return bc, settings.AppSecret.String() != ""
	case *config.TelegramSettings:
		return bc, settings.Token.String() != ""
	case *config.FeishuSettings:
		return bc, settings.AppSecret.String() != ""
	case *config.MaixCamSettings:
		return bc, true
	case *config.TeamsWebhookSettings:
		return bc, true
	case *config.SlackWebhookSettings:
		return bc, true
	case *config.DiscordSettings:
		return bc, settings.Token.String() != ""
	case *config.VKSettings:
		return bc, settings.GroupID != 0 && settings.Token.String() != ""
	case *config.MQTTSettings:
		return bc, settings.Broker != "" && settings.AgentID != ""
	}

	return bc, bc.Enabled
}

// initChannels initializes all enabled channels based on the configuration.
// It iterates config entries and uses bc.Type to look up the appropriate factory.
func (m *Manager) initChannels(channels *config.ChannelsConfig) error {
	logger.InfoC("channels", "Initializing channel manager")

	for name, bc := range *channels {
		if !bc.Enabled {
			continue
		}
		_, ready := m.getChannelConfigAndEnabled(name)
		if !ready {
			continue
		}
		typeName := bc.Type
		if typeName == "" {
			typeName = name
		}
		m.initChannel(typeName, name)
	}

	logger.InfoCF("channels", "Channel initialization completed", map[string]any{
		"enabled_channels": len(m.channels),
	})

	return nil
}

// SetupHTTPServer creates a shared HTTP server with the given listen address.
// It registers health endpoints from the health server and discovers channels
// that implement WebhookHandler and/or HealthChecker to register their handlers.
func (m *Manager) SetupHTTPServer(addr string, healthServer *health.Server) {
	m.SetupHTTPServerListeners(nil, addr, healthServer)
}

// RegisterHTTPHandler mounts an extra handler on the shared gateway mux.
// It must be called after SetupHTTPServerListeners.
func (m *Manager) RegisterHTTPHandler(pattern string, handler http.Handler) {
	if m == nil || handler == nil {
		return
	}
	m.mu.Lock()
	mux := m.mux
	m.mu.Unlock()
	if mux == nil {
		logger.WarnCF("channels", "HTTP mux not initialized; handler not registered", map[string]any{
			"pattern": pattern,
		})
		return
	}
	mux.Handle(pattern, handler)
}

func (m *Manager) SetupHTTPServerListeners(listeners []net.Listener, addr string, healthServer *health.Server) {
	m.mux = newDynamicServeMux()

	// Register health endpoints
	if healthServer != nil {
		healthServer.RegisterOnMux(m.mux)
	}

	// Discover and register webhook handlers and health checkers
	m.registerHTTPHandlersLocked()

	m.httpServer = &http.Server{
		Addr:         addr,
		Handler:      m.mux,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
	}
	m.httpListeners = append([]net.Listener(nil), listeners...)
}

// registerHTTPHandlersLocked registers webhook and health-check handlers for
// all channels currently in m.channels. Caller must hold m.mu (or ensure
// exclusive access).
func (m *Manager) registerHTTPHandlersLocked() {
	for name, ch := range m.channels {
		m.registerChannelHTTPHandler(name, ch)
	}
}

// registerChannelHTTPHandler registers the webhook/health handlers for a
// single channel onto m.mux.
func (m *Manager) registerChannelHTTPHandler(name string, ch Channel) {
	if wh, ok := ch.(WebhookHandler); ok {
		m.mux.Handle(wh.WebhookPath(), wh)
		m.publishChannelEvent(
			runtimeevents.KindChannelWebhookRegistered,
			name,
			runtimeevents.Scope{Channel: name},
			runtimeevents.SeverityInfo,
			ChannelLifecyclePayload{Type: channelTypeForEvent(m, name)},
		)
		logger.InfoCF("channels", "Webhook handler registered", map[string]any{
			"channel": name,
			"path":    wh.WebhookPath(),
		})
	}
	if hc, ok := ch.(HealthChecker); ok {
		m.mux.HandleFunc(hc.HealthPath(), hc.HealthHandler)
		logger.InfoCF("channels", "Health endpoint registered", map[string]any{
			"channel": name,
			"path":    hc.HealthPath(),
		})
	}
}

// unregisterChannelHTTPHandler removes the webhook/health handlers for a
// single channel from m.mux.
func (m *Manager) unregisterChannelHTTPHandler(name string, ch Channel) {
	if wh, ok := ch.(WebhookHandler); ok {
		m.mux.Unhandle(wh.WebhookPath())
		m.publishChannelEvent(
			runtimeevents.KindChannelWebhookUnregistered,
			name,
			runtimeevents.Scope{Channel: name},
			runtimeevents.SeverityInfo,
			ChannelLifecyclePayload{Type: channelTypeForEvent(m, name)},
		)
		logger.InfoCF("channels", "Webhook handler unregistered", map[string]any{
			"channel": name,
			"path":    wh.WebhookPath(),
		})
	}
	if hc, ok := ch.(HealthChecker); ok {
		m.mux.Unhandle(hc.HealthPath())
		logger.InfoCF("channels", "Health endpoint unregistered", map[string]any{
			"channel": name,
			"path":    hc.HealthPath(),
		})
	}
}

func (m *Manager) StartAll(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(m.channels) == 0 {
		logger.WarnC("channels", "No channels enabled")
	}

	logger.InfoC("channels", "Starting all channels")

	dispatchCtx, cancel := context.WithCancel(ctx)
	m.dispatchTask = &asyncTask{cancel: cancel}
	failedStarts := make([]error, 0, len(m.channels))
	failedNames := make([]string, 0, len(m.channels))

	for name, channel := range m.channels {
		logger.InfoCF("channels", "Starting channel", map[string]any{
			"channel": name,
		})
		if err := channel.Start(ctx); err != nil {
			logger.ErrorCF("channels", "Failed to start channel", map[string]any{
				"channel": name,
				"error":   err.Error(),
			})
			m.publishChannelEvent(
				runtimeevents.KindChannelLifecycleStartFailed,
				name,
				runtimeevents.Scope{Channel: name},
				runtimeevents.SeverityError,
				ChannelLifecyclePayload{Type: channelTypeForEvent(m, name), Error: err.Error()},
			)
			failedStarts = append(failedStarts, fmt.Errorf("channel %s: %w", name, err))
			failedNames = append(failedNames, name)
			continue
		}
		// Lazily create worker only after channel starts successfully
		channelType := name
		if m.config != nil {
			if bc := m.config.Channels.Get(name); bc != nil && bc.Type != "" {
				channelType = bc.Type
			}
		}
		w := newChannelWorker(name, channel, channelType)
		m.workers[name] = w
		go m.runWorker(w.ctx, name, w)
		go m.runMediaWorker(w.ctx, name, w)
		m.publishChannelEvent(
			runtimeevents.KindChannelLifecycleStarted,
			name,
			runtimeevents.Scope{Channel: name},
			runtimeevents.SeverityInfo,
			ChannelLifecyclePayload{Type: channelType},
		)
	}

	if len(m.channels) > 0 && len(m.workers) == 0 {
		if m.dispatchTask != nil {
			m.dispatchTask.cancel()
			m.dispatchTask = nil
		}

		sort.Strings(failedNames)
		logger.ErrorCF("channels", "All enabled channels failed to start", map[string]any{
			"failed":          len(failedNames),
			"total":           len(m.channels),
			"failed_channels": failedNames,
		})

		return fmt.Errorf("failed to start any enabled channels: %w", errors.Join(failedStarts...))
	}

	if len(failedNames) > 0 {
		sort.Strings(failedNames)
		logger.WarnCF("channels", "Some channels failed to start", map[string]any{
			"failed":          len(failedNames),
			"started":         len(m.workers),
			"total":           len(m.channels),
			"failed_channels": failedNames,
		})
	}

	// Start the dispatcher that reads from the bus and routes to workers.
	// Track them so Stop can wait before closing worker queues; otherwise a
	// dispatcher may still send on a queue that Stop already closed.
	m.dispatchers.Add(3)
	go func() {
		defer m.dispatchers.Done()
		m.dispatchOutbound(dispatchCtx)
	}()
	go func() {
		defer m.dispatchers.Done()
		m.dispatchOutboundMedia(dispatchCtx)
	}()

	// Start the TTL janitor that cleans up stale typing/placeholder entries
	go func() {
		defer m.dispatchers.Done()
		m.runTTLJanitor(dispatchCtx)
	}()

	// Start shared HTTP server if configured
	if m.httpServer != nil {
		if len(m.httpListeners) > 0 {
			for _, listener := range m.httpListeners {
				ln := listener
				go func() {
					defer func() {
						if r := recover(); r != nil {
							logger.ErrorCF("channels", "HTTP server goroutine panic recovered",
								map[string]any{
									"addr":  ln.Addr().String(),
									"panic": fmt.Sprintf("%v", r),
									"stack": string(debug.Stack()),
								})
						}
					}()
					logger.InfoCF("channels", "Shared HTTP server listening", map[string]any{
						"addr": ln.Addr().String(),
					})
					if err := m.httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
						logger.FatalCF("channels", "Shared HTTP server error", map[string]any{
							"addr":  ln.Addr().String(),
							"error": err.Error(),
						})
					}
				}()
			}
		} else {
			go func() {
				defer func() {
					if r := recover(); r != nil {
						logger.ErrorCF("channels", "HTTP server goroutine panic recovered",
							map[string]any{
								"addr":  m.httpServer.Addr,
								"panic": fmt.Sprintf("%v", r),
								"stack": string(debug.Stack()),
							})
					}
				}()
				logger.InfoCF("channels", "Shared HTTP server listening", map[string]any{
					"addr": m.httpServer.Addr,
				})
				if err := m.httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
					logger.FatalCF("channels", "Shared HTTP server error", map[string]any{
						"error": err.Error(),
					})
				}
			}()
		}
	}

	logger.InfoCF("channels", "Channel startup completed", map[string]any{
		"started": len(m.workers),
		"failed":  len(failedNames),
		"total":   len(m.channels),
	})
	return nil
}

var (
	errShutdownDrainTimeout  = errors.New("channel shutdown: outbound drain deadline exceeded")
	workerDrainTimeout       = 10 * time.Second
	workerCancelGraceTimeout = 1 * time.Second
)

func (m *Manager) StopAll(ctx context.Context) error {
	m.stopMu.Lock()
	defer m.stopMu.Unlock()

	m.mu.Lock()
	logger.InfoC("channels", "Stopping all channels")

	// Shutdown shared HTTP server first. Detach it under the lock, then perform
	// the potentially blocking shutdown without holding m.mu: outbound
	// dispatchers need the read lock before they can observe cancellation.
	httpServer := m.httpServer
	m.httpServer = nil
	m.httpListeners = nil
	if m.dispatchTask != nil {
		m.dispatchTask.cancel()
		m.dispatchTask = nil
	}
	m.mu.Unlock()

	if httpServer != nil {
		shutdownCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			logger.ErrorCF("channels", "Shared HTTP server shutdown error", map[string]any{
				"error": err.Error(),
			})
		}
	}

	// Stop accepting new outbound messages, then drain workers with an
	// independent deadline that is not tied to the caller's canceled context.
	m.dispatchers.Wait()

	m.mu.Lock()
	type namedWorker struct {
		name string
		w    *channelWorker
	}
	workers := make([]namedWorker, 0, len(m.workers))
	for name, w := range m.workers {
		if w == nil {
			continue
		}
		w.closeQueues()
		workers = append(workers, namedWorker{name: name, w: w})
	}
	channels := make(map[string]Channel, len(m.channels))
	channelTypes := make(map[string]string, len(m.channels))
	for name, channel := range m.channels {
		channels[name] = channel
		channelTypes[name] = channelTypeForEvent(m, name)
	}
	m.mu.Unlock()

	drainTimeout := workerDrainTimeout
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining < drainTimeout {
			drainTimeout = remaining
		}
	}
	if drainTimeout < 0 {
		drainTimeout = 0
	}
	done := make(chan struct{})
	go func() {
		for _, nw := range workers {
			<-nw.w.done
			<-nw.w.mediaDone
		}
		close(done)
	}()
	drainTimer := time.NewTimer(drainTimeout)
	defer drainTimer.Stop()
	timedOut := false
	select {
	case <-done:
	case <-drainTimer.C:
		timedOut = true
		for _, nw := range workers {
			if nw.w.cancel != nil {
				nw.w.cancel()
			}
		}
		graceTimer := time.NewTimer(workerCancelGraceTimeout)
		defer graceTimer.Stop()
		select {
		case <-done:
		case <-graceTimer.C:
			logger.WarnCF(
				"channels",
				"Timed out waiting for canceled channel workers to exit on shutdown",
				map[string]any{
					"grace_timeout": workerCancelGraceTimeout.String(),
				},
			)
		}
	}
	for _, nw := range workers {
		if nw.w.cancel != nil {
			nw.w.cancel()
		}
	}
	if timedOut {
		for _, nw := range workers {
			for msg := range nw.w.queue {
				m.publishOutboundFailed(nw.name, msg, DeliveryResult{
					State: DeliveryFailed,
					Err:   errShutdownDrainTimeout,
				}, false)
			}
			for msg := range nw.w.mediaQueue {
				m.publishOutboundMediaFailed(nw.name, msg, errShutdownDrainTimeout)
			}
		}
	}

	// Stop all channels after workers have drained or been accounted for.
	var stopErrs []error
	for name, channel := range channels {
		logger.InfoCF("channels", "Stopping channel", map[string]any{
			"channel": name,
		})
		if err := channel.Stop(ctx); err != nil {
			logger.ErrorCF("channels", "Error stopping channel", map[string]any{
				"channel": name,
				"error":   err.Error(),
			})
			stopErrs = append(stopErrs, fmt.Errorf("stop channel %s: %w", name, err))
			continue
		}
		m.publishChannelEvent(
			runtimeevents.KindChannelLifecycleStopped,
			name,
			runtimeevents.Scope{Channel: name},
			runtimeevents.SeverityInfo,
			ChannelLifecyclePayload{Type: channelTypes[name]},
		)
	}

	if len(stopErrs) > 0 {
		return fmt.Errorf("errors stopping channels: %w", errors.Join(stopErrs...))
	}
	logger.InfoC("channels", "All channels stopped")
	return nil
}

// runTTLJanitor periodically scans the typingStops, placeholders, and stream
// tombstone maps and evicts entries that have exceeded their TTL. This prevents
// memory accumulation when outbound paths fail to trigger preSend (e.g. LLM errors).
func (m *Manager) runTTLJanitor(ctx context.Context) {
	ticker := time.NewTicker(janitorInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			m.typingStops.Range(func(key, value any) bool {
				if entry, ok := value.(typingEntry); ok {
					if now.Sub(entry.createdAt) > typingStopTTL {
						if _, loaded := m.typingStops.LoadAndDelete(key); loaded {
							entry.stop() // idempotent, safe
						}
					}
				}
				return true
			})
			m.reactionUndos.Range(func(key, value any) bool {
				if entry, ok := value.(reactionEntry); ok {
					if now.Sub(entry.createdAt) > typingStopTTL {
						if _, loaded := m.reactionUndos.LoadAndDelete(key); loaded {
							entry.undo() // idempotent, safe
						}
					}
				}
				return true
			})
			m.placeholders.Range(func(key, value any) bool {
				if entry, ok := value.(placeholderEntry); ok {
					if now.Sub(entry.createdAt) > placeholderTTL {
						m.placeholders.Delete(key)
					}
				}
				return true
			})
			m.streamAuxiliaryTombstones.Range(func(key, value any) bool {
				if createdAt, ok := value.(time.Time); !ok || now.Sub(createdAt) > streamAuxiliaryTombstoneTTL {
					m.streamAuxiliaryTombstones.Delete(key)
				}
				return true
			})
			m.streamActive.Range(func(key, value any) bool {
				if createdAt, ok := value.(time.Time); ok && now.Sub(createdAt) > streamActiveTTL {
					m.streamActive.Delete(key)
				}
				return true
			})
		}
	}
}

// Reload applies channel configuration changes transactionally. Same-name
// changes start a candidate instance, swap routes by worker generation and
// retire only the old generation; candidate failures leave the old generation
// running.
func (m *Manager) Reload(ctx context.Context, cfg *config.Config) error {
	m.stopMu.Lock()
	defer m.stopMu.Unlock()

	m.mu.RLock()
	oldHashes := make(map[string]string, len(m.channelHashes))
	for k, v := range m.channelHashes {
		oldHashes[k] = v
	}
	store := m.mediaStore
	m.mu.RUnlock()

	list := toChannelHashes(cfg)
	added, removed, changed := compareChannels(oldHashes, list)

	rebuildNames := append(append([]string{}, added...), changed...)
	candidates := make(map[string]Channel, len(rebuildNames))
	typeNames := make(map[string]string, len(rebuildNames))
	for _, name := range rebuildNames {
		bc := cfg.Channels.Get(name)
		if bc == nil || !bc.Enabled {
			return fmt.Errorf("channel %s: configuration missing or disabled", name)
		}
		typeName := bc.Type
		if typeName == "" {
			typeName = name
		}
		ch, err := m.buildChannelInstanceWithConfig(typeName, name, cfg, store)
		if err != nil {
			m.publishChannelEvent(
				runtimeevents.KindChannelLifecycleStartFailed,
				name,
				runtimeevents.Scope{Channel: name},
				runtimeevents.SeverityError,
				ChannelLifecyclePayload{Type: typeName, Error: err.Error()},
			)
			return fmt.Errorf("initialize channel %s: %w", name, err)
		}
		candidates[name] = ch
		typeNames[name] = typeName
	}

	// Start candidate channels outside m.mu so slow handshakes never stall
	// outbound dispatchers or status readers.
	started := make([]Channel, 0, len(rebuildNames))
	for _, name := range rebuildNames {
		ch := candidates[name]
		if err := ch.Start(ctx); err != nil {
			for _, startedCh := range started {
				_ = startedCh.Stop(ctx)
			}
			m.publishChannelEvent(
				runtimeevents.KindChannelLifecycleStartFailed,
				name,
				runtimeevents.Scope{Channel: name},
				runtimeevents.SeverityError,
				ChannelLifecyclePayload{Type: typeNames[name], Error: err.Error()},
			)
			return fmt.Errorf("start channel %s: %w", name, err)
		}
		started = append(started, ch)
	}

	type retired struct {
		name string
		ch   Channel
		w    *channelWorker
	}
	retire := make([]retired, 0, len(removed)+len(changed))

	m.mu.Lock()
	m.config = cfg
	removeOldLocked := func(name string) {
		oldCh := m.channels[name]
		oldW := m.workers[name]
		if oldCh != nil && m.mux != nil {
			m.unregisterChannelHTTPHandler(name, oldCh)
		}
		if oldCh != nil || oldW != nil {
			retire = append(retire, retired{name: name, ch: oldCh, w: oldW})
		}
		delete(m.channels, name)
		delete(m.workers, name)
	}
	for _, name := range removed {
		removeOldLocked(name)
	}
	for _, name := range changed {
		removeOldLocked(name)
		newCh := candidates[name]
		m.channels[name] = newCh
		if m.mux != nil {
			m.registerChannelHTTPHandler(name, newCh)
		}
		w := newChannelWorker(name, newCh, typeNames[name])
		m.workers[name] = w
		go m.runWorker(w.ctx, name, w)
		go m.runMediaWorker(w.ctx, name, w)
		m.publishChannelEvent(
			runtimeevents.KindChannelLifecycleStarted,
			name,
			runtimeevents.Scope{Channel: name},
			runtimeevents.SeverityInfo,
			ChannelLifecyclePayload{Type: typeNames[name]},
		)
	}
	for _, name := range added {
		newCh := candidates[name]
		m.channels[name] = newCh
		if m.mux != nil {
			m.registerChannelHTTPHandler(name, newCh)
		}
		w := newChannelWorker(name, newCh, typeNames[name])
		m.workers[name] = w
		go m.runWorker(w.ctx, name, w)
		go m.runMediaWorker(w.ctx, name, w)
		m.publishChannelEvent(
			runtimeevents.KindChannelLifecycleStarted,
			name,
			runtimeevents.Scope{Channel: name},
			runtimeevents.SeverityInfo,
			ChannelLifecyclePayload{Type: typeNames[name]},
		)
	}
	m.channelHashes = list
	m.mu.Unlock()

	for _, r := range retire {
		if r.w != nil {
			r.w.closeQueues()
			timer := time.NewTimer(workerDrainTimeout)
			waitDone := func(ch <-chan struct{}) bool {
				select {
				case <-ch:
					return true
				case <-timer.C:
					return false
				}
			}
			if !waitDone(r.w.done) || !waitDone(r.w.mediaDone) {
				logger.WarnCF(
					"channels",
					"Timed out waiting for retired channel worker drain on reload",
					map[string]any{
						"channel": r.name,
						"timeout": workerDrainTimeout.String(),
					},
				)
			}
			timer.Stop()
			if r.w.cancel != nil {
				r.w.cancel()
			}
		}
		if r.ch != nil {
			if err := r.ch.Stop(ctx); err != nil {
				logger.ErrorCF("channels", "Error stopping retired channel", map[string]any{
					"channel": r.name,
					"error":   err.Error(),
				})
			}
		}
	}
	return nil
}
