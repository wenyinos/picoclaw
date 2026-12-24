// PicoClaw - Ultra-lightweight personal AI agent
// Inspired by and based on nanobot: https://github.com/HKUDS/nanobot
// License: MIT
//
// Copyright (c) 2026 PicoClaw contributors

package channels

import (
	"context"
	"net"
	"net/http"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	runtimeevents "github.com/sipeed/picoclaw/pkg/events"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/media"
)

const (
	defaultChannelQueueSize = 16
	defaultRateLimit        = 10 // default 10 msg/s
	maxRetries              = 3
	rateLimitDelay          = 1 * time.Second
	baseBackoff             = 500 * time.Millisecond
	maxBackoff              = 8 * time.Second

	janitorInterval = 10 * time.Second
	typingStopTTL   = 5 * time.Minute
	placeholderTTL  = 10 * time.Minute
	streamActiveTTL = 10 * time.Minute

	streamAuxiliaryTombstoneTTL = 30 * time.Second
	preSendHookTimeout          = 500 * time.Millisecond
)

func runWithShortTimeout(fn func(), timeout time.Duration) {
	if fn == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		logger.WarnCF("channels", "preSend hook timed out", map[string]any{
			"timeout": timeout.String(),
		})
	}
}

// typingEntry wraps a typing stop function with a creation timestamp for TTL eviction.
type typingEntry struct {
	stop      func()
	createdAt time.Time
}

// reactionEntry wraps a reaction undo function with a creation timestamp for TTL eviction.
type reactionEntry struct {
	undo      func()
	createdAt time.Time
}

// placeholderEntry wraps a placeholder ID with a creation timestamp for TTL eviction.
type placeholderEntry struct {
	id        string
	createdAt time.Time
}

// channelRateConfig maps channel name to per-second rate limit.
var channelRateConfig = map[string]float64{
	"telegram": 20,
	"discord":  1,
	"slack":    1,
	"line":     10,
	"qq":       5,
	"irc":      2,
}

type channelWorker struct {
	ch         Channel
	queue      chan bus.OutboundMessage
	mediaQueue chan bus.OutboundMediaMessage
	done       chan struct{}
	mediaDone  chan struct{}
	closing    chan struct{}
	limiter    *rate.Limiter
	ctx        context.Context
	cancel     context.CancelFunc
	enqueueMu  sync.RWMutex
	closed     bool
	closeOnce  sync.Once
}

func (w *channelWorker) closeQueues() {
	if w == nil {
		return
	}
	w.closeOnce.Do(func() {
		close(w.closing)
		w.enqueueMu.Lock()
		w.closed = true
		close(w.queue)
		close(w.mediaQueue)
		w.enqueueMu.Unlock()
	})
}

func (w *channelWorker) enqueue(ctx context.Context, msg bus.OutboundMessage) bool {
	if w == nil {
		return false
	}
	w.enqueueMu.RLock()
	defer w.enqueueMu.RUnlock()
	if w.closed {
		return false
	}
	select {
	case w.queue <- msg:
		return true
	case <-w.closing:
		return false
	case <-ctx.Done():
		return false
	}
}

func (w *channelWorker) enqueueMedia(ctx context.Context, msg bus.OutboundMediaMessage) bool {
	if w == nil {
		return false
	}
	w.enqueueMu.RLock()
	defer w.enqueueMu.RUnlock()
	if w.closed {
		return false
	}
	select {
	case w.mediaQueue <- msg:
		return true
	case <-w.closing:
		return false
	case <-ctx.Done():
		return false
	}
}

type Manager struct {
	channels                     map[string]Channel
	workers                      map[string]*channelWorker
	bus                          *bus.MessageBus
	runtimeEvents                runtimeevents.Bus
	config                       *config.Config
	mediaStore                   media.MediaStore
	pairingStore                 *PairingStore
	dispatchTask                 *asyncTask
	dispatchers                  sync.WaitGroup
	mux                          *dynamicServeMux
	httpServer                   *http.Server
	httpListeners                []net.Listener
	mu                           sync.RWMutex
	stopMu                       sync.Mutex
	placeholders                 sync.Map          // "channel:chatID" → placeholderID (string)
	typingStops                  sync.Map          // "channel:chatID" → func()
	reactionUndos                sync.Map          // "channel:chatID" → reactionEntry
	streamActive                 sync.Map          // streamSuppressionKey → true (set when streamer.Finalize sent the message)
	streamAuxiliaryTombstones    sync.Map          // streamSuppressionKey → time.Time (drops late auxiliary messages after stream final)
	channelHashes                map[string]string // channel name → config hash
	outboundFailureHandler       func(bus.OutboundMessage)
	outboundFailureResultHandler func(bus.OutboundMessage, DeliveryResult)
}

type mediaStoreSetter interface {
	SetMediaStore(s media.MediaStore)
}

type pairingConfigSetter interface {
	SetPairingConfig(channelKey, dmPolicy string, store *PairingStore)
}

type botLanguageSetter interface {
	SetBotLanguage(language string)
}

// ManagerOption configures a channel Manager.
type ManagerOption func(*Manager)

// WithRuntimeEvents injects the runtime event bus used for channel observations.
func WithRuntimeEvents(eventBus runtimeevents.Bus) ManagerOption {
	return func(m *Manager) {
		m.runtimeEvents = eventBus
	}
}

// WithPairingStore injects the shared per-channel DM pairing store.
func WithPairingStore(store *PairingStore) ManagerOption {
	return func(m *Manager) {
		m.pairingStore = store
	}
}

// SetOutboundFailureHandler registers a best-effort callback for final text
// messages that exhausted the channel retry loop.
func (m *Manager) SetOutboundFailureHandler(handler func(bus.OutboundMessage)) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.outboundFailureHandler = handler
	m.mu.Unlock()
}

// SetOutboundFailureResultHandler registers a best-effort callback for final
// text messages that did not reach DeliveryConfirmed, preserving the terminal
// DeliveryResult state and partial progress.
func (m *Manager) SetOutboundFailureResultHandler(handler func(bus.OutboundMessage, DeliveryResult)) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.outboundFailureResultHandler = handler
	m.mu.Unlock()
}

// ChannelLifecyclePayload describes channel lifecycle runtime events.
type ChannelLifecyclePayload struct {
	Type  string `json:"type,omitempty"`
	Error string `json:"error,omitempty"`
}

// ChannelOutboundPayload describes channel outbound message runtime events.
type ChannelOutboundPayload struct {
	Media            bool     `json:"media,omitempty"`
	ContentLen       int      `json:"content_len,omitempty"`
	MessageIDs       []string `json:"message_ids,omitempty"`
	ReplyToMessageID string   `json:"reply_to_message_id,omitempty"`
	Error            string   `json:"error,omitempty"`
	Retries          int      `json:"retries,omitempty"`
}

type asyncTask struct {
	cancel context.CancelFunc
}

func NewManager(
	cfg *config.Config,
	messageBus *bus.MessageBus,
	store media.MediaStore,
	opts ...ManagerOption,
) (*Manager, error) {
	m := &Manager{
		channels:      make(map[string]Channel),
		workers:       make(map[string]*channelWorker),
		bus:           messageBus,
		config:        cfg,
		mediaStore:    store,
		channelHashes: make(map[string]string),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}

	// Register as streaming delegate so the agent loop can obtain streamers
	messageBus.SetStreamDelegate(m)

	if err := m.initChannels(&cfg.Channels); err != nil {
		return nil, err
	}

	// Store initial config hashes for all channels
	m.channelHashes = toChannelHashes(cfg)

	return m, nil
}

// SetMediaStore updates the store used by the manager and every channel that
// accepts media store injection. Gateway reload creates a fresh store, so
// keeping existing channels on the same store as the agent is required for
// inbound media refs to remain resolvable after reload.
func (m *Manager) SetMediaStore(store media.MediaStore) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.mediaStore = store
	for _, ch := range m.channels {
		if setter, ok := ch.(mediaStoreSetter); ok {
			setter.SetMediaStore(store)
		}
	}
}

// SetPairingStore updates the DM pairing store across existing channels.
func (m *Manager) SetPairingStore(store *PairingStore) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.pairingStore = store
	for name, ch := range m.channels {
		setter, ok := ch.(pairingConfigSetter)
		if !ok {
			continue
		}
		dmPolicy := config.DMPolicyPairing
		if m.config != nil {
			if bc := m.config.Channels.Get(name); bc != nil {
				dmPolicy = bc.EffectiveDMPolicy()
			}
		}
		setter.SetPairingConfig(name, dmPolicy, store)
	}
}

func (m *Manager) GetChannel(name string) (Channel, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	channel, ok := m.channels[name]
	return channel, ok
}

func (m *Manager) GetStatus() map[string]any {
	m.mu.RLock()
	defer m.mu.RUnlock()

	status := make(map[string]any)
	for name, channel := range m.channels {
		status[name] = map[string]any{
			"enabled": true,
			"running": channel.IsRunning(),
		}
	}
	return status
}

func (m *Manager) GetEnabledChannels() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	names := make([]string, 0, len(m.channels))
	for name := range m.channels {
		names = append(names, name)
	}
	return names
}

func (m *Manager) RegisterChannel(name string, channel Channel) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.channels[name] = channel
	if m.mux != nil {
		m.registerChannelHTTPHandler(name, channel)
	}
}

func (m *Manager) UnregisterChannel(name string) {
	m.mu.Lock()
	if ch, ok := m.channels[name]; ok && m.mux != nil {
		m.unregisterChannelHTTPHandler(name, ch)
	}
	w := m.workers[name]
	delete(m.workers, name)
	delete(m.channels, name)
	m.mu.Unlock()

	if w == nil {
		return
	}
	w.closeQueues()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	waitDone := func(ch <-chan struct{}) bool {
		select {
		case <-ch:
			return true
		case <-timer.C:
			return false
		}
	}
	if !waitDone(w.done) || !waitDone(w.mediaDone) {
		logger.WarnCF("channels", "Timed out waiting for channel worker drain on unregister", map[string]any{
			"channel": name,
		})
	}
	if w.cancel != nil {
		w.cancel()
	}
}
