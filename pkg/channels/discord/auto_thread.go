package discord

import (
	"context"
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"

	"github.com/sipeed/picoclaw/pkg/logger"
)

// discordChannelTypeIsThread reports whether the channel is a thread type.
func discordChannelTypeIsThread(channelType discordgo.ChannelType) bool {
	switch channelType {
	case discordgo.ChannelTypeGuildPublicThread,
		discordgo.ChannelTypeGuildPrivateThread,
		discordgo.ChannelTypeGuildNewsThread:
		return true
	default:
		return false
	}
}

// discordChannelTypeSupportsAutoThread reports whether AutoThread may start a
// thread from a message in this channel type.
func discordChannelTypeSupportsAutoThread(channelType discordgo.ChannelType) bool {
	switch channelType {
	case discordgo.ChannelTypeGuildText, discordgo.ChannelTypeGuildNews:
		return true
	default:
		return false
	}
}

// autoThreadName derives a Discord thread name from the triggering message.
func autoThreadName(content string) string {
	name := strings.Join(strings.Fields(strings.TrimSpace(content)), " ")
	if name == "" {
		name = "PicoClaw"
	}
	runes := []rune(name)
	if len(runes) > 80 {
		runes = runes[:80]
	}
	return string(runes)
}

// resolveAutoThread returns the chat ID that replies should use. When AutoThread
// is enabled and the message is the first mention in a guild text/announcement
// channel, a public (or announcement) thread is created from that message.
// Messages delivered inside a thread we created are treated as mentioned so the
// user does not have to repeat the @mention.
func (c *DiscordChannel) resolveAutoThread(
	ctx context.Context,
	m *discordgo.MessageCreate,
	mentioned bool,
) (chatID string, isAutoThread bool, isMentioned bool) {
	if c == nil || m == nil {
		return "", false, mentioned
	}
	if c.config == nil || !c.config.AutoThread || m.GuildID == "" {
		return m.ChannelID, false, mentioned
	}

	c.threadMu.Lock()
	if _, ok := c.autoThreads[m.ChannelID]; ok {
		c.threadMu.Unlock()
		return m.ChannelID, true, true
	}
	c.threadMu.Unlock()

	channelType, ok := c.discordChannelType(ctx, m.ChannelID)
	if !ok {
		return m.ChannelID, false, mentioned
	}
	if discordChannelTypeIsThread(channelType) {
		return m.ChannelID, false, mentioned
	}
	if !mentioned || !discordChannelTypeSupportsAutoThread(channelType) {
		return m.ChannelID, false, mentioned
	}

	startKey := m.ChannelID + ":" + m.ID
	c.threadMu.Lock()
	if c.autoThreadStarts == nil {
		c.autoThreadStarts = make(map[string]string)
	}
	if existing, attempted := c.autoThreadStarts[startKey]; attempted {
		c.threadMu.Unlock()
		if existing != "" {
			return existing, true, true
		}
		// Creation was already attempted with an unknown outcome. Do not risk a
		// duplicate thread for the same message.
		return m.ChannelID, false, mentioned
	}
	c.autoThreadStarts[startKey] = ""
	c.threadMu.Unlock()

	announcement := channelType == discordgo.ChannelTypeGuildNews
	threadID, err := c.createAutoThread(ctx, m.ChannelID, m.ID, autoThreadName(m.Content), announcement)
	if err != nil {
		logger.WarnCF("discord", "Auto-thread creation failed; not retrying for this message", map[string]any{
			"channel_id": m.ChannelID,
			"message_id": m.ID,
			"error":      err.Error(),
		})
		return m.ChannelID, false, mentioned
	}

	c.threadMu.Lock()
	if c.autoThreads == nil {
		c.autoThreads = make(map[string]string)
	}
	c.autoThreads[threadID] = m.ID
	c.autoThreadStarts[startKey] = threadID
	c.threadMu.Unlock()

	logger.DebugCF("discord", "Created auto-thread", map[string]any{
		"channel_id": m.ChannelID,
		"message_id": m.ID,
		"thread_id":  threadID,
	})
	return threadID, true, true
}

func (c *DiscordChannel) createAutoThread(
	ctx context.Context,
	channelID, messageID, name string,
	announcement bool,
) (string, error) {
	if c.createThreadFn != nil {
		return c.createThreadFn(ctx, channelID, messageID, name, announcement)
	}
	return c.createDiscordThread(ctx, channelID, messageID, name, announcement)
}

func (c *DiscordChannel) createDiscordThread(
	ctx context.Context,
	channelID, messageID, name string,
	announcement bool,
) (string, error) {
	if c.session == nil {
		return "", fmt.Errorf("discord session is not ready")
	}
	threadType := discordgo.ChannelTypeGuildPublicThread
	if announcement {
		threadType = discordgo.ChannelTypeGuildNewsThread
	}
	thread, err := c.session.MessageThreadStartComplex(channelID, messageID, &discordgo.ThreadStart{
		Name:                name,
		Type:                threadType,
		AutoArchiveDuration: 1440,
	}, discordgo.WithContext(ctx))
	if err != nil {
		return "", err
	}
	if thread == nil || thread.ID == "" {
		return "", fmt.Errorf("discord returned an empty thread")
	}
	return thread.ID, nil
}

// discordChannelType resolves a channel type from the gateway state first and
// falls back to a REST lookup when the channel is not cached.
func (c *DiscordChannel) discordChannelType(ctx context.Context, channelID string) (discordgo.ChannelType, bool) {
	if c.session == nil {
		return 0, false
	}
	if c.session.State != nil {
		if channel, err := c.session.State.Channel(channelID); err == nil && channel != nil {
			return channel.Type, true
		}
	}
	channel, err := c.session.Channel(channelID, discordgo.WithContext(ctx))
	if err != nil || channel == nil {
		return 0, false
	}
	return channel.Type, true
}
