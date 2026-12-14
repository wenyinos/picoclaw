package discord

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/sipeed/picoclaw/pkg/channels"
)

var (
	_ channels.StreamingCapable   = (*DiscordChannel)(nil)
	_ channels.CapabilityProvider = (*DiscordChannel)(nil)
)

const (
	discordStreamPlaceholder = "…"
	discordMaxMessageRunes   = 2000
)

// Capabilities implements channels.CapabilityProvider.
func (c *DiscordChannel) Capabilities() channels.CapabilitySet {
	return channels.CapabilitySet{
		channels.CapabilityStreaming:    true,
		channels.CapabilityMessageEdit:  true,
		channels.CapabilityTyping:       true,
		channels.CapabilityPlaceholder:  true,
		channels.CapabilityMedia:        true,
		channels.CapabilityFile:         true,
		channels.CapabilityImage:        true,
		channels.CapabilityVoice:        true,
		channels.CapabilityThread:       true,
		channels.CapabilityGroupHistory: true,
	}
}

// BeginStream implements channels.StreamingCapable. It sends a placeholder
// message and then edits it with throttled updates. If the placeholder cannot
// be sent, streaming is reported as unavailable so the caller can fall back to
// a normal reply.
func (c *DiscordChannel) BeginStream(ctx context.Context, chatID string) (channels.Streamer, error) {
	if c.config == nil || !c.config.Streaming.Enabled {
		return nil, fmt.Errorf("discord streaming disabled in config")
	}
	if c.session == nil {
		return nil, fmt.Errorf("discord session is not ready")
	}
	chatID = strings.TrimSpace(chatID)
	if chatID == "" {
		return nil, fmt.Errorf("channel ID is empty")
	}

	placeholder, err := c.session.ChannelMessageSend(
		chatID,
		discordStreamPlaceholder,
		discordgo.WithContext(ctx),
	)
	if err != nil {
		return nil, fmt.Errorf("discord streaming placeholder: %w", err)
	}
	if placeholder == nil || placeholder.ID == "" {
		return nil, fmt.Errorf("discord streaming placeholder returned no message ID")
	}

	streamCfg := c.config.Streaming.WithDefaults(1, 20)
	return &discordStreamer{
		session:   c.session,
		channelID: chatID,
		messageID: placeholder.ID,
		throttle:  time.Duration(streamCfg.ThrottleSeconds) * time.Second,
		minGrowth: streamCfg.MinGrowthChars,
		now:       time.Now,
	}, nil
}

type discordStreamer struct {
	session   *discordgo.Session
	channelID string
	messageID string

	throttle  time.Duration
	minGrowth int
	lastLen   int
	lastAt    time.Time
	now       func() time.Time

	failed bool
	// sendFallback is used when editing the placeholder is impossible. It is
	// injectable for tests; nil means send one or more plain messages.
	sendFallback func(context.Context, string, string) error

	mu sync.Mutex
}

// Update edits the placeholder with throttled partial output.
func (s *discordStreamer) Update(ctx context.Context, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.messageID == "" {
		return fmt.Errorf("discord stream not started")
	}
	if s.failed {
		return fmt.Errorf("discord streaming disabled after previous update failure")
	}
	if strings.TrimSpace(content) == "" {
		return nil
	}

	now := s.now()
	growth := len(content) - s.lastLen
	if s.lastLen > 0 && now.Sub(s.lastAt) < s.throttle && growth < s.minGrowth {
		return nil
	}

	display := truncateDiscordStreamContent(content)
	if _, err := s.session.ChannelMessageEdit(
		s.channelID,
		s.messageID,
		display,
		discordgo.WithContext(ctx),
	); err != nil {
		s.failed = true
		return fmt.Errorf("discord stream update: %w", err)
	}

	s.lastLen = len(content)
	s.lastAt = now
	return nil
}

// Finalize edits the placeholder with the final text. If that fails (or the
// content exceeds Discord's message limit), it deletes the placeholder and
// falls back to normal message delivery.
func (s *discordStreamer) Finalize(ctx context.Context, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.messageID == "" {
		return fmt.Errorf("discord stream not started")
	}
	if strings.TrimSpace(content) == "" {
		return nil
	}

	if !s.failed && len([]rune(content)) <= discordMaxMessageRunes {
		if _, err := s.session.ChannelMessageEdit(
			s.channelID,
			s.messageID,
			content,
			discordgo.WithContext(ctx),
		); err == nil {
			return nil
		}
		s.failed = true
	}

	// The placeholder cannot carry the final text. Remove it before sending the
	// fallback so the user does not see a stale streaming bubble.
	_ = s.session.ChannelMessageDelete(s.channelID, s.messageID, discordgo.WithContext(ctx))
	if err := s.sendFinalFallback(ctx, content); err != nil {
		return err
	}
	s.messageID = ""
	return nil
}

// Cancel removes the placeholder stream message.
func (s *discordStreamer) Cancel(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.messageID == "" {
		return
	}
	_ = s.session.ChannelMessageDelete(s.channelID, s.messageID, discordgo.WithContext(ctx))
	s.messageID = ""
}

func (s *discordStreamer) sendFinalFallback(ctx context.Context, content string) error {
	if s.sendFallback != nil {
		if err := s.sendFallback(ctx, s.channelID, content); err != nil {
			return fmt.Errorf("discord stream fallback: %w", err)
		}
		return nil
	}

	parts := channels.SplitMessage(content, discordMaxMessageRunes)
	if len(parts) == 0 {
		parts = []string{content}
	}
	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			continue
		}
		if _, err := s.session.ChannelMessageSend(s.channelID, part, discordgo.WithContext(ctx)); err != nil {
			return fmt.Errorf("discord stream fallback send: %w", err)
		}
	}
	return nil
}

func truncateDiscordStreamContent(content string) string {
	runes := []rune(content)
	if len(runes) <= discordMaxMessageRunes {
		return content
	}
	return string(runes[:discordMaxMessageRunes-1]) + "…"
}
