package qq

import (
	"context"
	"fmt"
	"strings"

	"github.com/tencent-connect/botgo/dto"
	"github.com/tencent-connect/botgo/dto/keyboard"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const qqApprovalCallbackPrefix = "approval:"

var (
	_ channels.ApprovalPrompter = (*QQChannel)(nil)
	_ channels.ApprovalCleaner  = (*QQChannel)(nil)
)

// SendApproval sends a native QQ inline-keyboard approval prompt restricted to
// requesterID. On send failure it does not record approvalID so the caller can
// fall back to plain-text approval without leaving stale requester entries.
func (c *QQChannel) SendApproval(
	ctx context.Context,
	chatID, requesterID, approvalID, tool, summary string,
) (string, error) {
	if c == nil || !c.IsRunning() || c.api == nil {
		return "", channels.ErrNotRunning
	}
	requesterID = strings.TrimSpace(requesterID)
	approvalID = strings.TrimSpace(approvalID)
	if approvalID == "" || requesterID == "" {
		return "", fmt.Errorf("qq send approval: approval_id and requester_id are required")
	}

	kb := buildQQApprovalKeyboard(approvalID, requesterID)
	ids, err := c.sendStructured(ctx, chatID, QQStructuredMessage{
		Content:  formatQQApprovalText(tool, summary, approvalID),
		MsgType:  dto.TextMsg,
		Keyboard: kb,
	}, true)
	if err != nil {
		return "", err
	}

	c.approvals.Store(approvalID, requesterID, 0)
	if len(ids) > 0 {
		return ids[0], nil
	}
	return "", nil
}

// ClearApproval removes any stored requester binding for approvalID.
func (c *QQChannel) ClearApproval(approvalID string) {
	if c == nil {
		return
	}
	c.approvals.Delete(approvalID)
}

func (c *QQChannel) handleApprovalInteraction(
	data *dto.WSInteractionData,
	chatID, senderID, chatType string,
	resolved qqInteractionResolved,
	content string,
) error {
	approvalID, action, ok := parseQQApprovalCallback(content)
	if !ok {
		logger.DebugCF("qq", "Ignoring malformed approval callback", map[string]any{
			"interaction_id": data.ID,
			"data":           content,
		})
		return nil
	}

	sender := bus.SenderInfo{
		Platform:    "qq",
		PlatformID:  senderID,
		CanonicalID: identity.BuildCanonicalID("qq", senderID),
	}
	if chatType == "direct" {
		if !c.IsDMAllowed(sender) {
			return nil
		}
	} else if !c.config.IsGroupAllowed(chatID) || !c.IsAllowedSender(sender) {
		return nil
	}

	if !c.approvals.Consume(approvalID, senderID) {
		logger.WarnCF("qq", "Rejected unauthorized or expired approval callback", map[string]any{
			"interaction_id": data.ID,
			"approval_id":    approvalID,
			"sender_id":      senderID,
		})
		return nil
	}

	c.setChatKind(chatID, chatType)
	c.rememberEventID(chatID, data.ID)
	c.resetMsgSeqCounter(chatID)

	metadata := buildQQInteractionMetadata(data.ID, senderID, chatType, chatID, 11, resolved)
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
	msg := bus.InboundMessage{
		Context: inboundCtx,
		Sender:  sender,
		Content: "/approval " + approvalID + " " + action,
	}
	ctx := c.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return c.PublishDirectInbound(ctx, msg)
}

func buildQQApprovalKeyboard(approvalID, requesterID string) *keyboard.MessageKeyboard {
	return &keyboard.MessageKeyboard{
		Content: &keyboard.CustomKeyboard{
			Rows: []*keyboard.Row{
				{
					Buttons: []*keyboard.Button{
						buildQQApprovalButton(approvalID, requesterID, "approve", "Approve", "Approved", 4),
						buildQQApprovalButton(approvalID, requesterID, "reject", "Reject", "Rejected", 3),
					},
				},
			},
		},
	}
}

func buildQQApprovalButton(
	approvalID, requesterID, action, label, visitedLabel string,
	style int,
) *keyboard.Button {
	return &keyboard.Button{
		ID:      action + "-" + approvalID,
		GroupID: approvalID,
		RenderData: &keyboard.RenderData{
			Label:        label,
			VisitedLabel: visitedLabel,
			Style:        style,
		},
		Action: &keyboard.Action{
			Type:       keyboard.ActionTypeCallback,
			Data:       qqApprovalCallbackPrefix + approvalID + ":" + action,
			ClickLimit: 1,
			Permission: &keyboard.Permission{
				Type:           keyboard.PermissionTypeSpecifyUserIDs,
				SpecifyUserIDs: []string{requesterID},
			},
		},
	}
}

func formatQQApprovalText(tool, summary, approvalID string) string {
	tool = strings.TrimSpace(tool)
	summary = strings.TrimSpace(summary)
	if tool == "" {
		tool = "tool"
	}
	text := fmt.Sprintf("Approval required: %s", tool)
	if summary != "" {
		text += "\n" + summary
	}
	return text + "\nID: " + approvalID
}

func parseQQApprovalCallback(data string) (approvalID, action string, ok bool) {
	rest, hasPrefix := strings.CutPrefix(strings.TrimSpace(data), qqApprovalCallbackPrefix)
	if !hasPrefix {
		return "", "", false
	}
	idx := strings.LastIndexByte(rest, ':')
	if idx <= 0 || idx == len(rest)-1 {
		return "", "", false
	}
	approvalID = strings.TrimSpace(rest[:idx])
	action = strings.ToLower(strings.TrimSpace(rest[idx+1:]))
	if approvalID == "" || (action != "approve" && action != "reject") {
		return "", "", false
	}
	return approvalID, action, true
}

func buildQQInteractionMetadata(
	interactionID, senderID, chatType, chatID string,
	interactionType uint32,
	resolved qqInteractionResolved,
) map[string]string {
	metadata := map[string]string{
		"account_id":       senderID,
		"interaction_id":   interactionID,
		"interaction_type": fmt.Sprintf("%d", interactionType),
	}
	if resolved.ButtonID != "" {
		metadata["button_id"] = resolved.ButtonID
	}
	if resolved.FeatureID != "" {
		metadata["feature_id"] = resolved.FeatureID
	}
	if chatType == "group" {
		metadata["group_id"] = chatID
	}
	return metadata
}
