package channels

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	runtimeevents "github.com/sipeed/picoclaw/pkg/events"
	"github.com/sipeed/picoclaw/pkg/logger"
)

func outboundMediaChannel(msg bus.OutboundMediaMessage) string {
	return msg.Context.Channel
}

func outboundMediaChatID(msg bus.OutboundMediaMessage) string {
	return msg.ChatID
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
				return MediaSendResult{
					State:      state,
					MessageIDs: confirmedIDs,
					FailedPart: lastFailedPart,
					Err:        failedErr,
				}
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
