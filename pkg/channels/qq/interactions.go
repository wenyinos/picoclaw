package qq

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tencent-connect/botgo/dto"
	"github.com/tencent-connect/botgo/dto/keyboard"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
)

// QQStructuredMessage is the QQ-native outbound shape. It is exposed on
// QQChannel so callers can send keyboards, references and Markdown templates
// without changing the shared bus.OutboundMessage structure.
type QQStructuredMessage struct {
	Content   string
	MsgType   dto.MessageType
	Markdown  *dto.Markdown
	Keyboard  *keyboard.MessageKeyboard
	Reference *dto.MessageReference
	Ark       *dto.Ark
	Embed     *dto.Embed
}

type qqInteractionResolved struct {
	ButtonData  string `json:"button_data"`
	ButtonID    string `json:"button_id"`
	FeatureID   string `json:"feature_id"`
	MessageID   string `json:"message_id"`
	FeedbackOpt string `json:"feedback_opt"`
	Checked     int    `json:"checked"`
	Action      string `json:"action"`
}

// SendStructured sends a QQ payload with native keyboard/reference/Markdown
// fields. It follows the same passive-reply, URL-sanitizing and routing rules
// as Send.
func (c *QQChannel) SendStructured(
	ctx context.Context, chatID string, msg QQStructuredMessage,
) ([]string, error) {
	return c.sendStructured(ctx, chatID, msg, false)
}

func (c *QQChannel) sendStructured(
	ctx context.Context, chatID string, msg QQStructuredMessage, keepTextMsg bool,
) ([]string, error) {
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}
	if c.api == nil {
		return nil, channels.ErrNotRunning
	}

	normalized, kindHint, normErr := normalizeOutboundChatID(chatID)
	if normErr != nil {
		return nil, fmt.Errorf("qq send structured: %w", normErr)
	}
	chatID = normalized
	if kindHint != "" {
		c.setChatKind(chatID, kindHint)
	}

	chatKind := c.getChatKind(chatID)
	toCreate := &dto.MessageToCreate{
		Content:          msg.Content,
		MsgType:          msg.MsgType,
		Markdown:         msg.Markdown,
		Keyboard:         msg.Keyboard,
		MessageReference: msg.Reference,
		Ark:              msg.Ark,
		Embed:            msg.Embed,
	}
	if !keepTextMsg && toCreate.MsgType == 0 && (msg.Markdown != nil || msg.Keyboard != nil) {
		toCreate.MsgType = dto.MarkdownMsg
	}
	if toCreate.Markdown == nil && toCreate.MsgType == dto.MarkdownMsg && toCreate.Content != "" {
		toCreate.Markdown = &dto.Markdown{Content: toCreate.Content}
		toCreate.Content = ""
	}
	c.applyPassiveReplyMetadata(chatID, toCreate)

	if chatKind == "group" {
		if toCreate.Content != "" {
			toCreate.Content = sanitizeURLs(toCreate.Content)
		}
		if toCreate.Markdown != nil && toCreate.Markdown.Content != "" {
			toCreate.Markdown.Content = sanitizeURLs(toCreate.Markdown.Content)
		}
	}

	var (
		sent *dto.Message
		err  error
	)
	if chatKind == "group" {
		sent, err = c.api.PostGroupMessage(ctx, chatID, toCreate)
	} else {
		sent, err = c.api.PostC2CMessage(ctx, chatID, toCreate)
	}
	if err != nil {
		return nil, fmt.Errorf("qq send structured: %w", err)
	}
	if sent == nil || sent.ID == "" {
		return nil, nil
	}
	return []string{sent.ID}, nil
}

// RecallMessage recalls a group or C2C message.
func (c *QQChannel) RecallMessage(ctx context.Context, chatID, messageID string) error {
	if c.api == nil {
		return channels.ErrNotRunning
	}
	if chatID == "" || messageID == "" {
		return fmt.Errorf("qq recall: chat_id and message_id are required")
	}
	normalized, kindHint, err := normalizeOutboundChatID(chatID)
	if err != nil {
		return fmt.Errorf("qq recall: %w", err)
	}
	chatID = normalized
	if kindHint != "" {
		c.setChatKind(chatID, kindHint)
	}
	if c.getChatKind(chatID) == "group" {
		return c.api.RetractGroupMessage(ctx, chatID, messageID)
	}
	return c.api.RetractC2CMessage(ctx, chatID, messageID)
}

// handleInteractionRaw handles INTERACTION_CREATE for group and C2C buttons,
// quick menus and message feedback.
func (c *QQChannel) handleInteractionRaw(message []byte) error {
	var data dto.WSInteractionData
	if err := json.Unmarshal(message, &data); err != nil {
		return fmt.Errorf("qq parse interaction: %w", err)
	}
	return c.handleInteractionData(&data)
}

func (c *QQChannel) handleInteractionData(data *dto.WSInteractionData) error {
	{
		if data == nil || data.ID == "" {
			return nil
		}
		if c.isDuplicate("interaction:" + data.ID) {
			return nil
		}

		interactionType := uint32(0)
		if data.Data != nil {
			interactionType = uint32(data.Data.Type)
		}

		chatID, senderID, chatType := c.interactionTarget(data)
		if chatID == "" || senderID == "" {
			logger.DebugCF("qq", "Ignoring interaction without group/C2C target", map[string]any{
				"interaction_id": data.ID,
				"type":           interactionType,
			})
			return nil
		}
		if chatType == "group" && !c.config.IsGroupAllowed(chatID) {
			logger.WarnCF("qq", "Ignoring interaction from a group outside allowed_groups", map[string]any{
				"interaction_id": data.ID,
				"group_openid":   chatID,
			})
			return nil
		}

		// type=11 (inline keyboard) and type=12 (quick menu) must be answered
		// promptly or the client keeps loading.
		if interactionType == 11 || interactionType == 12 {
			if err := c.respondInteraction(data.ID); err != nil {
				logger.WarnCF("qq", "Failed to respond to interaction", map[string]any{
					"interaction_id": data.ID,
					"error":          err.Error(),
				})
			}
		}

		resolved := qqInteractionResolved{}
		if data.Data != nil && len(data.Data.Resolved) > 0 {
			_ = json.Unmarshal(data.Data.Resolved, &resolved)
		}

		content := strings.TrimSpace(resolved.ButtonData)
		if content == "" {
			content = strings.TrimSpace(resolved.FeatureID)
		}

		if interactionType == 11 && strings.HasPrefix(content, qqApprovalCallbackPrefix) {
			return c.handleApprovalInteraction(data, chatID, senderID, chatType, resolved, content)
		}

		sender := bus.SenderInfo{
			Platform:    "qq",
			PlatformID:  senderID,
			CanonicalID: identity.BuildCanonicalID("qq", senderID),
		}
		if chatType == "direct" {
			if !c.AuthorizeDM(c.ctx, sender, func(replyCtx context.Context, text string) error {
				_, err := c.api.PostC2CMessage(replyCtx, senderID, &dto.MessageToCreate{
					Content: text,
					MsgType: dto.TextMsg,
					EventID: data.ID,
					MsgSeq:  1,
				})
				return err
			}) {
				return nil
			}
		} else if !c.IsAllowedSender(sender) {
			return nil
		}

		switch interactionType {
		case 11, 12:
			if content == "" {
				logger.DebugCF("qq", "Interaction has no button data", map[string]any{
					"interaction_id": data.ID,
				})
				return nil
			}
		case 13:
			logger.InfoCF("qq", "Message feedback", map[string]any{
				"interaction_id": data.ID,
				"chat_id":        chatID,
				"feedback":       resolved.FeedbackOpt,
				"checked":        resolved.Checked,
			})
			return nil
		default:
			logger.DebugCF("qq", "Ignoring unsupported interaction type", map[string]any{
				"interaction_id": data.ID,
				"type":           interactionType,
			})
			return nil
		}

		c.setChatKind(chatID, chatType)
		c.rememberEventID(chatID, data.ID)
		c.resetMsgSeqCounter(chatID)

		metadata := buildQQInteractionMetadata(data.ID, senderID, chatType, chatID, interactionType, resolved)

		inboundCtx := bus.InboundContext{
			Channel:   c.Name(),
			Account:   c.accountID(),
			ChatID:    chatID,
			ChatType:  chatType,
			SenderID:  senderID,
			MessageID: data.ID,
			Mentioned: true,
			Raw:       metadata,
		}
		return c.HandleInboundContext(c.ctx, chatID, content, nil, inboundCtx, sender)
	}
}

func (c *QQChannel) interactionTarget(data *dto.WSInteractionData) (chatID, senderID, chatType string) {
	if data == nil {
		return "", "", ""
	}
	switch strings.ToLower(strings.TrimSpace(data.Scene)) {
	case "group":
		return data.GroupOpenID, firstNonEmpty(data.GroupMemberOpenID, data.UserOpenID), "group"
	case "c2c":
		return data.UserOpenID, data.UserOpenID, "direct"
	default:
		// chat_type: 0=guild, 1=group, 2=c2c. Guild is intentionally unsupported.
		switch data.ChatType {
		case 1:
			return data.GroupOpenID, firstNonEmpty(data.GroupMemberOpenID, data.UserOpenID), "group"
		case 2:
			return data.UserOpenID, data.UserOpenID, "direct"
		}
	}
	return "", "", ""
}

func (c *QQChannel) respondInteraction(interactionID string) error {
	if c.api == nil {
		return channels.ErrNotRunning
	}
	ctx := c.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return c.api.PutInteraction(ctx, interactionID, "{}")
}
