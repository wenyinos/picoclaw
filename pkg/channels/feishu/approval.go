//go:build amd64 || arm64 || riscv64 || mips64 || ppc64

package feishu

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
)

var (
	_ channels.ApprovalPrompter = (*FeishuChannel)(nil)
	_ channels.ApprovalCleaner  = (*FeishuChannel)(nil)
)

// SendApproval sends a Feishu Schema 2.0 interactive card with Approve/Reject
// callback buttons and stores requesterID only after delivery succeeds.
func (c *FeishuChannel) SendApproval(
	ctx context.Context,
	chatID, requesterID, approvalID, tool, summary string,
) (string, error) {
	if c == nil || !c.IsRunning() || c.client == nil {
		return "", channels.ErrNotRunning
	}
	chatID = strings.TrimSpace(chatID)
	if chatID == "" {
		return "", fmt.Errorf("feishu approval: chat ID is empty: %w", channels.ErrSendFailed)
	}
	requesterID = strings.TrimSpace(requesterID)
	if requesterID == "" {
		return "", fmt.Errorf("feishu approval: requester ID is empty: %w", channels.ErrSendFailed)
	}
	approvalID = strings.TrimSpace(approvalID)
	if approvalID == "" {
		return "", fmt.Errorf("feishu approval: approval ID is empty: %w", channels.ErrSendFailed)
	}

	cardJSON, err := buildApprovalCardJSON(c.BotLanguage(), approvalID, tool, summary)
	if err != nil {
		return "", fmt.Errorf("feishu approval: build card: %w", err)
	}
	msgID, err := c.sendCard(ctx, chatID, cardJSON)
	if err != nil {
		return "", fmt.Errorf("feishu approval: send card: %w", err)
	}
	c.approvals.Store(approvalID, requesterID, 0)
	return msgID, nil
}

// ClearApproval releases any requester binding retained for approvalID.
func (c *FeishuChannel) ClearApproval(approvalID string) {
	if c == nil {
		return
	}
	c.approvals.Delete(approvalID)
}

func isChineseLanguage(language string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(language)), "zh")
}

func buildApprovalMarkdown(language, tool, summary string) string {
	tool = strings.TrimSpace(tool)
	summary = strings.TrimSpace(summary)
	label := "**Tool:**"
	if isChineseLanguage(language) {
		label = "**工具：**"
	}
	content := fmt.Sprintf("%s `%s`", label, tool)
	if summary != "" {
		content += "\n" + summary
	}
	return content
}

func buildApprovalButton(label, buttonType, approvalID, action, tool string) map[string]any {
	return map[string]any{
		"tag":  "button",
		"text": map[string]any{"tag": "plain_text", "content": label},
		"type": buttonType,
		"behaviors": []map[string]any{
			{
				"type": "callback",
				"value": map[string]any{
					"approval_id":     approvalID,
					"approval_action": action,
					"tool":            strings.TrimSpace(tool),
				},
			},
		},
	}
}

func buildApprovalCardJSON(language, approvalID, tool, summary string) (string, error) {
	title := "Tool Approval Required"
	approveLabel := "Approve"
	rejectLabel := "Reject"
	if isChineseLanguage(language) {
		title = "需要工具审批"
		approveLabel = "允许"
		rejectLabel = "拒绝"
	}

	card := map[string]any{
		"schema": "2.0",
		"header": map[string]any{
			"title":    map[string]any{"tag": "plain_text", "content": title},
			"template": "orange",
		},
		"body": map[string]any{
			"elements": []map[string]any{
				{
					"tag":     "markdown",
					"content": buildApprovalMarkdown(language, tool, summary),
				},
				buildApprovalButton(approveLabel, "primary", approvalID, "approve", tool),
				buildApprovalButton(rejectLabel, "danger", approvalID, "reject", tool),
			},
		},
	}
	data, err := json.Marshal(card)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func buildResolvedApprovalCard(language, tool, action string) map[string]any {
	isZH := isChineseLanguage(language)
	template := "red"
	title := "Tool Rejected"
	status := "Rejected"
	if action == "approve" {
		template = "green"
		title = "Tool Approved"
		status = "Approved"
		if isZH {
			title = "已允许工具执行"
			status = "已允许"
		}
	} else if isZH {
		title = "已拒绝工具执行"
		status = "已拒绝"
	}

	tool = strings.TrimSpace(tool)
	content := status
	if tool != "" {
		if isZH {
			content = fmt.Sprintf("**工具：** `%s`\n%s", tool, status)
		} else {
			content = fmt.Sprintf("**Tool:** `%s`\n%s", tool, status)
		}
	}

	return map[string]any{
		"schema": "2.0",
		"header": map[string]any{
			"title":    map[string]any{"tag": "plain_text", "content": title},
			"template": template,
		},
		"body": map[string]any{
			"elements": []map[string]any{
				{
					"tag":     "markdown",
					"content": content,
				},
			},
		},
	}
}

func warningToastResponse(content string) *callback.CardActionTriggerResponse {
	return &callback.CardActionTriggerResponse{
		Toast: &callback.Toast{
			Type:    "warning",
			Content: content,
		},
	}
}

// extractFeishuOperatorID mirrors extractFeishuSenderID preference order:
// non-blank UserID takes precedence over OpenID.
func extractFeishuOperatorID(op *callback.Operator) string {
	if op == nil {
		return ""
	}
	if op.UserID != nil && strings.TrimSpace(*op.UserID) != "" {
		return strings.TrimSpace(*op.UserID)
	}
	return strings.TrimSpace(op.OpenID)
}

func (c *FeishuChannel) handleApprovalCardAction(
	ctx context.Context,
	event *callback.CardActionTriggerEvent,
) (*callback.CardActionTriggerResponse, error) {
	if event == nil || event.Event == nil || event.Event.Action == nil {
		return &callback.CardActionTriggerResponse{}, nil
	}
	values := event.Event.Action.Value
	approvalID, _ := values["approval_id"].(string)
	approvalID = strings.TrimSpace(approvalID)
	action, _ := values["approval_action"].(string)
	action = strings.ToLower(strings.TrimSpace(action))
	tool, _ := values["tool"].(string)
	if approvalID == "" || (action != "approve" && action != "reject") {
		return warningToastResponse("Invalid approval action."), nil
	}

	chatID := ""
	openMessageID := ""
	if event.Event.Context != nil {
		chatID = strings.TrimSpace(event.Event.Context.OpenChatID)
		openMessageID = strings.TrimSpace(event.Event.Context.OpenMessageID)
	}
	if chatID == "" {
		return warningToastResponse("Missing chat context for approval."), nil
	}

	operatorID := extractFeishuOperatorID(event.Event.Operator)
	if operatorID == "" {
		return warningToastResponse("Missing operator identity for approval."), nil
	}

	chatType := c.lastInboundChatType(chatID)
	channelName := c.Name()
	sender := bus.SenderInfo{
		Platform:    channelName,
		PlatformID:  operatorID,
		CanonicalID: identity.BuildCanonicalID(channelName, operatorID),
	}

	var allowed bool
	if bus.IsPrivateChatType(chatType) {
		allowed = c.IsDMAllowed(sender)
	} else {
		allowed = c.IsAllowedSender(sender)
	}
	if !allowed {
		return warningToastResponse("You are not allowed to decide this approval."), nil
	}

	if !c.approvals.Consume(approvalID, operatorID) {
		return warningToastResponse("Only the requester can decide this approval, or it has expired."), nil
	}

	msg := bus.InboundMessage{
		Context: bus.InboundContext{
			Channel:   channelName,
			ChatID:    chatID,
			ChatType:  chatType,
			SenderID:  operatorID,
			MessageID: openMessageID,
			Mentioned: true,
		},
		Sender:  sender,
		Content: "/approval " + approvalID + " " + action,
	}
	if err := c.PublishDirectInbound(ctx, msg); err != nil {
		logger.WarnCF("feishu", "Failed to publish approval decision", map[string]any{
			"chat_id":     chatID,
			"approval_id": approvalID,
			"error":       err.Error(),
		})
		return warningToastResponse("Failed to deliver approval decision."), nil //nolint:nilerr
	}

	toastContent := "Rejected"
	if action == "approve" {
		toastContent = "Approved"
	}
	if isChineseLanguage(c.BotLanguage()) {
		if action == "approve" {
			toastContent = "已允许"
		} else {
			toastContent = "已拒绝"
		}
	}
	return &callback.CardActionTriggerResponse{
		Toast: &callback.Toast{
			Type:    "success",
			Content: toastContent,
		},
		Card: &callback.Card{
			Type: "raw",
			Data: buildResolvedApprovalCard(c.BotLanguage(), tool, action),
		},
	}, nil
}
