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
	chatID, requesterID, approvalID, tool string,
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

	msg, err := c.session.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
		Content: fmt.Sprintf(
			"Approval required for tool **%s**.\nOnly the requester can decide. This prompt expires automatically.",
			tool,
		),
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
	})
	if err != nil {
		return "", fmt.Errorf("discord: send approval: %w", err)
	}
	c.approvalRequesters.Store(approvalID, requesterID)
	return msg.ID, nil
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
	requester, ok := c.approvalRequesters.Load(approvalID)
	if !ok || requester != userID {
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
	c.approvalRequesters.Delete(approvalID)

	chatType := "direct"
	if i.GuildID != "" {
		chatType = "group"
	}
	sender := bus.SenderInfo{
		Platform:    "discord",
		PlatformID:  userID,
		CanonicalID: identity.BuildCanonicalID("discord", userID),
	}
	if !c.IsAllowedSender(sender) {
		return
	}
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
	if c.bus != nil {
		if err := c.bus.PublishInbound(context.Background(), msg); err != nil {
			logger.WarnCF("discord", "Failed to publish approval decision", map[string]any{
				"approval_id": approvalID,
				"error":       err.Error(),
			})
		}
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
