package channels

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	runtimeevents "github.com/sipeed/picoclaw/pkg/events"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/utils"
)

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

	// 5. Try editing placeholder.
	// Approval prompts leave the placeholder untouched so the final reply can edit it.
	if !outboundMessageIsApproval(msg) {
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
	}

	return nil, false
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
