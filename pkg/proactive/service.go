package proactive

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/sipeed/picoclaw/pkg/bus"
)

// Delivery result codes exposed to callers and HTTP clients.
const (
	CodeUnknownBot         = "unknown-bot"
	CodeUnknownTarget      = "unknown-target"
	CodeTargetNotConnected = "target-not-connected"
	CodeDeliveryFailed     = "delivery-failed"
	CodeInvalidRequest     = "invalid-request"
	CodeNotEnabled         = "not-enabled"
)

// Delivery outcomes carried by DeliveryReceipt.Outcome.
const (
	OutcomeSent    = "sent"
	OutcomePartial = "partial"
	OutcomeUnknown = "unknown"
	OutcomeFailed  = "failed"
)

var (
	// ErrTargetNotConnected marks a channel that is configured but not running
	// or has no active worker. Host adapters should wrap manager errors with it.
	ErrTargetNotConnected = errors.New("proactive: target not connected")
	// ErrOutcomeUnknown marks a send whose delivery could not be confirmed. A
	// send adapter may return it so the caller receives OutcomeUnknown without
	// treating the request as a hard failure.
	ErrOutcomeUnknown = errors.New("proactive: delivery outcome unknown")
	// ErrInvalidRequest marks malformed send input (empty text, bad format).
	ErrInvalidRequest = errors.New("proactive: invalid request")
)

// SendFunc delivers a text message through the host's channel manager.
type SendFunc func(ctx context.Context, msg bus.OutboundMessage) error

// SendMediaFunc delivers media through the host's channel manager.
type SendMediaFunc func(ctx context.Context, msg bus.OutboundMediaMessage) error

// SendReceiptFunc is an optional richer send adapter. It can report a platform
// message ID and can return OutcomeUnknown when the platform acknowledged the
// request ambiguously. When set, it replaces SendFunc for text delivery.
type SendReceiptFunc func(ctx context.Context, msg bus.OutboundMessage) (DeliveryReceipt, error)

// DeliveryReceipt describes the result of one delivery attempt.
type DeliveryReceipt struct {
	BotID     string `json:"bot_id,omitempty"`
	TargetID  string `json:"target_id,omitempty"`
	Outcome   string `json:"outcome"`
	MessageID string `json:"message_id,omitempty"`
}

// DeliveryError carries a stable machine-readable code.
type DeliveryError struct {
	Code string
	Err  error
}

func (e *DeliveryError) Error() string {
	if e.Err == nil {
		return "proactive: " + e.Code
	}
	return "proactive: " + e.Code + ": " + e.Err.Error()
}

func (e *DeliveryError) Unwrap() error { return e.Err }

// ErrorCode returns the DeliveryError code, or "" when err is not one.
func ErrorCode(err error) string {
	var de *DeliveryError
	if errors.As(err, &de) {
		return de.Code
	}
	return ""
}

// IsCode reports whether err carries the given delivery code.
func IsCode(err error, code string) bool {
	return ErrorCode(err) == code
}

func deliveryError(code string, err error) *DeliveryError {
	return &DeliveryError{Code: code, Err: err}
}

// Service resolves botId+targetId pairs and sends through injected adapters.
type Service struct {
	registry *Registry
	enabled  atomic.Bool

	mu        sync.RWMutex
	send      SendFunc
	sendMedia SendMediaFunc
	receipt   SendReceiptFunc
	bots      map[string]SendFunc
	botMedia  map[string]SendMediaFunc
	botMode   bool // true when RegisterBot has been used
}

// NewService creates a service with default adapters. text and media may be
// nil; Send then reports target-not-connected rather than panicking. A bot is
// considered known when the registry contains at least one target for it.
func NewService(registry *Registry, text SendFunc, media SendMediaFunc) *Service {
	s := &Service{
		registry:  registry,
		send:      text,
		sendMedia: media,
		bots:      make(map[string]SendFunc),
		botMedia:  make(map[string]SendMediaFunc),
	}
	s.enabled.Store(true)
	return s
}

// SetEnabled atomically enables or disables outbound delivery. A disabled
// service rejects both Send and SendMedia with CodeNotEnabled.
func (s *Service) SetEnabled(enabled bool) {
	if s != nil {
		s.enabled.Store(enabled)
	}
}

func (s *Service) Enabled() bool {
	return s != nil && s.enabled.Load()
}

// Registry returns the underlying registry.
func (s *Service) Registry() *Registry { return s.registry }

// RegisterBot adds an explicit bot and optional per-bot adapters. Once any bot
// is registered, sending through an unregistered bot returns unknown-bot even
// if the registry happens to contain targets for it.
func (s *Service) RegisterBot(botID string, text SendFunc, media SendMediaFunc) {
	botID = strings.TrimSpace(botID)
	if botID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bots[botID] = text
	s.botMedia[botID] = media
	s.botMode = true
}

// SetSendReceiptFunc installs an optional receipt-returning send adapter.
func (s *Service) SetSendReceiptFunc(fn SendReceiptFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.receipt = fn
}

// Send delivers text to one target. format may be "plain" (default) or
// "markdown"; Markdown is downgraded to plain text on channels that do not
// render it.
func (s *Service) Send(ctx context.Context, botID, targetID, text, format string) (DeliveryReceipt, error) {
	botID = strings.TrimSpace(botID)
	targetID = strings.TrimSpace(targetID)
	receipt := DeliveryReceipt{BotID: botID, TargetID: targetID, Outcome: OutcomeFailed}

	if !s.Enabled() {
		return receipt, deliveryError(CodeNotEnabled, errors.New("proactive delivery is disabled"))
	}
	if botID == "" {
		return receipt, deliveryError(CodeUnknownBot, errors.New("bot_id is required"))
	}
	if targetID == "" {
		return receipt, deliveryError(CodeUnknownTarget, errors.New("target_id is required"))
	}
	if s.registry == nil {
		return receipt, deliveryError(CodeDeliveryFailed, errors.New("registry unavailable"))
	}
	if strings.TrimSpace(text) == "" {
		return receipt, deliveryError(CodeInvalidRequest, errors.New("text is required"))
	}

	target, ok := s.registry.Get(botID, targetID)
	if !ok {
		if s.botKnown(botID) {
			return receipt, deliveryError(CodeUnknownTarget, fmt.Errorf("%s/%s", botID, targetID))
		}
		return receipt, deliveryError(CodeUnknownBot, fmt.Errorf("%s", botID))
	}

	sender, botOK := s.senderFor(botID)
	if !botOK {
		return receipt, deliveryError(CodeUnknownBot, fmt.Errorf("%s", botID))
	}
	receiptFn := s.receiptFunc()
	if sender == nil && receiptFn == nil {
		return receipt, deliveryError(CodeTargetNotConnected, errors.New("no send adapter for bot"))
	}

	content, err := renderContent(text, format, target.Channel)
	if err != nil {
		return receipt, deliveryError(CodeInvalidRequest, err)
	}

	msg := buildOutboundMessage(target, content)

	if receiptFn != nil {
		got, sendErr := receiptFn(ctx, msg)
		if sendErr != nil {
			return s.failureFromSend(receipt, sendErr)
		}
		got.BotID = botID
		got.TargetID = targetID
		switch got.Outcome {
		case "":
			got.Outcome = OutcomeSent
			return got, nil
		case OutcomeSent, OutcomePartial, OutcomeUnknown:
			return got, nil
		case OutcomeFailed:
			return got, deliveryError(CodeDeliveryFailed, errors.New("delivery failed"))
		default:
			return got, deliveryError(CodeDeliveryFailed, fmt.Errorf("unexpected delivery outcome %q", got.Outcome))
		}
	}

	if err := sender(ctx, msg); err != nil {
		return s.failureFromSend(receipt, err)
	}
	receipt.Outcome = OutcomeSent
	return receipt, nil
}

// SendMedia delivers media parts to one target using the injected media
// adapter. The same delivery codes as Send are used.
func (s *Service) SendMedia(
	ctx context.Context,
	botID, targetID string,
	parts []bus.MediaPart,
) (DeliveryReceipt, error) {
	botID = strings.TrimSpace(botID)
	targetID = strings.TrimSpace(targetID)
	receipt := DeliveryReceipt{BotID: botID, TargetID: targetID, Outcome: OutcomeFailed}

	if !s.Enabled() {
		return receipt, deliveryError(CodeNotEnabled, errors.New("proactive delivery is disabled"))
	}
	if botID == "" {
		return receipt, deliveryError(CodeUnknownBot, errors.New("bot_id is required"))
	}
	if targetID == "" {
		return receipt, deliveryError(CodeUnknownTarget, errors.New("target_id is required"))
	}
	if s.registry == nil {
		return receipt, deliveryError(CodeDeliveryFailed, errors.New("registry unavailable"))
	}
	if len(parts) == 0 {
		return receipt, deliveryError(CodeInvalidRequest, errors.New("media parts are required"))
	}

	target, ok := s.registry.Get(botID, targetID)
	if !ok {
		if s.botKnown(botID) {
			return receipt, deliveryError(CodeUnknownTarget, fmt.Errorf("%s/%s", botID, targetID))
		}
		return receipt, deliveryError(CodeUnknownBot, fmt.Errorf("%s", botID))
	}

	sender, botOK := s.mediaSenderFor(botID)
	if !botOK {
		return receipt, deliveryError(CodeUnknownBot, fmt.Errorf("%s", botID))
	}
	if sender == nil {
		return receipt, deliveryError(CodeTargetNotConnected, errors.New("no media send adapter for bot"))
	}

	msg := buildOutboundMediaMessage(target, parts)
	if err := sender(ctx, msg); err != nil {
		if errors.Is(err, ErrOutcomeUnknown) {
			receipt.Outcome = OutcomeUnknown
			return receipt, nil
		}
		return receipt, s.classifySendError(err)
	}
	receipt.Outcome = OutcomeSent
	return receipt, nil
}

func (s *Service) failureFromSend(receipt DeliveryReceipt, err error) (DeliveryReceipt, error) {
	if errors.Is(err, ErrOutcomeUnknown) {
		receipt.Outcome = OutcomeUnknown
		return receipt, nil
	}
	return receipt, s.classifySendError(err)
}

func (s *Service) classifySendError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrTargetNotConnected) {
		return deliveryError(CodeTargetNotConnected, err)
	}

	// channels.Manager reports unknown/unstarted channels with these messages.
	// Keep the classification local so this package does not import channels.
	lower := strings.ToLower(err.Error())
	if (strings.Contains(lower, "not found") && strings.Contains(lower, "channel ")) ||
		strings.Contains(lower, "no active worker") {
		return deliveryError(CodeTargetNotConnected, err)
	}
	return deliveryError(CodeDeliveryFailed, err)
}

func (s *Service) receiptFunc() SendReceiptFunc {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.receipt
}

func (s *Service) botKnown(botID string) bool {
	s.mu.RLock()
	explicit := s.botMode
	_, registered := s.bots[botID]
	s.mu.RUnlock()

	if explicit {
		return registered
	}
	if s.registry == nil {
		return false
	}
	return s.registry.HasBot(botID)
}

func (s *Service) senderFor(botID string) (SendFunc, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.botMode {
		fn, ok := s.bots[botID]
		return fn, ok
	}
	return s.send, true
}

func (s *Service) mediaSenderFor(botID string) (SendMediaFunc, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.botMode {
		fn, ok := s.botMedia[botID]
		return fn, ok
	}
	return s.sendMedia, true
}

func buildOutboundMessage(target Target, content string) bus.OutboundMessage {
	ctx := bus.NewOutboundContext(target.Channel, target.ChatID, "")
	ctx.ChatType = target.ChatType
	ctx.TopicID = target.ThreadID
	msg := bus.OutboundMessage{
		Channel: target.Channel,
		ChatID:  target.ChatID,
		Context: ctx,
		Content: content,
	}
	return bus.NormalizeOutboundMessage(msg)
}

func buildOutboundMediaMessage(target Target, parts []bus.MediaPart) bus.OutboundMediaMessage {
	ctx := bus.NewOutboundContext(target.Channel, target.ChatID, "")
	ctx.ChatType = target.ChatType
	ctx.TopicID = target.ThreadID
	msg := bus.OutboundMediaMessage{
		Channel: target.Channel,
		ChatID:  target.ChatID,
		Context: ctx,
		Parts:   append([]bus.MediaPart(nil), parts...),
	}
	return bus.NormalizeOutboundMediaMessage(msg)
}
