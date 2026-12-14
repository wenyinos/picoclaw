package slack

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/slack-go/slack"

	"github.com/sipeed/picoclaw/pkg/channels"
)

var (
	_ channels.MessageEditor      = (*SlackChannel)(nil)
	_ channels.StreamingCapable   = (*SlackChannel)(nil)
	_ channels.CapabilityProvider = (*SlackChannel)(nil)
)

const slackStreamPlaceholder = " "

// EditMessage implements channels.MessageEditor using Slack's chat.update.
func (c *SlackChannel) EditMessage(ctx context.Context, chatID string, messageID string, content string) error {
	channelID, _ := parseSlackChatID(chatID)
	if channelID == "" {
		return fmt.Errorf("invalid slack chat ID: %s", chatID)
	}
	if messageID == "" {
		return fmt.Errorf("slack message ID is empty")
	}
	_, _, _, err := c.api.UpdateMessageContext(ctx, channelID, messageID, slack.MsgOptionText(content, false))
	if err != nil {
		return fmt.Errorf("slack edit message: %w", err)
	}
	return nil
}

// Capabilities implements channels.CapabilityProvider.
func (c *SlackChannel) Capabilities() channels.CapabilitySet {
	return channels.CapabilitySet{
		channels.CapabilityStreaming:    true,
		channels.CapabilityMessageEdit:  true,
		channels.CapabilityMedia:        true,
		channels.CapabilityFile:         true,
		channels.CapabilityImage:        true,
		channels.CapabilityVoice:        true,
		channels.CapabilityGroupHistory: true,
		channels.CapabilityCommands:     true,
	}
}

// BeginStream implements channels.StreamingCapable.
//
// It prefers Slack's native streaming API (chat.startStream) and falls back to
// posting a normal message that is updated with chat.update when the workspace
// or API version does not support streaming messages.
func (c *SlackChannel) BeginStream(ctx context.Context, chatID string) (channels.Streamer, error) {
	if c.config == nil || !c.config.Streaming.Enabled {
		return nil, fmt.Errorf("slack streaming disabled in config")
	}

	_, channelID, threadTS := resolveSlackOutboundTarget(chatID, nil)
	if channelID == "" {
		return nil, fmt.Errorf("invalid slack chat ID: %s", chatID)
	}

	streamCfg := c.config.Streaming.WithDefaults(1, 20)
	streamer := &slackStreamer{
		api:       c.api,
		channelID: channelID,
		threadTS:  threadTS,
		throttle:  time.Duration(streamCfg.ThrottleSeconds) * time.Second,
		minGrowth: streamCfg.MinGrowthChars,
		now:       time.Now,
	}

	startOpts := []slack.MsgOption{slack.MsgOptionMarkdownText(slackStreamPlaceholder)}
	if threadTS != "" {
		startOpts = append(startOpts, slack.MsgOptionTS(threadTS))
	}
	if _, ts, err := c.api.StartStreamContext(ctx, channelID, startOpts...); err == nil && ts != "" {
		streamer.messageTS = ts
		streamer.streaming = true
		return streamer, nil
	}

	// Streaming API unavailable: post a placeholder and edit it with chat.update.
	postOpts := []slack.MsgOption{slack.MsgOptionText(slackStreamPlaceholder, false)}
	if threadTS != "" {
		postOpts = append(postOpts, slack.MsgOptionTS(threadTS))
	}
	_, ts, err := c.api.PostMessageContext(ctx, channelID, postOpts...)
	if err != nil {
		return nil, fmt.Errorf("slack streaming placeholder: %w", err)
	}
	streamer.messageTS = ts
	streamer.sentText = slackStreamPlaceholder
	return streamer, nil
}

type slackStreamer struct {
	api       *slack.Client
	channelID string
	threadTS  string
	messageTS string

	streaming bool
	sentText  string

	throttle  time.Duration
	minGrowth int
	lastAt    time.Time
	now       func() time.Time

	mu sync.Mutex
}

// Update sends throttled incremental content. Native streaming appends only the
// newly grown suffix; if appendStream is rejected it degrades to chat.update.
func (s *slackStreamer) Update(ctx context.Context, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.messageTS == "" {
		return fmt.Errorf("slack stream not started")
	}

	now := s.now()
	growth := len(content) - len(s.sentText)
	if !s.lastAt.IsZero() && now.Sub(s.lastAt) < s.throttle && growth < s.minGrowth {
		return nil
	}

	if s.streaming {
		delta, ok := slackStreamDelta(s.sentText, content)
		if !ok {
			// Content was rewritten rather than appended; fall back to full edits.
			s.streaming = false
		} else if delta != "" {
			if _, _, err := s.api.AppendStreamContext(
				ctx,
				s.channelID,
				s.messageTS,
				slack.MsgOptionMarkdownText(delta),
			); err != nil {
				s.streaming = false
			}
		}
	}

	if !s.streaming {
		if err := s.updateMessage(ctx, content); err != nil {
			return err
		}
	}

	s.sentText = content
	s.lastAt = now
	return nil
}

// Finalize flushes the remaining content and closes the stream. When streaming
// is unavailable or fails, it updates the placeholder with the final text.
func (s *slackStreamer) Finalize(ctx context.Context, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.messageTS == "" {
		return fmt.Errorf("slack stream not started")
	}

	if s.streaming {
		delta, ok := slackStreamDelta(s.sentText, content)
		if ok {
			if delta != "" {
				if _, _, err := s.api.AppendStreamContext(
					ctx,
					s.channelID,
					s.messageTS,
					slack.MsgOptionMarkdownText(delta),
				); err != nil {
					s.streaming = false
				} else {
					s.sentText = content
				}
			}
		} else {
			s.streaming = false
		}

		if s.streaming {
			if _, _, err := s.api.StopStreamContext(ctx, s.channelID, s.messageTS); err == nil {
				if s.sentText != content {
					if err := s.updateMessage(ctx, content); err != nil {
						return err
					}
				}
				s.sentText = content
				return nil
			}
			s.streaming = false
		}
	}

	if err := s.updateMessage(ctx, content); err != nil {
		return err
	}
	s.sentText = content
	return nil
}

// Cancel stops an in-flight stream without sending new content.
func (s *slackStreamer) Cancel(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.messageTS == "" || !s.streaming {
		return
	}
	_, _, _ = s.api.StopStreamContext(ctx, s.channelID, s.messageTS)
	s.streaming = false
}

func (s *slackStreamer) updateMessage(ctx context.Context, content string) error {
	_, _, _, err := s.api.UpdateMessageContext(
		ctx,
		s.channelID,
		s.messageTS,
		slack.MsgOptionText(content, false),
	)
	if err != nil {
		return fmt.Errorf("slack stream update: %w", err)
	}
	return nil
}

// slackStreamDelta returns the suffix that must be appended to previous in
// order to reach current. The second result is false when current is not an
// extension of previous (for example when the model rewrote its output).
func slackStreamDelta(previous, current string) (string, bool) {
	if current == previous {
		return "", true
	}
	if strings.HasPrefix(current, previous) {
		return current[len(previous):], true
	}
	return "", false
}
