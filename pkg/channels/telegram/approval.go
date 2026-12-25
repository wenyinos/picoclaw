package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/mymmrac/telego"
	tu "github.com/mymmrac/telego/telegoutil"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	telegramApprovalCallbackPrefix = "approval:"
	telegramApprovalCallbackMaxLen = 64
	telegramApprovalActionApprove  = "approve"
	telegramApprovalActionReject   = "reject"
	telegramApprovalTextMaxRunes   = 4000
)

var (
	_ channels.ApprovalPrompter = (*TelegramChannel)(nil)
	_ channels.ApprovalCleaner  = (*TelegramChannel)(nil)
)

// SendApproval sends a plain-text approval prompt with inline Approve/Reject
// buttons and records requesterID as the sole user allowed to resolve it.
func (c *TelegramChannel) SendApproval(
	ctx context.Context,
	chatID, requesterID, approvalID, tool, summary string,
) (string, error) {
	if !c.IsRunning() {
		return "", channels.ErrNotRunning
	}

	cid, threadID, err := parseTelegramChatID(chatID)
	if err != nil {
		return "", fmt.Errorf("invalid telegram approval chat ID %q: %w", chatID, err)
	}

	approvalID = strings.TrimSpace(approvalID)
	if approvalID == "" {
		return "", fmt.Errorf("telegram approval ID is empty")
	}

	approveData := telegramApprovalCallbackPrefix + approvalID + ":" + telegramApprovalActionApprove
	rejectData := telegramApprovalCallbackPrefix + approvalID + ":" + telegramApprovalActionReject
	if len(approveData) > telegramApprovalCallbackMaxLen || len(rejectData) > telegramApprovalCallbackMaxLen {
		return "", fmt.Errorf(
			"telegram approval callback data exceeds %d bytes for ID %q",
			telegramApprovalCallbackMaxLen,
			approvalID,
		)
	}

	tgMsg := tu.Message(tu.ID(cid), formatTelegramApprovalText(tool, summary))
	tgMsg.MessageThreadID = threadID
	tgMsg.ReplyMarkup = &telego.InlineKeyboardMarkup{
		InlineKeyboard: [][]telego.InlineKeyboardButton{
			{
				{Text: "Approve", CallbackData: approveData},
				{Text: "Reject", CallbackData: rejectData},
			},
		},
	}

	sent, err := c.bot.SendMessage(ctx, tgMsg)
	if err != nil {
		return "", fmt.Errorf("telegram send approval: %w", err)
	}
	if sent == nil {
		return "", fmt.Errorf("telegram send approval: empty message response")
	}

	c.approvals.Store(approvalID, requesterID, 0)
	return strconv.Itoa(sent.MessageID), nil
}

// ClearApproval removes any locally tracked requester binding for approvalID.
func (c *TelegramChannel) ClearApproval(approvalID string) {
	c.approvals.Delete(approvalID)
}

func (c *TelegramChannel) handleApprovalCallbackQuery(ctx context.Context, query *telego.CallbackQuery) error {
	return c.handleApprovalCallback(ctx, query)
}

func (c *TelegramChannel) handleApprovalCallback(ctx context.Context, query *telego.CallbackQuery) error {
	if query == nil || !strings.HasPrefix(query.Data, telegramApprovalCallbackPrefix) {
		return nil
	}

	approvalID, action, ok := parseApprovalCallbackData(query.Data)
	if !ok {
		c.answerApprovalCallback(ctx, query.ID, "Invalid approval action.", true)
		return nil
	}

	if query.Message == nil {
		c.answerApprovalCallback(ctx, query.ID, "Approval message is unavailable.", true)
		return nil
	}

	chat := query.Message.GetChat()
	msgID := query.Message.GetMessageID()
	threadID := 0
	originalText := ""
	if accessible := query.Message.Message(); accessible != nil {
		threadID = accessible.MessageThreadID
		originalText = strings.TrimSpace(accessible.Text)
	}

	compositeChatID := strconv.FormatInt(chat.ID, 10)
	if chat.IsForum && threadID != 0 {
		compositeChatID = fmt.Sprintf("%d/%d", chat.ID, threadID)
	}
	isPrivateChat := chat.Type == "private"
	chatType := "direct"
	if !isPrivateChat {
		chatType = "group"
	}

	platformID := strconv.FormatInt(query.From.ID, 10)
	sender := bus.SenderInfo{
		Platform:    "telegram",
		PlatformID:  platformID,
		CanonicalID: identity.BuildCanonicalID("telegram", platformID),
		Username:    query.From.Username,
		DisplayName: query.From.FirstName,
	}

	if !c.isApprovalSenderAllowed(sender, isPrivateChat) {
		c.answerApprovalCallback(ctx, query.ID, "You are not authorized to respond to this approval.", true)
		return nil
	}

	if !c.approvals.Consume(approvalID, platformID) {
		c.answerApprovalCallback(ctx, query.ID, "Only the requester can resolve this pending approval.", true)
		return nil
	}

	statusLabel := "Approved"
	if action == telegramApprovalActionReject {
		statusLabel = "Rejected"
	}
	c.answerApprovalCallback(ctx, query.ID, statusLabel, false)

	updatedText := formatTelegramApprovalResolvedText(originalText, approvalID, statusLabel)
	emptyMarkup := &telego.InlineKeyboardMarkup{
		InlineKeyboard: [][]telego.InlineKeyboardButton{},
	}
	if _, err := c.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
		ChatID:      tu.ID(chat.ID),
		MessageID:   msgID,
		Text:        updatedText,
		ReplyMarkup: emptyMarkup,
	}); err != nil {
		logger.WarnCF("telegram", "Failed to edit approval message after resolution", map[string]any{
			"chat_id":     compositeChatID,
			"message_id":  msgID,
			"approval_id": approvalID,
			"error":       err.Error(),
		})
	}

	inboundCtx := bus.InboundContext{
		Channel:   c.Name(),
		ChatID:    compositeChatID,
		ChatType:  chatType,
		SenderID:  platformID,
		MessageID: strconv.Itoa(msgID),
		Mentioned: true,
	}
	if chat.IsForum && threadID != 0 {
		inboundCtx.TopicID = strconv.Itoa(threadID)
	}

	inbound := bus.InboundMessage{
		Context: inboundCtx,
		Sender:  sender,
		Content: fmt.Sprintf("/approval %s %s", approvalID, action),
	}
	if err := c.PublishDirectInbound(ctx, inbound); err != nil {
		return fmt.Errorf("telegram publish approval callback: %w", err)
	}
	return nil
}

// isApprovalSenderAllowed performs read-only scoped allowlist and pairing
// checks without issuing pairing codes or checking CommandAllowFrom.
func (c *TelegramChannel) isApprovalSenderAllowed(sender bus.SenderInfo, isPrivateChat bool) bool {
	switch {
	case c.bc == nil:
		if isPrivateChat {
			return c.IsDMAllowed(sender)
		}
		return c.IsAllowedSender(sender)
	case c.tgCfg != nil:
		if isPrivateChat {
			scopedAllowFrom := telegramEffectiveAllowFrom(c.tgCfg.DMAllowFrom, c.bc.AllowFrom)
			return c.IsDMAllowedWithList(sender, scopedAllowFrom)
		}
		scopedAllowFrom := telegramEffectiveAllowFrom(c.tgCfg.GroupAllowFrom, c.bc.AllowFrom)
		return telegramSenderAllowed(sender, scopedAllowFrom)
	default:
		if isPrivateChat {
			return c.IsDMAllowedWithList(sender, c.bc.AllowFrom)
		}
		return telegramSenderAllowed(sender, c.bc.AllowFrom)
	}
}

func (c *TelegramChannel) answerApprovalCallback(ctx context.Context, queryID, text string, showAlert bool) {
	if queryID == "" || c.bot == nil {
		return
	}
	if err := c.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: queryID,
		Text:            text,
		ShowAlert:       showAlert,
	}); err != nil {
		logger.DebugCF("telegram", "Failed to answer approval callback query", map[string]any{
			"query_id": queryID,
			"error":    err.Error(),
		})
	}
}

func parseApprovalCallbackData(data string) (approvalID, action string, ok bool) {
	if !strings.HasPrefix(data, telegramApprovalCallbackPrefix) {
		return "", "", false
	}
	rest := strings.TrimPrefix(data, telegramApprovalCallbackPrefix)
	idx := strings.LastIndex(rest, ":")
	if idx <= 0 {
		return "", "", false
	}
	approvalID = rest[:idx]
	action = rest[idx+1:]
	if approvalID == "" || (action != telegramApprovalActionApprove && action != telegramApprovalActionReject) {
		return "", "", false
	}
	return approvalID, action, true
}

func formatTelegramApprovalText(tool, summary string) string {
	tool = strings.TrimSpace(tool)
	summary = strings.TrimSpace(summary)
	var b strings.Builder
	b.WriteString("Approval required\nTool: ")
	b.WriteString(tool)
	if summary != "" {
		b.WriteString("\nSummary: ")
		b.WriteString(summary)
	}
	return truncateRunes(b.String(), telegramApprovalTextMaxRunes)
}

func formatTelegramApprovalResolvedText(originalText, approvalID, statusLabel string) string {
	suffix := "\n\nStatus: " + statusLabel
	if originalText == "" {
		return statusLabel + " (" + approvalID + ")"
	}
	maxOrig := telegramApprovalTextMaxRunes - len([]rune(suffix))
	return truncateRunes(originalText, maxOrig) + suffix
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	if maxRunes <= 3 {
		return string(runes[:maxRunes])
	}
	return string(runes[:maxRunes-3]) + "..."
}
