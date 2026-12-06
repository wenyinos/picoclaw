package qq

import (
	"encoding/json"
	"fmt"

	"github.com/tencent-connect/botgo/dto"

	"github.com/sipeed/picoclaw/pkg/logger"
)

// qqLifecycleEvent covers the group/C2C lifecycle events that share simple
// payloads. Unknown fields are ignored.
type qqLifecycleEvent struct {
	Timestamp        int64  `json:"timestamp"`
	GroupOpenID      string `json:"group_openid"`
	OpMemberOpenID   string `json:"op_member_openid"`
	MemberOpenID     string `json:"member_openid"`
	UserOpenID       string `json:"user_openid"`
	JoinRequestID    string `json:"join_request_id"`
	RiskTips         string `json:"risk_tips"`
	OpenID           string `json:"openid"`
	Scene            int    `json:"scene"`
	UnionGroupOpenID string `json:"union_group_openid"`
}

// handleLifecycleEventRaw dispatches lifecycle events received through the
// PlainEventHandler fallback.
func (c *QQChannel) handleLifecycleEventRaw(eventType dto.EventType, message []byte) error {
	switch eventType {
	case eventGroupAddRobot, eventGroupDelRobot, eventGroupMemberAdd,
		eventGroupMemberRemove, eventGroupJoinRequest, eventC2CMsgReceive, eventC2CMsgReject,
		eventGroupMsgReceive, eventGroupMsgReject:
	default:
		logger.DebugCF("qq", "Ignoring unhandled QQ event", map[string]any{
			"event_type": string(eventType),
		})
		return nil
	}

	var data qqLifecycleEvent
	if err := json.Unmarshal(message, &data); err != nil {
		return fmt.Errorf("qq parse %s: %w", eventType, err)
	}
	c.handleLifecycleEvent(eventType, &data)
	return nil
}

func (c *QQChannel) handleLifecycleEvent(eventType dto.EventType, data *qqLifecycleEvent) {
	if data == nil {
		return
	}
	if !c.notifyGroupEvents() {
		logger.DebugCF("qq", "QQ lifecycle event", map[string]any{
			"event_type": string(eventType),
			"group":      data.GroupOpenID,
			"openid":     firstNonEmpty(data.OpenID, data.UserOpenID, data.MemberOpenID),
		})
		return
	}

	switch eventType {
	case eventGroupAddRobot:
		c.sendSystemNotice(data.GroupOpenID, "group", "[system] PicoClaw joined this group.")
	case eventGroupDelRobot:
		// The bot has left; a send would fail. Keep an operator-visible log.
		logger.InfoCF("qq", "PicoClaw was removed from group", map[string]any{
			"group": data.GroupOpenID,
		})
	case eventGroupMemberAdd:
		c.sendSystemNotice(data.GroupOpenID, "group", fmt.Sprintf(
			"[system] Group member joined: %s", firstNonEmpty(data.MemberOpenID, data.UserOpenID),
		))
	case eventGroupMemberRemove:
		c.sendSystemNotice(data.GroupOpenID, "group", fmt.Sprintf(
			"[system] Group member left: %s", firstNonEmpty(data.MemberOpenID, data.UserOpenID),
		))
	case eventGroupJoinRequest:
		c.sendSystemNotice(data.GroupOpenID, "group", fmt.Sprintf(
			"[system] Group join request: %s%s", data.JoinRequestID, joinRequestRiskSuffix(data.RiskTips),
		))
	case eventC2CMsgReceive:
		c.sendSystemNotice(data.OpenID, "direct", "[system] C2C message receiving was enabled.")
	case eventC2CMsgReject:
		c.sendSystemNotice(data.OpenID, "direct", "[system] C2C message receiving was disabled.")
	case eventGroupMsgReceive:
		c.sendSystemNotice(data.GroupOpenID, "group", "[system] Group message receiving was enabled.")
	case eventGroupMsgReject:
		c.sendSystemNotice(data.GroupOpenID, "group", "[system] Group message receiving was disabled.")
	}
}

func joinRequestRiskSuffix(riskTips string) string {
	if riskTips == "" {
		return ""
	}
	return " (" + riskTips + ")"
}

// handleC2CFriendRaw handles FRIEND_ADD/FRIEND_DEL from the gateway.
func (c *QQChannel) handleC2CFriendRaw(eventType string, message []byte) error {
	var data dto.WSC2CFriendData
	if err := json.Unmarshal(message, &data); err != nil {
		return fmt.Errorf("qq parse friend event: %w", err)
	}
	return c.handleC2CFriendData(eventType, &data)
}

func (c *QQChannel) handleC2CFriendData(eventType string, data *dto.WSC2CFriendData) error {
	{
		if data == nil {
			return nil
		}
		if !c.notifyGroupEvents() {
			logger.DebugCF("qq", "QQ friend event", map[string]any{
				"event_type": eventType,
				"openid":     data.OpenID,
			})
			return nil
		}
		label := "added PicoClaw as a friend"
		if eventType == string(dto.EventC2CFriendDel) {
			label = "removed PicoClaw as a friend"
		}
		c.sendSystemNotice(data.OpenID, "direct", "[system] QQ user "+label+".")
		return nil
	}
}

func (c *QQChannel) sendSystemNotice(chatID, chatKind, text string) {
	if chatID == "" || text == "" {
		return
	}
	if c.api == nil || c.ctx == nil {
		logger.DebugCF("qq", "QQ system notice skipped", map[string]any{
			"chat_id": chatID,
			"reason":  "api or context not ready",
		})
		return
	}

	c.chatType.Store(chatID, chatKind)
	msg := &dto.MessageToCreate{Content: text, MsgType: dto.TextMsg}
	if chatKind == "group" {
		msg.Content = sanitizeURLs(msg.Content)
	}

	var err error
	if chatKind == "group" {
		_, err = c.api.PostGroupMessage(c.ctx, chatID, msg)
	} else {
		_, err = c.api.PostC2CMessage(c.ctx, chatID, msg)
	}
	if err != nil {
		logger.DebugCF("qq", "QQ system notice failed", map[string]any{
			"chat_id": chatID,
			"error":   err.Error(),
		})
	}
}
