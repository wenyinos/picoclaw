//go:build amd64 || arm64 || riscv64 || mips64 || ppc64

package feishu

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"

	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	streamInitialText            = "Thinking…"
	defaultStreamThrottleSeconds = 1
	defaultStreamMinGrowthChars  = 20
)

// BeginStream implements channels.StreamingCapable.
//
// It creates an interactive card in the target chat and returns a Streamer
// that patches the card with incremental model output. The card path can be
// disabled with step_push_mode=messages, in which case an error is returned so
// the Manager falls back to the regular placeholder flow.
func (c *FeishuChannel) BeginStream(ctx context.Context, chatID string) (channels.Streamer, error) {
	if c == nil || c.config == nil {
		return nil, fmt.Errorf("feishu streaming unavailable: missing config")
	}
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}
	if !c.config.Streaming.Enabled {
		return nil, fmt.Errorf("feishu streaming disabled in config")
	}
	if isMessagesOnlyPushMode(c.config.StepPushMode) {
		return nil, fmt.Errorf("feishu streaming disabled: step_push_mode=messages")
	}

	chatID = strings.TrimSpace(chatID)
	if chatID == "" {
		return nil, fmt.Errorf("feishu streaming unavailable: empty chat id")
	}

	if isLivePushMode(c.config.StepPushMode) {
		handle, cotErr := c.createCot(ctx, chatID)
		if cotErr == nil {
			return newLiveCotStreamer(c, chatID, handle, streamingSettings{
				ThrottleSeconds: c.config.Streaming.ThrottleSeconds,
				MinGrowthChars:  c.config.Streaming.MinGrowthChars,
			}), nil
		}
		logger.WarnCF("feishu", "Live COT create failed; falling back to streaming card", map[string]any{
			"chat_id": chatID,
			"error":   cotErr.Error(),
		})
	}

	cardContent, err := buildMarkdownCard(streamInitialText)
	if err != nil {
		return nil, fmt.Errorf("feishu streaming unavailable: %w", err)
	}
	messageID, err := c.sendCard(ctx, chatID, cardContent)
	if err != nil {
		return nil, fmt.Errorf("feishu streaming card create failed: %w", err)
	}
	if strings.TrimSpace(messageID) == "" {
		return nil, fmt.Errorf("feishu streaming card create returned empty message id")
	}

	return newFeishuStreamer(c, chatID, messageID, c.config.Streaming), nil
}

func isMessagesOnlyPushMode(mode string) bool {
	return strings.EqualFold(strings.TrimSpace(mode), "messages")
}

type feishuStreamer struct {
	channel   *FeishuChannel
	chatID    string
	messageID string

	throttle  time.Duration
	minGrowth int
	now       func() time.Time

	mu         sync.Mutex
	lastSent   string
	lastSentAt time.Time
	cardBroken bool
	finished   bool
}

func newFeishuStreamer(
	channel *FeishuChannel,
	chatID, messageID string,
	cfg config.StreamingConfig,
) *feishuStreamer {
	throttleSeconds := cfg.ThrottleSeconds
	if throttleSeconds <= 0 {
		throttleSeconds = defaultStreamThrottleSeconds
	}
	minGrowth := cfg.MinGrowthChars
	if minGrowth <= 0 {
		minGrowth = defaultStreamMinGrowthChars
	}
	return &feishuStreamer{
		channel:   channel,
		chatID:    chatID,
		messageID: messageID,
		throttle:  time.Duration(throttleSeconds) * time.Second,
		minGrowth: minGrowth,
		now:       time.Now,
	}
}

// Update patches the streaming card with the accumulated content.
//
// Throttling is intentionally soft: the first update is sent immediately, then
// updates are skipped until either the throttle interval elapses or the content
// grows by MinGrowthChars. A card API failure never aborts the reply; the
// streamer switches to text fallback and Finalize delivers the final content.
func (s *feishuStreamer) Update(ctx context.Context, content string) error {
	if s == nil || s.channel == nil {
		return nil
	}
	if strings.TrimSpace(content) == "" {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.finished || s.cardBroken {
		return nil
	}
	if content == s.lastSent {
		return nil
	}

	now := s.now()
	if s.lastSent != "" {
		growth := utf8.RuneCountInString(content) - utf8.RuneCountInString(s.lastSent)
		if growth < s.minGrowth && now.Sub(s.lastSentAt) < s.throttle {
			return nil
		}
	}

	cardContent, err := buildMarkdownCard(content)
	if err != nil {
		logger.WarnCF("feishu", "Streaming card build failed", map[string]any{
			"chat_id": s.chatID,
			"error":   err.Error(),
		})
		s.cardBroken = true
		return nil
	}
	if err := s.channel.patchCardContent(ctx, s.messageID, cardContent); err != nil {
		logger.WarnCF("feishu", "Streaming card update failed; falling back to text on finalize", map[string]any{
			"chat_id":    s.chatID,
			"message_id": s.messageID,
			"error":      err.Error(),
		})
		s.cardBroken = true
		return nil
	}

	s.lastSent = content
	s.lastSentAt = now
	return nil
}

// Finalize writes the authoritative final content. If the card can no longer
// be updated, the placeholder card is removed and the final response is sent
// as plain text so the user still receives the answer.
func (s *feishuStreamer) Finalize(ctx context.Context, content string) error {
	if s == nil || s.channel == nil {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.finished {
		return nil
	}
	s.finished = true

	final := content
	if strings.TrimSpace(final) == "" {
		final = s.lastSent
	}
	if strings.TrimSpace(final) == "" {
		s.deletePlaceholder(ctx)
		return nil
	}

	if !s.cardBroken && final == s.lastSent {
		// The card already shows the final content.
		return nil
	}

	if !s.cardBroken {
		cardContent, err := buildMarkdownCard(final)
		if err == nil {
			if patchErr := s.channel.patchCardContent(ctx, s.messageID, cardContent); patchErr == nil {
				s.lastSent = final
				return nil
			} else {
				logger.WarnCF("feishu", "Streaming final card update failed; falling back to text", map[string]any{
					"chat_id":    s.chatID,
					"message_id": s.messageID,
					"error":      patchErr.Error(),
				})
			}
		} else {
			logger.WarnCF("feishu", "Streaming final card build failed; falling back to text", map[string]any{
				"chat_id": s.chatID,
				"error":   err.Error(),
			})
		}
		s.cardBroken = true
	}

	s.deletePlaceholder(ctx)
	if _, err := s.channel.sendText(ctx, s.chatID, final); err != nil {
		return fmt.Errorf("feishu streaming finalize: %w", err)
	}
	return nil
}

// Cancel removes the streaming card placeholder if the turn is abandoned.
func (s *feishuStreamer) Cancel(ctx context.Context) {
	if s == nil || s.channel == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.finished {
		return
	}
	s.finished = true
	s.deletePlaceholder(ctx)
}

func (s *feishuStreamer) deletePlaceholder(ctx context.Context) {
	if strings.TrimSpace(s.messageID) == "" {
		return
	}
	if err := s.channel.DeleteMessage(ctx, s.chatID, s.messageID); err != nil {
		logger.DebugCF("feishu", "Failed to delete streaming placeholder card", map[string]any{
			"chat_id":    s.chatID,
			"message_id": s.messageID,
			"error":      err.Error(),
		})
	}
}

// patchCardContent updates an existing interactive card via the message patch
// API (PATCH /open-apis/im/v1/messages/{message_id}).
func (c *FeishuChannel) patchCardContent(ctx context.Context, messageID, cardContent string) error {
	req := larkim.NewPatchMessageReqBuilder().
		MessageId(messageID).
		Body(larkim.NewPatchMessageReqBodyBuilder().Content(cardContent).Build()).
		Build()

	resp, err := c.client.Im.V1.Message.Patch(ctx, req)
	if err != nil {
		return fmt.Errorf("feishu patch card: %w", err)
	}
	if !resp.Success() {
		c.invalidateTokenOnAuthError(resp.Code)
		return fmt.Errorf("feishu patch card api error (code=%d msg=%s)", resp.Code, resp.Msg)
	}
	return nil
}
