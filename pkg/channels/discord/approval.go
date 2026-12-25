package discord

import (
	"context"
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const approvalCustomIDPrefix = "approval:"

// SendApproval sends an Approve/Reject prompt. The custom IDs carry the
// approval ID so the interaction handler can resolve it out-of-band.
func (c *DiscordChannel) SendApproval(
	ctx context.Context,
	chatID, requesterID, approvalID, tool, summary string,
) (string, error) {
	if !c.IsRunning() || c.session == nil {
		return "", channels.ErrNotRunning
	}
	channelID := strings.TrimSpace(chatID)
	if channelID == "" {
		return "", fmt.Errorf("discord: empty chat id")
	}
	requesterID = strings.TrimSpace(requesterID)
	if requesterID == "" {
		return "", fmt.Errorf("discord: approval requester is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	msg, err := c.session.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
		Content: formatApprovalContent(tool, summary),
		Components: []discordgo.MessageComponent{
			&discordgo.ActionsRow{Components: []discordgo.MessageComponent{
				&discordgo.Button{
					Label:    "Approve",
					Style:    discordgo.SuccessButton,
					CustomID: approvalCustomIDPrefix + approvalID + ":approve",
				},
				&discordgo.Button{
					Label:    "Reject",
					Style:    discordgo.DangerButton,
					CustomID: approvalCustomIDPrefix + approvalID + ":reject",
				},
			}},
		},
	}, discordgo.WithContext(ctx))
	if err != nil {
		return "", fmt.Errorf("discord: send approval: %w", err)
	}
	c.approvals.Store(approvalID, requesterID, 0)
	return msg.ID, nil
}

// ClearApproval removes any tracked requester entry for the given approval ID.
func (c *DiscordChannel) ClearApproval(approvalID string) {
	c.approvals.Delete(approvalID)
}

func formatApprovalContent(tool, summary string) string {
	header := fmt.Sprintf("Approval required for tool **%s**.", tool)
	footer := "Only the requester can decide. This prompt expires automatically."
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return truncateRunes(header+"\n"+footer, discordMaxMessageRunes)
	}
	prefix := header + "\n"
	suffix := "\n" + footer
	budget := discordMaxMessageRunes - len([]rune(prefix)) - len([]rune(suffix))
	if budget <= 0 {
		return truncateRunes(header+"\n"+footer, discordMaxMessageRunes)
	}
	return prefix + truncateRunes(summary, budget) + suffix
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	if maxRunes == 1 {
		return "…"
	}
	return string(runes[:maxRunes-1]) + "…"
}

func (c *DiscordChannel) handleApprovalInteraction(
	s *discordgo.Session,
	i *discordgo.InteractionCreate,
) {
	if i.Type != discordgo.InteractionMessageComponent {
		return
	}
	data := i.MessageComponentData()
	if !strings.HasPrefix(data.CustomID, approvalCustomIDPrefix) {
		return
	}
	body := strings.TrimPrefix(data.CustomID, approvalCustomIDPrefix)
	parts := strings.SplitN(body, ":", 2)
	if len(parts) != 2 {
		return
	}
	approvalID := parts[0]
	action := strings.ToLower(parts[1])
	if action != "approve" && action != "reject" {
		return
	}

	userID := interactionUserID(i)
	if userID == "" {
		return
	}

	chatType := "direct"
	if i.GuildID != "" {
		chatType = "group"
	}
	sender := bus.SenderInfo{
		Platform:    "discord",
		PlatformID:  userID,
		CanonicalID: identity.BuildCanonicalID("discord", userID),
	}
	// DM interactions use read-only IsDMAllowed so button clicks never trigger
	// pairing flows or mutate DM authorization state.
	var allowed bool
	if i.GuildID == "" {
		allowed = c.IsDMAllowed(sender)
	} else {
		allowed = c.IsAllowedSender(sender)
	}
	if !allowed {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "You are not allowed to decide this approval.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	if !c.approvals.Consume(approvalID, userID) {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Only the requester can decide this approval.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	result := "Rejected."
	if action == "approve" {
		result = "Approved."
	}
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    result,
			Components: []discordgo.MessageComponent{},
		},
	})

	msg := bus.InboundMessage{
		Context: bus.InboundContext{
			Channel:   c.Name(),
			ChatID:    i.ChannelID,
			ChatType:  chatType,
			SenderID:  userID,
			MessageID: i.ID,
			Mentioned: true,
		},
		Sender:     sender,
		Content:    "/approval " + approvalID + " " + action,
		SessionKey: "",
	}
	msg = bus.NormalizeInboundMessage(msg)
	ctx := c.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if err := c.PublishDirectInbound(ctx, msg); err != nil {
		logger.WarnCF("discord", "Failed to publish approval decision", map[string]any{
			"approval_id": approvalID,
			"error":       err.Error(),
		})
	}
}

func interactionUserID(i *discordgo.InteractionCreate) string {
	if i == nil {
		return ""
	}
	if i.Member != nil && i.Member.User != nil {
		return i.Member.User.ID
	}
	if i.User != nil {
		return i.User.ID
	}
	return ""
}
