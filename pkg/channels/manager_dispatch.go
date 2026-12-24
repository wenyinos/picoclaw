package channels

import (
	"context"
	"math"

	"golang.org/x/time/rate"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/constants"
	"github.com/sipeed/picoclaw/pkg/logger"
)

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
			if _, sendErr := m.sendMediaWithRetry(ctx, name, w, msg); sendErr != nil {
				logger.WarnCF("channels", "Media message delivery failed", map[string]any{
					"channel": name,
					"error":   sendErr.Error(),
				})
			}
		case <-ctx.Done():
			return
		}
	}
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
