package dingtalk

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	dingTalkCardTitle          = "PicoClaw"
	dingTalkDefaultThrottle    = 500 * time.Millisecond
	dingTalkDefaultMinGrowth   = 20
	dingTalkStreamFallbackNote = "dingtalk streaming: falling back to webhook reply"
)

// cardStreamingEnabled reports whether the AI Card streaming path is fully
// configured. Without a template ID the channel keeps the original webhook
// markdown/plain-text behaviour.
func (c *DingTalkChannel) cardStreamingEnabled() bool {
	if c == nil || c.config == nil {
		return false
	}
	return strings.TrimSpace(c.config.CardTemplateID) != "" && strings.TrimSpace(c.config.RobotCode) != ""
}

func (c *DingTalkChannel) streamingSettings() (time.Duration, int) {
	throttle := dingTalkDefaultThrottle
	minGrowth := dingTalkDefaultMinGrowth
	if c != nil && c.config != nil {
		if seconds := c.config.Streaming.ThrottleSeconds; seconds > 0 {
			throttle = time.Duration(seconds) * time.Second
		}
		if c.config.Streaming.MinGrowthChars > 0 {
			minGrowth = c.config.Streaming.MinGrowthChars
		}
	}
	return throttle, minGrowth
}

// BeginStream creates an AI Card and returns a streamer that updates it.
// Any failure is reported so the manager can fall back to normal Send.
func (c *DingTalkChannel) BeginStream(ctx context.Context, chatID string) (channels.Streamer, error) {
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}
	if !c.cardStreamingEnabled() {
		return nil, fmt.Errorf("dingtalk streaming disabled: card_template_id and robot_code are required")
	}
	if strings.TrimSpace(chatID) == "" {
		return nil, fmt.Errorf("dingtalk streaming: chat id is required")
	}

	cardID, err := c.api.createCard(ctx, cardCreateRequest{
		CardTemplateID:     c.config.CardTemplateID,
		OutTrackID:         randomID(),
		RobotCode:          c.config.RobotCode,
		OpenConversationID: chatID,
		CardData: cardParamMap{CardParamMap: map[string]string{
			"title":   dingTalkCardTitle,
			"content": "",
		}},
	})
	if err != nil {
		return nil, fmt.Errorf("dingtalk streaming unavailable: %w", err)
	}

	throttle, minGrowth := c.streamingSettings()
	now := c.now
	if now == nil {
		now = time.Now
	}
	return &cardStreamer{
		channel:   c,
		chatID:    chatID,
		cardID:    cardID,
		throttle:  throttle,
		minGrowth: minGrowth,
		now:       now,
	}, nil
}

type cardStreamer struct {
	channel   *DingTalkChannel
	chatID    string
	cardID    string
	throttle  time.Duration
	minGrowth int
	now       func() time.Time

	mu          sync.Mutex
	closed      bool
	degraded    bool
	lastSentAt  time.Time
	lastContent string
}

func (s *cardStreamer) Update(ctx context.Context, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if content == s.lastContent {
		return nil
	}

	if !s.lastSentAt.IsZero() {
		if s.now().Sub(s.lastSentAt) < s.throttle {
			return nil
		}
		if utf8.RuneCountInString(content)-utf8.RuneCountInString(s.lastContent) < s.minGrowth {
			return nil
		}
	}

	if err := s.channel.api.updateCard(ctx, s.cardID, dingTalkCardTitle, content); err != nil {
		// A broken card must not interrupt the reply; remember the failure so
		// Finalize delivers the complete answer through the normal path.
		s.degraded = true
		logger.WarnCF("dingtalk", dingTalkStreamFallbackNote, map[string]any{
			"chat_id": s.chatID,
			"card_id": s.cardID,
			"error":   err.Error(),
		})
		return nil
	}

	s.lastContent = content
	s.lastSentAt = s.now()
	return nil
}

func (s *cardStreamer) Finalize(ctx context.Context, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil
	}
	s.closed = true

	if !s.degraded {
		if err := s.channel.api.updateCard(ctx, s.cardID, dingTalkCardTitle, content); err == nil {
			return nil
		} else {
			s.degraded = true
			logger.WarnCF("dingtalk", dingTalkStreamFallbackNote, map[string]any{
				"chat_id": s.chatID,
				"card_id": s.cardID,
				"error":   err.Error(),
			})
		}
	}

	// Card path failed: deliver the final answer as ordinary markdown/text.
	if _, err := s.channel.Send(ctx, bus.OutboundMessage{
		Channel: "dingtalk",
		ChatID:  s.chatID,
		Content: content,
	}); err != nil {
		return fmt.Errorf("dingtalk streaming fallback: %w", err)
	}
	return nil
}

func (s *cardStreamer) Cancel(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return
	}
	s.closed = true

	// Best effort: finish the card at its last known content so it does not
	// stay in a generating state. Errors are intentionally ignored on cancel.
	if s.lastContent != "" {
		if err := s.channel.api.updateCard(ctx, s.cardID, dingTalkCardTitle, s.lastContent); err != nil {
			logger.DebugCF("dingtalk", "dingtalk streaming: cancel could not finalize card", map[string]any{
				"chat_id": s.chatID,
				"card_id": s.cardID,
				"error":   err.Error(),
			})
		}
	}
}
