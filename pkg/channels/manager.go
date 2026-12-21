// PicoClaw - Ultra-lightweight personal AI agent
// Inspired by and based on nanobot: https://github.com/HKUDS/nanobot
// License: MIT
//
// Copyright (c) 2026 PicoClaw contributors

package channels

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/constants"
	runtimeevents "github.com/sipeed/picoclaw/pkg/events"
	"github.com/sipeed/picoclaw/pkg/health"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/media"
	"github.com/sipeed/picoclaw/pkg/utils"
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
	channels                  map[string]Channel
	workers                   map[string]*channelWorker
	bus                       *bus.MessageBus
	runtimeEvents             runtimeevents.Bus
	config                    *config.Config
	mediaStore                media.MediaStore
	dispatchTask              *asyncTask
	dispatchers               sync.WaitGroup
	mux                       *dynamicServeMux
	httpServer                *http.Server
	httpListeners             []net.Listener
	mu                        sync.RWMutex
	stopMu                    sync.Mutex
	placeholders              sync.Map          // "channel:chatID" → placeholderID (string)
	typingStops               sync.Map          // "channel:chatID" → func()
	reactionUndos             sync.Map          // "channel:chatID" → reactionEntry
	streamActive              sync.Map          // streamSuppressionKey → true (set when streamer.Finalize sent the message)
	streamAuxiliaryTombstones sync.Map          // streamSuppressionKey → time.Time (drops late auxiliary messages after stream final)
	channelHashes                map[string]string // channel name → config hash
	outboundFailureHandler       func(bus.OutboundMessage)
	outboundFailureResultHandler func(bus.OutboundMessage, DeliveryResult)
}

type mediaStoreSetter interface {
	SetMediaStore(s media.MediaStore)
}

// ManagerOption configures a channel Manager.
type ManagerOption func(*Manager)

// WithRuntimeEvents injects the runtime event bus used for channel observations.
func WithRuntimeEvents(eventBus runtimeevents.Bus) ManagerOption {
	return func(m *Manager) {
		m.runtimeEvents = eventBus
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

type toolFeedbackMessageTracker interface {
	RecordToolFeedbackMessage(chatID, messageID, content string)
	ClearToolFeedbackMessage(chatID string)
}

type toolFeedbackMessageCleaner interface {
	DismissToolFeedbackMessage(ctx context.Context, chatID string)
}

type toolFeedbackMessageTargetResolver interface {
	ToolFeedbackMessageChatID(chatID string, outboundCtx *bus.InboundContext) string
}

type toolFeedbackMessageContentPreparer interface {
	PrepareToolFeedbackMessageContent(content string) string
}

type asyncTask struct {
	cancel context.CancelFunc
}

func outboundMessageChannel(msg bus.OutboundMessage) string {
	return msg.Context.Channel
}

func outboundMessageChatID(msg bus.OutboundMessage) string {
	return msg.ChatID
}

func outboundMessageIsToolFeedback(msg bus.OutboundMessage) bool {
	if len(msg.Context.Raw) == 0 {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(msg.Context.Raw["message_kind"]), "tool_feedback")
}

func outboundMessageIsToolCalls(msg bus.OutboundMessage) bool {
	if len(msg.Context.Raw) == 0 {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(msg.Context.Raw["message_kind"]), "tool_calls")
}

func outboundMessageHasAuxiliaryKind(msg bus.OutboundMessage) bool {
	if len(msg.Context.Raw) == 0 {
		return false
	}
	return strings.TrimSpace(msg.Context.Raw["message_kind"]) != ""
}

func outboundMessageIsFinal(msg bus.OutboundMessage) bool {
	if len(msg.Context.Raw) == 0 {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(msg.Context.Raw["outbound_kind"]), "final")
}

func outboundMessageBypassesPlaceholderEdit(msg bus.OutboundMessage) bool {
	if len(msg.Context.Raw) == 0 {
		return false
	}
	kind := strings.TrimSpace(msg.Context.Raw["message_kind"])
	return strings.EqualFold(kind, "thought") || strings.EqualFold(kind, "tool_calls")
}

func outboundMessageEditPayload(msg bus.OutboundMessage, content string) map[string]any {
	payload := map[string]any{
		"content": content,
	}
	if len(msg.Context.Raw) == 0 {
		return payload
	}
	if modelName := strings.TrimSpace(msg.Context.Raw["model_name"]); modelName != "" {
		payload["model_name"] = modelName
	}
	return payload
}

func outboundMediaChannel(msg bus.OutboundMediaMessage) string {
	return msg.Context.Channel
}

func outboundMediaChatID(msg bus.OutboundMediaMessage) string {
	return msg.ChatID
}

func streamSuppressionKey(channel, chatID, sessionKey string) string {
	key := channel + ":" + chatID
	if strings.TrimSpace(sessionKey) == "" {
		return key
	}
	return key + ":" + sessionKey
}

func trackedToolFeedbackMessageChatID(ch Channel, chatID string, outboundCtx *bus.InboundContext) string {
	if resolver, ok := ch.(toolFeedbackMessageTargetResolver); ok {
		if resolved := strings.TrimSpace(resolver.ToolFeedbackMessageChatID(chatID, outboundCtx)); resolved != "" {
			return resolved
		}
	}
	return strings.TrimSpace(chatID)
}

func dismissTrackedToolFeedbackMessage(
	ctx context.Context,
	ch Channel,
	chatID string,
	outboundCtx *bus.InboundContext,
) {
	trackedChatID := trackedToolFeedbackMessageChatID(ch, chatID, outboundCtx)
	if trackedChatID == "" {
		return
	}
	if cleaner, ok := ch.(toolFeedbackMessageCleaner); ok {
		cleaner.DismissToolFeedbackMessage(ctx, trackedChatID)
		return
	}
	if tracker, ok := ch.(toolFeedbackMessageTracker); ok {
		tracker.ClearToolFeedbackMessage(trackedChatID)
	}
}

func clearTrackedToolFeedbackMessage(
	ch Channel,
	chatID string,
	outboundCtx *bus.InboundContext,
) {
	trackedChatID := trackedToolFeedbackMessageChatID(ch, chatID, outboundCtx)
	if trackedChatID == "" {
		return
	}
	if tracker, ok := ch.(toolFeedbackMessageTracker); ok {
		tracker.ClearToolFeedbackMessage(trackedChatID)
	}
}

// DismissToolFeedback clears any tracked tool feedback animation for the
// given channel/chat. This is called when a turn ends without a final
// response (e.g., ResponseHandled tools) to stop orphaned animation goroutines.
// outboundCtx carries topic/thread info for channels that use scoped tracker
// keys (e.g., Telegram forum topics); may be nil for non-topic channels.
func (m *Manager) DismissToolFeedback(
	ctx context.Context, channelName, chatID string, outboundCtx *bus.InboundContext,
) {
	ch, ok := m.GetChannel(channelName)
	if !ok {
		return
	}
	dismissTrackedToolFeedbackMessage(ctx, ch, chatID, outboundCtx)
}

func prepareToolFeedbackMessageContent(ch Channel, content string) string {
	prepared := strings.TrimSpace(content)
	if prepared == "" {
		return ""
	}
	if preparer, ok := ch.(toolFeedbackMessageContentPreparer); ok {
		if candidate := strings.TrimSpace(preparer.PrepareToolFeedbackMessageContent(prepared)); candidate != "" {
			return candidate
		}
	}
	return prepared
}

func (m *Manager) toolFeedbackSeparateMessagesEnabled() bool {
	if m == nil {
		return false
	}
	m.mu.RLock()
	cfg := m.config
	m.mu.RUnlock()
	if cfg == nil {
		return false
	}
	return cfg.Agents.Defaults.IsToolFeedbackSeparateMessagesEnabled()
}

func (m *Manager) splitOnMarkerEnabled() bool {
	if m == nil {
		return false
	}
	m.mu.RLock()
	cfg := m.config
	m.mu.RUnlock()
	return cfg != nil && cfg.Agents.Defaults.SplitOnMarker
}

// RecordPlaceholder registers a placeholder message for later editing.
// Implements PlaceholderRecorder.
func (m *Manager) RecordPlaceholder(channel, chatID, placeholderID string) {
	key := channel + ":" + chatID
	m.placeholders.Store(key, placeholderEntry{id: placeholderID, createdAt: time.Now()})
}

// SendPlaceholder sends a "Thinking…" placeholder for the given channel/chatID
// and records it for later editing. Returns true if a placeholder was sent.
func (m *Manager) SendPlaceholder(ctx context.Context, channel, chatID string) bool {
	m.mu.RLock()
	ch, ok := m.channels[channel]
	m.mu.RUnlock()
	if !ok {
		return false
	}
	pc, ok := ch.(PlaceholderCapable)
	if !ok {
		return false
	}
	phID, err := pc.SendPlaceholder(ctx, chatID)
	if err != nil || phID == "" {
		return false
	}
	m.RecordPlaceholder(channel, chatID, phID)
	return true
}

// RecordTypingStop registers a typing stop function for later invocation.
// Implements PlaceholderRecorder.
func (m *Manager) RecordTypingStop(channel, chatID string, stop func()) {
	key := channel + ":" + chatID
	entry := typingEntry{stop: stop, createdAt: time.Now()}
	if previous, loaded := m.typingStops.Swap(key, entry); loaded {
		if oldEntry, ok := previous.(typingEntry); ok && oldEntry.stop != nil {
			oldEntry.stop()
		}
	}
}

// InvokeTypingStop invokes the registered typing stop function for the given channel and chatID.
// It is safe to call even when no typing indicator is active (no-op).
// Used by the agent loop to stop typing when processing completes (success, error, or panic),
// regardless of whether an outbound message is published.
func (m *Manager) InvokeTypingStop(channel, chatID string) {
	key := channel + ":" + chatID
	if v, loaded := m.typingStops.LoadAndDelete(key); loaded {
		if entry, ok := v.(typingEntry); ok {
			entry.stop()
		}
	}
}

// RecordReactionUndo registers a reaction undo function for later invocation.
// Implements PlaceholderRecorder.
func (m *Manager) RecordReactionUndo(channel, chatID string, undo func()) {
	key := channel + ":" + chatID
	m.reactionUndos.Store(key, reactionEntry{undo: undo, createdAt: time.Now()})
}

// preSend handles typing stop, reaction undo, and placeholder editing before sending a message.
// Returns the delivered message IDs and true when delivery completed before a normal Send.
func (m *Manager) preSend(ctx context.Context, name string, msg bus.OutboundMessage, ch Channel) ([]string, bool) {
	chatID := outboundMessageChatID(msg)
	key := name + ":" + chatID
	streamKey := streamSuppressionKey(name, chatID, msg.SessionKey)

	isToolFeedback := outboundMessageIsToolFeedback(msg)
	isToolCalls := outboundMessageIsToolCalls(msg)
	isAuxiliaryMessage := outboundMessageHasAuxiliaryKind(msg)
	isFinalMessage := outboundMessageIsFinal(msg)
	separateToolFeedbackMessages := m.toolFeedbackSeparateMessagesEnabled()

	// 1. Stop typing only when this outbound is a real (non-auxiliary) message.
	// Thought, tool_calls and tool_feedback messages mean the turn is still
	// running; keeping the typing indicator (and the web stop button) active
	// matters because the first visible message can arrive long before the
	// agent finishes. Completion without a final message is covered by
	// AgentLoop's deferred InvokeTypingStop.
	if !isAuxiliaryMessage || isFinalMessage {
		if v, loaded := m.typingStops.LoadAndDelete(key); loaded {
			if entry, ok := v.(typingEntry); ok {
				runWithShortTimeout(entry.stop, preSendHookTimeout) // idempotent, safe
			}
		}
	}

	// 2. Undo reaction
	if v, loaded := m.reactionUndos.LoadAndDelete(key); loaded {
		if entry, ok := v.(reactionEntry); ok {
			runWithShortTimeout(entry.undo, preSendHookTimeout) // idempotent, safe
		}
	}

	// 3. If a stream already finalized this chat, stale auxiliary messages must
	// be dropped without consuming the final-response marker. Streaming
	// finalization bypasses the worker queue, so older queued feedback/thoughts
	// can arrive before the normal final outbound message that cleans up the
	// marker and placeholder.
	// Note: tool_calls messages must NOT be dropped as they represent new tool
	// invocations for the current turn that must be delivered to the UI.
	if isAuxiliaryMessage && !isToolCalls {
		if _, loaded := m.streamActive.Load(streamKey); loaded {
			return nil, true
		}
		if m.streamAuxiliaryTombstoneActive(streamKey) {
			return nil, true
		}
	}

	// 4. If a stream already finalized this turn, skip only the duplicate final
	// outbound. Earlier queued visible messages must still be delivered.
	if isFinalMessage {
		if _, loaded := m.streamActive.LoadAndDelete(streamKey); loaded {
			if v, loaded := m.placeholders.LoadAndDelete(key); loaded {
				if entry, ok := v.(placeholderEntry); ok && entry.id != "" {
					// Prefer deleting the placeholder (cleaner UX than editing to same content)
					if deleter, ok := ch.(MessageDeleter); ok {
						deleter.DeleteMessage(ctx, chatID, entry.id) // best effort
					} else if editor, ok := ch.(MessageEditor); ok {
						if payloadEditor, ok := ch.(MessageEditorWithPayload); ok {
							_ = payloadEditor.EditMessageWithPayload(
								ctx,
								chatID,
								entry.id,
								outboundMessageEditPayload(msg, msg.Content),
							)
						} else {
							editor.EditMessage(ctx, chatID, entry.id, msg.Content) // fallback
						}
					}
				}
			}
			if !isToolFeedback {
				if separateToolFeedbackMessages {
					clearTrackedToolFeedbackMessage(ch, chatID, &msg.Context)
				} else {
					dismissTrackedToolFeedbackMessage(ctx, ch, chatID, &msg.Context)
				}
			}
			return nil, true
		}
	}

	if _, loaded := m.streamActive.Load(streamKey); loaded {
		return nil, false
	}
	if m.streamActiveForChat(name, chatID) {
		return nil, false
	}

	if !isAuxiliaryMessage {
		m.streamAuxiliaryTombstones.Delete(streamKey)
	}

	if separateToolFeedbackMessages {
		clearTrackedToolFeedbackMessage(ch, chatID, &msg.Context)
	}

	// 5. Try editing placeholder
	if v, loaded := m.placeholders.LoadAndDelete(key); loaded {
		if entry, ok := v.(placeholderEntry); ok && entry.id != "" {
			if isToolFeedback && separateToolFeedbackMessages {
				if deleter, ok := ch.(MessageDeleter); ok {
					deleter.DeleteMessage(ctx, chatID, entry.id) // best effort
				}
				return nil, false
			}
			if outboundMessageBypassesPlaceholderEdit(msg) {
				if deleter, ok := ch.(MessageDeleter); ok {
					deleter.DeleteMessage(ctx, chatID, entry.id) // best effort
				}
				return nil, false
			}
			if editor, ok := ch.(MessageEditor); ok {
				content := msg.Content
				trackedContent := msg.Content
				if isToolFeedback {
					trackedContent = prepareToolFeedbackMessageContent(ch, msg.Content)
					content = InitialAnimatedToolFeedbackContent(trackedContent)
				}
				err := func() error {
					if payloadEditor, ok := ch.(MessageEditorWithPayload); ok {
						return payloadEditor.EditMessageWithPayload(
							ctx,
							chatID,
							entry.id,
							outboundMessageEditPayload(msg, content),
						)
					}
					return editor.EditMessage(ctx, chatID, entry.id, content)
				}()
				if err == nil {
					trackedChatID := trackedToolFeedbackMessageChatID(ch, chatID, &msg.Context)
					if tracker, ok := ch.(toolFeedbackMessageTracker); ok && isToolFeedback {
						tracker.RecordToolFeedbackMessage(trackedChatID, entry.id, trackedContent)
					} else if !isToolFeedback {
						dismissTrackedToolFeedbackMessage(ctx, ch, chatID, &msg.Context)
					}
					return []string{entry.id}, true
				}
				// edit failed → fall through to normal Send
			}
		}
	}

	return nil, false
}

// preSendMedia handles typing stop, reaction undo, and placeholder cleanup
// before sending media attachments. Unlike preSend for text messages, media
// delivery never edits the placeholder because there is no text payload to
// replace it with; it only attempts to delete the placeholder when possible.
func (m *Manager) preSendMedia(ctx context.Context, name string, msg bus.OutboundMediaMessage, ch Channel) {
	chatID := outboundMediaChatID(msg)
	key := name + ":" + chatID
	streamKey := streamSuppressionKey(name, chatID, msg.SessionKey)

	// 1. Stop typing
	if v, loaded := m.typingStops.LoadAndDelete(key); loaded {
		if entry, ok := v.(typingEntry); ok {
			runWithShortTimeout(entry.stop, preSendHookTimeout) // idempotent, safe
		}
	}

	// 2. Undo reaction
	if v, loaded := m.reactionUndos.LoadAndDelete(key); loaded {
		if entry, ok := v.(reactionEntry); ok {
			runWithShortTimeout(entry.undo, preSendHookTimeout) // idempotent, safe
		}
	}

	// 3. Clear any finalized stream markers for this chat before media delivery.
	m.streamActive.LoadAndDelete(streamKey)
	m.streamAuxiliaryTombstones.Delete(streamKey)

	if m.toolFeedbackSeparateMessagesEnabled() {
		clearTrackedToolFeedbackMessage(ch, chatID, &msg.Context)
	}

	// 4. Delete placeholder if present.
	if v, loaded := m.placeholders.LoadAndDelete(key); loaded {
		if entry, ok := v.(placeholderEntry); ok && entry.id != "" {
			if deleter, ok := ch.(MessageDeleter); ok {
				deleter.DeleteMessage(ctx, chatID, entry.id) // best effort
			}
		}
	}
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

// GetStreamer implements bus.StreamDelegate.
// It checks if the named channel supports streaming and returns a Streamer.
func (m *Manager) GetStreamer(ctx context.Context, channelName, chatID, sessionKey string) (bus.Streamer, bool) {
	m.mu.RLock()
	ch, exists := m.channels[channelName]
	m.mu.RUnlock()

	if !exists {
		return nil, false
	}

	sc, ok := ch.(StreamingCapable)
	if !ok {
		return nil, false
	}

	streamer, err := sc.BeginStream(ctx, chatID)
	if err != nil {
		logger.DebugCF("channels", "Streaming unavailable, falling back to placeholder", map[string]any{
			"channel": channelName,
			"error":   err.Error(),
		})
		return nil, false
	}

	// Mark streamActive on Finalize so preSend knows to clean up the placeholder
	// and late auxiliary messages cannot leak after streaming produced a final.
	streamKey := streamSuppressionKey(channelName, chatID, sessionKey)
	placeholderKey := channelName + ":" + chatID
	clearMarker := func() {
		m.streamActive.Delete(streamKey)
	}
	onFinalize := func(finalizeCtx context.Context, finalContent string) {
		if m.toolFeedbackSeparateMessagesEnabled() {
			clearTrackedToolFeedbackMessage(
				ch,
				chatID,
				&bus.InboundContext{
					Channel: channelName,
					ChatID:  chatID,
				},
			)
		} else {
			dismissTrackedToolFeedbackMessage(
				finalizeCtx,
				ch,
				chatID,
				&bus.InboundContext{
					Channel: channelName,
					ChatID:  chatID,
				},
			)
		}
		if v, loaded := m.placeholders.LoadAndDelete(placeholderKey); loaded {
			if entry, ok := v.(placeholderEntry); ok && entry.id != "" {
				if deleter, ok := ch.(MessageDeleter); ok {
					deleter.DeleteMessage(finalizeCtx, chatID, entry.id) // best effort
				} else if editor, ok := ch.(MessageEditor); ok {
					editor.EditMessage(finalizeCtx, chatID, entry.id, finalContent) // best effort fallback
				}
			}
		}
		m.streamActive.Store(streamKey, time.Now())
		m.streamAuxiliaryTombstones.Store(streamKey, time.Now())
	}

	if m.splitOnMarkerEnabled() {
		return &splitMarkerStreamer{
			current:     streamer,
			reasoning:   reasoningStreamerFrom(streamer),
			begin:       func(beginCtx context.Context) (bus.Streamer, error) { return sc.BeginStream(beginCtx, chatID) },
			onFinalize:  onFinalize,
			clearMarker: clearMarker,
		}, true
	}

	return &finalizeHookStreamer{
		Streamer:    streamer,
		clearMarker: clearMarker,
		onFinalize:  onFinalize,
	}, true
}

func reasoningStreamerFrom(streamer bus.Streamer) bus.ReasoningStreamer {
	if reasoningStreamer, ok := streamer.(bus.ReasoningStreamer); ok {
		return reasoningStreamer
	}
	return nil
}

type modelNameStreamer interface {
	SetModelName(modelName string)
}

func setStreamerModelName(streamer any, modelName string) {
	setter, ok := streamer.(modelNameStreamer)
	if !ok {
		return
	}
	setter.SetModelName(modelName)
}

type turnUsageStreamer interface {
	SetTurnUsage(inputTokens, outputTokens int)
}

// setStreamerTurnUsage forwards real per-turn token usage to a streamer that
// supports it, transparently unwrapping the manager's streamer wrappers.
func setStreamerTurnUsage(streamer any, inputTokens, outputTokens int) {
	setter, ok := streamer.(turnUsageStreamer)
	if !ok {
		return
	}
	setter.SetTurnUsage(inputTokens, outputTokens)
}

// splitMarkerStreamer turns accumulated streaming text containing
// MessageSplitMarker into separate channel stream messages.
type splitMarkerStreamer struct {
	mu               sync.Mutex
	current          bus.Streamer
	reasoning        bus.ReasoningStreamer
	begin            func(context.Context) (bus.Streamer, error)
	completedParts   int
	finalized        bool
	onFinalize       func(context.Context, string)
	clearMarker      func()
	modelName        string
	turnInputTokens  int
	turnOutputTokens int
}

func (s *splitMarkerStreamer) Update(ctx context.Context, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updateLocked(ctx, content)
}

func (s *splitMarkerStreamer) Finalize(ctx context.Context, content string) error {
	return s.FinalizeWithContext(ctx, content, nil)
}

func (s *splitMarkerStreamer) FinalizeWithContext(ctx context.Context, content string, usage *bus.ContextUsage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.finalizeLocked(ctx, content, usage); err != nil {
		return err
	}
	s.runFinalizeHook(ctx, content)
	return nil
}

func (s *splitMarkerStreamer) UpdateReasoning(ctx context.Context, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reasoning == nil {
		return nil
	}
	setStreamerModelName(s.reasoning, s.modelName)
	return s.reasoning.UpdateReasoning(ctx, content)
}

func (s *splitMarkerStreamer) FinalizeReasoning(ctx context.Context, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reasoning == nil {
		return nil
	}
	setStreamerModelName(s.reasoning, s.modelName)
	return s.reasoning.FinalizeReasoning(ctx, content)
}

func (s *splitMarkerStreamer) SetModelName(modelName string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.modelName = strings.TrimSpace(modelName)
	setStreamerModelName(s.current, s.modelName)
	setStreamerModelName(s.reasoning, s.modelName)
}

func (s *splitMarkerStreamer) SetTurnUsage(inputTokens, outputTokens int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.turnInputTokens = inputTokens
	s.turnOutputTokens = outputTokens
	setStreamerTurnUsage(s.current, s.turnInputTokens, s.turnOutputTokens)
}

func (s *splitMarkerStreamer) Cancel(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current != nil {
		s.current.Cancel(ctx)
	}
}

func (s *splitMarkerStreamer) ClearFinalizedStreamMarker() {
	if s.clearMarker != nil {
		s.clearMarker()
	}
}

func (s *splitMarkerStreamer) updateLocked(ctx context.Context, content string) error {
	parts := strings.Split(content, MessageSplitMarker)
	completedLimit := len(parts) - 1
	if err := s.finalizeCompletedPartsLocked(ctx, parts, completedLimit, nil); err != nil {
		return err
	}
	active := strings.TrimSpace(parts[len(parts)-1])
	if active == "" {
		return nil
	}
	if err := s.ensureCurrentLocked(ctx); err != nil {
		return err
	}
	return s.current.Update(ctx, active)
}

func (s *splitMarkerStreamer) finalizeLocked(ctx context.Context, content string, usage *bus.ContextUsage) error {
	parts := strings.Split(content, MessageSplitMarker)
	return s.finalizeCompletedPartsLocked(ctx, parts, len(parts), usage)
}

func (s *splitMarkerStreamer) finalizeCompletedPartsLocked(
	ctx context.Context,
	parts []string,
	limit int,
	usage *bus.ContextUsage,
) error {
	for s.completedParts < limit {
		content := strings.TrimSpace(parts[s.completedParts])
		isLast := s.completedParts == limit-1
		if content != "" {
			if err := s.ensureCurrentLocked(ctx); err != nil {
				return err
			}
			if isLast && usage != nil {
				if contextStreamer, ok := s.current.(bus.ContextUsageStreamer); ok {
					if err := contextStreamer.FinalizeWithContext(ctx, content, usage); err != nil {
						return err
					}
				} else if err := s.current.Finalize(ctx, content); err != nil {
					return err
				}
			} else if err := s.current.Finalize(ctx, content); err != nil {
				return err
			}
			s.current = nil
		}
		s.completedParts++
	}
	return nil
}

func (s *splitMarkerStreamer) ensureCurrentLocked(ctx context.Context) error {
	if s.current != nil {
		return nil
	}
	if s.begin == nil {
		return fmt.Errorf("streamer is not initialized")
	}
	streamer, err := s.begin(ctx)
	if err != nil {
		return err
	}
	s.current = streamer
	setStreamerModelName(s.current, s.modelName)
	setStreamerTurnUsage(s.current, s.turnInputTokens, s.turnOutputTokens)
	return nil
}

func (s *splitMarkerStreamer) runFinalizeHook(ctx context.Context, content string) {
	if s.finalized {
		return
	}
	s.finalized = true
	if s.onFinalize != nil {
		s.onFinalize(ctx, content)
	}
}

func (m *Manager) streamAuxiliaryTombstoneActive(key string) bool {
	v, ok := m.streamAuxiliaryTombstones.Load(key)
	if !ok {
		return false
	}
	createdAt, ok := v.(time.Time)
	if !ok || time.Since(createdAt) > streamAuxiliaryTombstoneTTL {
		m.streamAuxiliaryTombstones.Delete(key)
		return false
	}
	return true
}

func (m *Manager) streamActiveForChat(channel, chatID string) bool {
	chatKey := streamSuppressionKey(channel, chatID, "")
	found := false
	m.streamActive.Range(func(key, _ any) bool {
		keyString, ok := key.(string)
		if !ok {
			return true
		}
		if keyString == chatKey || strings.HasPrefix(keyString, chatKey+":") {
			found = true
			return false
		}
		return true
	})
	return found
}

// finalizeHookStreamer wraps a Streamer to run a hook on Finalize.
type finalizeHookStreamer struct {
	Streamer
	onFinalize  func(context.Context, string)
	clearMarker func()
}

func (s *finalizeHookStreamer) Finalize(ctx context.Context, content string) error {
	if err := s.Streamer.Finalize(ctx, content); err != nil {
		return err
	}
	s.runFinalizeHook(ctx, content)
	return nil
}

func (s *finalizeHookStreamer) FinalizeWithContext(ctx context.Context, content string, usage *bus.ContextUsage) error {
	if streamer, ok := s.Streamer.(bus.ContextUsageStreamer); ok {
		if err := streamer.FinalizeWithContext(ctx, content, usage); err != nil {
			return err
		}
	} else if err := s.Streamer.Finalize(ctx, content); err != nil {
		return err
	}
	s.runFinalizeHook(ctx, content)
	return nil
}

func (s *finalizeHookStreamer) UpdateReasoning(ctx context.Context, content string) error {
	if streamer, ok := s.Streamer.(bus.ReasoningStreamer); ok {
		return streamer.UpdateReasoning(ctx, content)
	}
	return nil
}

func (s *finalizeHookStreamer) FinalizeReasoning(ctx context.Context, content string) error {
	if streamer, ok := s.Streamer.(bus.ReasoningStreamer); ok {
		return streamer.FinalizeReasoning(ctx, content)
	}
	return nil
}

func (s *finalizeHookStreamer) SetModelName(modelName string) {
	setStreamerModelName(s.Streamer, strings.TrimSpace(modelName))
}

func (s *finalizeHookStreamer) SetTurnUsage(inputTokens, outputTokens int) {
	setStreamerTurnUsage(s.Streamer, inputTokens, outputTokens)
}

func (s *finalizeHookStreamer) runFinalizeHook(ctx context.Context, content string) {
	if s.onFinalize != nil {
		s.onFinalize(ctx, content)
	}
}

func (s *finalizeHookStreamer) ClearFinalizedStreamMarker() {
	if s.clearMarker != nil {
		s.clearMarker()
	}
}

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

// SetupHTTPServerListeners creates a shared HTTP server on pre-opened listeners.
// When listeners is empty it falls back to Addr-based ListenAndServe behavior.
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
		if len(failedStarts) == 0 {
			return fmt.Errorf("failed to start any enabled channels")
		}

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
			logger.WarnCF("channels", "Timed out waiting for canceled channel workers to exit on shutdown", map[string]any{
				"grace_timeout": workerCancelGraceTimeout.String(),
			})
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
	for name, channel := range channels {
		logger.InfoCF("channels", "Stopping channel", map[string]any{
			"channel": name,
		})
		if err := channel.Stop(ctx); err != nil {
			logger.ErrorCF("channels", "Error stopping channel", map[string]any{
				"channel": name,
				"error":   err.Error(),
			})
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

	logger.InfoC("channels", "All channels stopped")
	return nil
}

// newChannelWorker creates a channelWorker with a rate limiter configured
// for the given channel type. channelType is used for rate limit lookup.
func newChannelWorker(name string, ch Channel, channelType string) *channelWorker {
	rateVal := float64(defaultRateLimit)
	if r, ok := channelRateConfig[channelType]; ok {
		rateVal = r
	}
	burst := int(math.Max(1, math.Ceil(rateVal/2)))
	workerCtx, workerCancel := context.WithCancel(context.Background())

	return &channelWorker{
		ch:         ch,
		queue:      make(chan bus.OutboundMessage, defaultChannelQueueSize),
		mediaQueue: make(chan bus.OutboundMediaMessage, defaultChannelQueueSize),
		done:       make(chan struct{}),
		mediaDone:  make(chan struct{}),
		closing:    make(chan struct{}),
		limiter:    rate.NewLimiter(rate.Limit(rateVal), burst),
		ctx:        workerCtx,
		cancel:     workerCancel,
	}
}

// runWorker processes outbound messages for a single channel.
// Message processing follows this order:
//  1. SplitByMarker (if enabled in config) - LLM semantic marker-based splitting
//  2. SplitMessage - channel-specific length-based splitting (MaxMessageLength)
func (m *Manager) runWorker(ctx context.Context, name string, w *channelWorker) {
	defer close(w.done)
	for {
		select {
		case msg, ok := <-w.queue:
			if !ok {
				return
			}
			maxLen := 0
			if mlp, ok := w.ch.(MessageLengthProvider); ok {
				maxLen = mlp.MaxMessageLength()
			}

			// Collect all message chunks to send
			var chunks []string

			// Step 1: Try marker-based splitting if enabled.
			// Tool feedback must stay a single message, so it skips marker splitting.
			// Stream-final duplicate responses must also stay intact so preSend can
			// consume the whole final message before any marker chunk leaks.
			if m.finalizedStreamActiveForMessage(name, msg) {
				chunks = []string{msg.Content}
			} else if m.splitOnMarkerEnabled() && !outboundMessageIsToolFeedback(msg) {
				if markerChunks := SplitByMarker(msg.Content); len(markerChunks) > 1 {
					for _, chunk := range markerChunks {
						chunkMsg := msg
						chunkMsg.Content = chunk
						chunks = append(chunks, splitOutboundMessageContent(chunkMsg, maxLen)...)
					}
				}
			}

			// Step 2: Fallback to length-based splitting if no chunks from marker
			if len(chunks) == 0 {
				chunks = splitOutboundMessageContent(msg, maxLen)
			}

			// Step 3: Send all chunks
			if len(chunks) > 1 {
				confirmedIDs := make([]string, 0, len(chunks))
				confirmedParts := 0
				for i, chunk := range chunks {
					chunkMsg := msg
					chunkMsg.Content = chunk
					result := m.sendWithRetryOpts(ctx, name, w, chunkMsg, false)
					if result.State == DeliveryConfirmed {
						confirmedParts++
						confirmedIDs = append(confirmedIDs, result.MessageIDs...)
						continue
					}
					state := result.State
					if confirmedParts > 0 {
						state = DeliveryPartial
					}
					m.publishOutboundFailed(name, msg, DeliveryResult{
						State:      state,
						MessageIDs: confirmedIDs,
						FailedPart: i,
						Err:        result.Err,
					}, false)
					break
				}
			} else if len(chunks) == 1 {
				chunkMsg := msg
				chunkMsg.Content = chunks[0]
				m.sendWithRetryOpts(ctx, name, w, chunkMsg, true)
			}
		case <-ctx.Done():
			return
		}
	}
}

func (m *Manager) finalizedStreamActiveForMessage(channelName string, msg bus.OutboundMessage) bool {
	if m == nil || !outboundMessageIsFinal(msg) {
		return false
	}
	chatID := outboundMessageChatID(msg)
	if strings.TrimSpace(channelName) == "" || strings.TrimSpace(chatID) == "" {
		return false
	}
	_, active := m.streamActive.Load(streamSuppressionKey(channelName, chatID, msg.SessionKey))
	return active
}

// splitOutboundMessageContent splits regular outbound content by maxLen, but
// keeps tool feedback in a single message by truncating the explanation body.
func splitOutboundMessageContent(msg bus.OutboundMessage, maxLen int) []string {
	if maxLen > 0 {
		if outboundMessageIsToolFeedback(msg) {
			animationSafeLen := maxLen - MaxToolFeedbackAnimationFrameLength()
			if animationSafeLen <= 0 {
				animationSafeLen = maxLen
			}
			if len([]rune(msg.Content)) > animationSafeLen {
				return []string{utils.FitToolFeedbackMessage(msg.Content, animationSafeLen)}
			}
			return []string{msg.Content}
		}
		if len([]rune(msg.Content)) > maxLen {
			return SplitMessage(msg.Content, maxLen)
		}
	}
	return []string{msg.Content}
}

// sendWithRetry sends a message through the channel with rate limiting and
// retry logic. It classifies errors to determine the retry strategy:
//   - ErrNotRunning / ErrSendFailed: permanent, no retry
//   - ErrRateLimit: fixed delay retry
//   - ErrTemporary / unknown: exponential backoff retry
func (m *Manager) sendWithRetry(
	ctx context.Context,
	name string,
	w *channelWorker,
	msg bus.OutboundMessage,
) DeliveryResult {
	return m.sendWithRetryOpts(ctx, name, w, msg, true)
}

func (m *Manager) sendWithRetryOpts(
	ctx context.Context,
	name string,
	w *channelWorker,
	msg bus.OutboundMessage,
	emitFailure bool,
) DeliveryResult {
	// Rate limit: wait for token
	if err := w.limiter.Wait(ctx); err != nil {
		// ctx canceled before a send was attempted
		m.publishChannelEvent(
			runtimeevents.KindChannelRateLimited,
			name,
			scopeFromOutboundContext(msg.Context),
			runtimeevents.SeverityWarn,
			ChannelOutboundPayload{
				ContentLen:       len([]rune(msg.Content)),
				ReplyToMessageID: msg.ReplyToMessageID,
				Error:            err.Error(),
			},
		)
		res := DeliveryResult{State: DeliveryFailed, Err: err}
		if emitFailure {
			m.publishOutboundFailed(name, msg, res, false)
		}
		return res
	}

	// Pre-send: stop typing and try to edit placeholder
	if msgIDs, handled := m.preSend(ctx, name, msg, w.ch); handled {
		m.publishOutboundSent(name, msg, msgIDs)
		return DeliveryResult{State: DeliveryConfirmed, MessageIDs: msgIDs}
	}

	var lastErr error
	var msgIDs []string
	for attempt := 0; attempt <= maxRetries; attempt++ {
		msgIDs, lastErr = w.ch.Send(ctx, msg)
		if lastErr == nil {
			m.publishOutboundSent(name, msg, msgIDs)
			return DeliveryResult{State: DeliveryConfirmed, MessageIDs: msgIDs}
		}

		// Permanent failures — don't retry
		if errors.Is(lastErr, ErrNotRunning) || errors.Is(lastErr, ErrSendFailed) ||
			errors.Is(lastErr, ErrOutcomeUnknown) {
			break
		}

		// Last attempt exhausted — don't sleep
		if attempt == maxRetries {
			break
		}

		// Rate limit error — fixed delay
		if errors.Is(lastErr, ErrRateLimit) {
			select {
			case <-time.After(rateLimitDelay):
				continue
			case <-ctx.Done():
				res := DeliveryResult{State: DeliveryUnknown, Err: lastErr}
				if emitFailure {
					m.publishOutboundFailed(name, msg, res, false)
				}
				return res
			}
		}

		// ErrTemporary or unknown error — exponential backoff
		backoff := min(time.Duration(float64(baseBackoff)*math.Pow(2, float64(attempt))), maxBackoff)
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			res := DeliveryResult{State: DeliveryUnknown, Err: lastErr}
			if emitFailure {
				m.publishOutboundFailed(name, msg, res, false)
			}
			return res
		}
	}

	// All retries exhausted or permanent failure
	logger.ErrorCF("channels", "Send failed", map[string]any{
		"channel": name,
		"chat_id": outboundMessageChatID(msg),
		"error":   lastErr.Error(),
		"retries": maxRetries,
	})
	res := DeliveryResult{State: classifyDeliveryFailure(lastErr), Err: lastErr}
	if emitFailure {
		m.publishOutboundFailed(name, msg, res, false)
	}
	return res
}

func dispatchLoop[M any](
	ctx context.Context,
	m *Manager,
	ch <-chan M,
	getChannel func(M) string,
	enqueue func(context.Context, *channelWorker, M) bool,
	startMsg, stopMsg, unknownMsg, noWorkerMsg string,
) {
	logger.InfoC("channels", startMsg)

	for {
		select {
		case <-ctx.Done():
			logger.InfoC("channels", stopMsg)
			return

		case msg, ok := <-ch:
			if !ok {
				logger.InfoC("channels", stopMsg)
				return
			}

			channel := getChannel(msg)

			// Silently skip internal channels
			if constants.IsInternalChannel(channel) {
				continue
			}

			m.mu.RLock()
			_, exists := m.channels[channel]
			w, wExists := m.workers[channel]
			m.mu.RUnlock()

			if !exists {
				logger.WarnCF("channels", unknownMsg, map[string]any{"channel": channel})
				continue
			}

			if wExists && w != nil {
				if !enqueue(ctx, w, msg) {
					return
				}
			} else if exists {
				logger.WarnCF("channels", noWorkerMsg, map[string]any{"channel": channel})
			}
		}
	}
}

func (m *Manager) dispatchOutbound(ctx context.Context) {
	dispatchLoop(
		ctx, m,
		m.bus.OutboundChan(),
		func(msg bus.OutboundMessage) string { return outboundMessageChannel(msg) },
		func(ctx context.Context, w *channelWorker, msg bus.OutboundMessage) bool {
			if w.enqueue(ctx, msg) {
				m.publishOutboundQueued(outboundMessageChannel(msg), msg)
				return true
			}
			return ctx.Err() == nil
		},
		"Outbound dispatcher started",
		"Outbound dispatcher stopped",
		"Unknown channel for outbound message",
		"Channel has no active worker, skipping message",
	)
}

func (m *Manager) dispatchOutboundMedia(ctx context.Context) {
	dispatchLoop(
		ctx, m,
		m.bus.OutboundMediaChan(),
		func(msg bus.OutboundMediaMessage) string { return outboundMediaChannel(msg) },
		func(ctx context.Context, w *channelWorker, msg bus.OutboundMediaMessage) bool {
			if w.enqueueMedia(ctx, msg) {
				m.publishOutboundMediaQueued(outboundMediaChannel(msg), msg)
				return true
			}
			return ctx.Err() == nil
		},
		"Outbound media dispatcher started",
		"Outbound media dispatcher stopped",
		"Unknown channel for outbound media message",
		"Channel has no active worker, skipping media message",
	)
}

// runMediaWorker processes outbound media messages for a single channel.
func (m *Manager) runMediaWorker(ctx context.Context, name string, w *channelWorker) {
	defer close(w.mediaDone)
	for {
		select {
		case msg, ok := <-w.mediaQueue:
			if !ok {
				return
			}
			_, _ = m.sendMediaWithRetry(ctx, name, w, msg)
		case <-ctx.Done():
			return
		}
	}
}

func ensureMediaPartIDs(msg bus.OutboundMediaMessage) bus.OutboundMediaMessage {
	if len(msg.Parts) == 0 {
		return msg
	}
	parts := append([]bus.MediaPart(nil), msg.Parts...)
	for i := range parts {
		if strings.TrimSpace(parts[i].PartID) != "" {
			continue
		}
		sum := sha256.Sum256([]byte(fmt.Sprintf("%d|%s|%s|%s|%s|%s",
			i, parts[i].Type, parts[i].Ref, parts[i].Caption, parts[i].Filename, parts[i].ContentType)))
		parts[i].PartID = fmt.Sprintf("part-%d-%s", i, hex.EncodeToString(sum[:8]))
	}
	msg.Parts = parts
	return msg
}

// sendMediaWithRetry sends a media message through the channel with rate
// limiting and retry logic. It returns the confirmed message IDs and nil only
// when every part was confirmed.
func (m *Manager) sendMediaWithRetry(
	ctx context.Context,
	name string,
	w *channelWorker,
	msg bus.OutboundMediaMessage,
) ([]string, error) {
	res := m.sendMediaWithRetryResult(ctx, name, w, msg)
	if res.State == DeliveryConfirmed {
		return res.MessageIDs, nil
	}
	if res.Err != nil {
		return res.MessageIDs, res.Err
	}
	if res.State == DeliveryPartial {
		return res.MessageIDs, fmt.Errorf("channel %s media delivery partial at part %d", name, res.FailedPart)
	}
	return res.MessageIDs, fmt.Errorf("channel %s media delivery %s", name, res.State)
}

func (m *Manager) sendMediaWithRetryResult(
	ctx context.Context,
	name string,
	w *channelWorker,
	msg bus.OutboundMediaMessage,
) MediaSendResult {
	ms, ok := w.ch.(MediaSender)
	if !ok {
		err := fmt.Errorf("channel %q does not support media sending", name)
		logger.WarnCF("channels", "Channel does not support MediaSender", map[string]any{
			"channel": name,
			"error":   err.Error(),
		})
		return MediaSendResult{State: DeliveryFailed, Err: err}
	}
	msg = ensureMediaPartIDs(msg)

	// Rate limit: wait for token
	if err := w.limiter.Wait(ctx); err != nil {
		m.publishChannelEvent(
			runtimeevents.KindChannelRateLimited,
			name,
			scopeFromOutboundContext(msg.Context),
			runtimeevents.SeverityWarn,
			ChannelOutboundPayload{
				Media: true,
				Error: err.Error(),
			},
		)
		m.publishOutboundMediaFailed(name, msg, err)
		return MediaSendResult{State: DeliveryFailed, Err: err}
	}

	// Pre-send: stop typing and clean up any placeholder before sending media.
	m.preSendMedia(ctx, name, msg, w.ch)

	if sender, ok := w.ch.(MediaResultSender); ok {
		res := m.sendMediaResumableResult(ctx, w, sender, msg)
		if res.State == DeliveryConfirmed {
			m.publishOutboundMediaSent(name, msg, res.MessageIDs)
		} else {
			m.publishOutboundMediaFailed(name, msg, res.Err)
		}
		return res
	}

	var lastErr error
	var msgIDs []string
	for attempt := 0; attempt <= maxRetries; attempt++ {
		msgIDs, lastErr = ms.SendMedia(ctx, msg)
		if lastErr == nil {
			m.publishOutboundMediaSent(name, msg, msgIDs)
			return MediaSendResult{State: DeliveryConfirmed, MessageIDs: msgIDs}
		}

		// Permanent failures — don't retry
		if errors.Is(lastErr, ErrNotRunning) || errors.Is(lastErr, ErrSendFailed) ||
			errors.Is(lastErr, ErrOutcomeUnknown) {
			break
		}

		// Last attempt exhausted — don't sleep
		if attempt == maxRetries {
			break
		}

		// Rate limit error — fixed delay
		if errors.Is(lastErr, ErrRateLimit) {
			select {
			case <-time.After(rateLimitDelay):
				continue
			case <-ctx.Done():
				m.publishOutboundMediaFailed(name, msg, lastErr)
				return MediaSendResult{State: DeliveryUnknown, Err: lastErr}
			}
		}

		// ErrTemporary or unknown error — exponential backoff
		backoff := min(time.Duration(float64(baseBackoff)*math.Pow(2, float64(attempt))), maxBackoff)
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			m.publishOutboundMediaFailed(name, msg, lastErr)
			return MediaSendResult{State: DeliveryUnknown, Err: lastErr}
		}
	}

	logger.ErrorCF("channels", "SendMedia failed", map[string]any{
		"channel": name,
		"chat_id": outboundMediaChatID(msg),
		"error":   lastErr.Error(),
		"retries": maxRetries,
	})
	m.publishOutboundMediaFailed(name, msg, lastErr)
	return MediaSendResult{State: classifyDeliveryFailure(lastErr), Err: lastErr}
}

func (m *Manager) sendMediaResumableResult(
	ctx context.Context,
	w *channelWorker,
	sender MediaResultSender,
	msg bus.OutboundMediaMessage,
) MediaSendResult {
	originalIndex := make(map[string]int, len(msg.Parts))
	for i, part := range msg.Parts {
		originalIndex[part.PartID] = i
	}
	pending := append([]bus.MediaPart(nil), msg.Parts...)
	confirmedIDs := make([]string, 0, len(msg.Parts))
	confirmedParts := 0
	lastFailedPart := 0
	var lastErr error

	for attempt := 0; attempt <= maxRetries; attempt++ {
		attemptMsg := msg
		attemptMsg.Parts = pending
		res := sender.SendMediaResult(ctx, attemptMsg)

		if len(res.Parts) == 0 && (res.State == DeliveryConfirmed || (res.State == "" && res.Err == nil)) {
			confirmedParts += len(pending)
			confirmedIDs = append(confirmedIDs, res.MessageIDs...)
			pending = nil
			break
		}

		byID := make(map[string]MediaPartResult, len(res.Parts))
		for _, pr := range res.Parts {
			id := pr.PartID
			if id == "" && pr.Index >= 0 && pr.Index < len(pending) {
				id = pending[pr.Index].PartID
			}
			if id != "" {
				byID[id] = pr
			}
		}
		nextPending := make([]bus.MediaPart, 0, len(pending))
		failedState := DeliveryFailed
		failedErr := res.Err
		failureIndex := -1
		for _, part := range pending {
			pr, has := byID[part.PartID]
			if has && (pr.State == DeliveryConfirmed ||
				(pr.State == "" && res.State == DeliveryConfirmed)) {
				confirmedParts++
				confirmedIDs = append(confirmedIDs, pr.MessageIDs...)
				continue
			}
			if failureIndex == -1 {
				failureIndex = originalIndex[part.PartID]
				if has {
					if pr.State != "" {
						failedState = pr.State
					}
					if pr.Err != nil {
						failedErr = pr.Err
					}
				}
				if failedErr == nil {
					failedErr = fmt.Errorf("media part %s was not confirmed", part.PartID)
				}
				switch {
				case errors.Is(failedErr, ErrOutcomeUnknown),
					errors.Is(failedErr, context.Canceled),
					errors.Is(failedErr, context.DeadlineExceeded):
					failedState = DeliveryUnknown
				case errors.Is(failedErr, ErrSendFailed), errors.Is(failedErr, ErrNotRunning):
					failedState = DeliveryFailed
				case res.State == DeliveryUnknown:
					failedState = DeliveryUnknown
				}
			}
			nextPending = append(nextPending, part)
		}
		pending = nextPending
		if len(pending) == 0 {
			break
		}
		lastFailedPart = failureIndex
		lastErr = failedErr

		if failedState == DeliveryUnknown {
			state := DeliveryUnknown
			if confirmedParts > 0 {
				state = DeliveryPartial
			}
			return MediaSendResult{State: state, MessageIDs: confirmedIDs, FailedPart: lastFailedPart, Err: failedErr}
		}
		if errors.Is(failedErr, ErrSendFailed) || errors.Is(failedErr, ErrNotRunning) {
			state := DeliveryFailed
			if confirmedParts > 0 {
				state = DeliveryPartial
			}
			return MediaSendResult{State: state, MessageIDs: confirmedIDs, FailedPart: lastFailedPart, Err: failedErr}
		}
		if attempt == maxRetries {
			break
		}
		if errors.Is(failedErr, ErrRateLimit) {
			select {
			case <-time.After(rateLimitDelay):
				continue
			case <-ctx.Done():
				state := DeliveryUnknown
				if confirmedParts > 0 {
					state = DeliveryPartial
				}
				return MediaSendResult{State: state, MessageIDs: confirmedIDs, FailedPart: lastFailedPart, Err: failedErr}
			}
		}
		backoff := min(time.Duration(float64(baseBackoff)*math.Pow(2, float64(attempt))), maxBackoff)
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			state := DeliveryUnknown
			if confirmedParts > 0 {
				state = DeliveryPartial
			}
			return MediaSendResult{State: state, MessageIDs: confirmedIDs, FailedPart: lastFailedPart, Err: failedErr}
		}
	}
	if len(pending) == 0 {
		return MediaSendResult{State: DeliveryConfirmed, MessageIDs: confirmedIDs}
	}
	logger.ErrorCF("channels", "SendMedia failed", map[string]any{
		"channel": nameForMediaWorker(w),
		"chat_id": outboundMediaChatID(msg),
		"error":   lastErrText(lastErr),
		"retries": maxRetries,
	})
	state := DeliveryFailed
	if confirmedParts > 0 {
		state = DeliveryPartial
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("media delivery failed")
	}
	return MediaSendResult{State: state, MessageIDs: confirmedIDs, FailedPart: lastFailedPart, Err: lastErr}
}

func nameForMediaWorker(w *channelWorker) string {
	if w == nil || w.ch == nil {
		return ""
	}
	if base, ok := w.ch.(interface{ Name() string }); ok {
		return base.Name()
	}
	return ""
}

func lastErrText(err error) string {
	if err == nil {
		return "unknown error"
	}
	return err.Error()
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
				logger.WarnCF("channels", "Timed out waiting for retired channel worker drain on reload", map[string]any{
					"channel": r.name,
					"timeout": workerDrainTimeout.String(),
				})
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

// SendMessage sends an outbound message synchronously and returns an error
// unless the whole message was confirmed delivered.
func (m *Manager) SendMessage(ctx context.Context, msg bus.OutboundMessage) error {
	res := m.SendMessageResult(ctx, msg)
	if res.State == DeliveryConfirmed {
		return nil
	}
	return deliveryErrorFor(res.State, outboundMessageChannel(msg), res.Err, res.FailedPart)
}

// SendMessageResult sends an outbound message synchronously through the
// channel worker's rate limiter and retry logic and reports the confirmed
// terminal state, message IDs and partial failure position.
func (m *Manager) SendMessageResult(ctx context.Context, msg bus.OutboundMessage) DeliveryResult {
	msg = bus.NormalizeOutboundMessage(msg)
	channelName := outboundMessageChannel(msg)

	m.mu.RLock()
	_, exists := m.channels[channelName]
	w, wExists := m.workers[channelName]
	m.mu.RUnlock()

	if !exists {
		return DeliveryResult{State: DeliveryFailed, Err: fmt.Errorf("channel %s not found", channelName)}
	}
	if !wExists || w == nil {
		return DeliveryResult{State: DeliveryFailed, Err: fmt.Errorf("channel %s has no active worker", channelName)}
	}

	maxLen := 0
	if mlp, ok := w.ch.(MessageLengthProvider); ok {
		maxLen = mlp.MaxMessageLength()
	}
	chunks := splitOutboundMessageContent(msg, maxLen)
	if len(chunks) > 1 {
		confirmedIDs := make([]string, 0, len(chunks))
		confirmedParts := 0
		for i, chunk := range chunks {
			chunkMsg := msg
			chunkMsg.Content = chunk
			result := m.sendWithRetry(ctx, channelName, w, chunkMsg)
			if result.State == DeliveryConfirmed {
				confirmedParts++
				confirmedIDs = append(confirmedIDs, result.MessageIDs...)
				continue
			}
			state := result.State
			if confirmedParts > 0 {
				state = DeliveryPartial
			}
			return DeliveryResult{
				State: state, MessageIDs: confirmedIDs, FailedPart: i, Err: result.Err,
			}
		}
		return DeliveryResult{State: DeliveryConfirmed, MessageIDs: confirmedIDs}
	}
	if len(chunks) == 1 {
		msg.Content = chunks[0]
	}
	return m.sendWithRetry(ctx, channelName, w, msg)
}

// SendMedia sends outbound media synchronously and returns an error unless
// every part was confirmed delivered.
func (m *Manager) SendMedia(ctx context.Context, msg bus.OutboundMediaMessage) error {
	res := m.SendMediaResult(ctx, msg)
	if res.State == DeliveryConfirmed {
		return nil
	}
	if res.Err != nil {
		return res.Err
	}
	return fmt.Errorf("channel %s media delivery incomplete (%s)", outboundMediaChannel(msg), res.State)
}

// SendMediaResult reports the confirmed terminal state of a synchronous media
// send, including partial attachment progress.
func (m *Manager) SendMediaResult(ctx context.Context, msg bus.OutboundMediaMessage) MediaSendResult {
	msg = bus.NormalizeOutboundMediaMessage(msg)
	channelName := outboundMediaChannel(msg)

	m.mu.RLock()
	_, exists := m.channels[channelName]
	w, wExists := m.workers[channelName]
	m.mu.RUnlock()

	if !exists {
		return MediaSendResult{State: DeliveryFailed, Err: fmt.Errorf("channel %s not found", channelName)}
	}
	if !wExists || w == nil {
		return MediaSendResult{State: DeliveryFailed, Err: fmt.Errorf("channel %s has no active worker", channelName)}
	}
	return m.sendMediaWithRetryResult(ctx, channelName, w, msg)
}

func (m *Manager) SendToChannel(ctx context.Context, channelName, chatID, content string) error {
	m.mu.RLock()
	channel, exists := m.channels[channelName]
	w, wExists := m.workers[channelName]
	m.mu.RUnlock()

	if !exists {
		return fmt.Errorf("channel %s not found", channelName)
	}

	msg := bus.OutboundMessage{
		Context: bus.NewOutboundContext(channelName, chatID, ""),
		Content: content,
	}
	msg = bus.NormalizeOutboundMessage(msg)

	if wExists && w != nil {
		if w.enqueue(ctx, msg) {
			m.publishOutboundQueued(channelName, msg)
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return fmt.Errorf("channel %s worker closed", channelName)
	}

	// Fallback: direct send (should not happen)
	_, err := channel.Send(ctx, msg)
	return err
}
