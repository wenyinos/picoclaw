package qq

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/tencent-connect/botgo/dto"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
)

// QQ event types that botgo v0.2.1 does not declare. They are delivered through
// the PlainEventHandler fallback and parsed with the official payload shapes.
const (
	eventGroupMessageCreate = dto.EventType("GROUP_MESSAGE_CREATE")
	eventGroupAddRobot      = dto.EventType("GROUP_ADD_ROBOT")
	eventGroupDelRobot      = dto.EventType("GROUP_DEL_ROBOT")
	eventGroupMemberAdd     = dto.EventType("GROUP_MEMBER_ADD")
	eventGroupMemberRemove  = dto.EventType("GROUP_MEMBER_REMOVE")
	eventGroupJoinRequest   = dto.EventType("GROUP_JOIN_REQUEST")
	eventC2CMsgReceive      = dto.EventType("C2C_MSG_RECEIVE")
	eventC2CMsgReject       = dto.EventType("C2C_MSG_REJECT")
	eventGroupMsgReceive    = dto.EventType("GROUP_MSG_RECEIVE")
	eventGroupMsgReject     = dto.EventType("GROUP_MSG_REJECT")
)

// qqMessageAuthor is the author object used by group and C2C message events.
// It carries every OpenID field the platform may send, because the SDK's
// Message DTO only maps the legacy "id" field.
type qqMessageAuthor struct {
	ID             string `json:"id"`
	MemberOpenID   string `json:"member_openid"`
	UserOpenID     string `json:"user_openid"`
	Username       string `json:"username"`
	MemberNickname string `json:"member_nickname"`
	MemberRole     string `json:"member_role"`
	Bot            bool   `json:"bot"`
	IsYou          bool   `json:"is_you"`
	Scope          string `json:"scope"`
}

type qqMessageScene struct {
	Source string   `json:"source"`
	Ext    []string `json:"ext"`
}

type qqMessageAttachment struct {
	URL          string `json:"url"`
	FileName     string `json:"filename"`
	Height       int    `json:"height"`
	Width        int    `json:"width"`
	Size         int64  `json:"size"`
	ContentType  string `json:"content_type"`
	VoiceWavURL  string `json:"voice_wav_url"`
	ASRReferText string `json:"asr_refer_text"`
}

// qqGroupMessageData matches GROUP_AT_MESSAGE_CREATE and GROUP_MESSAGE_CREATE.
// The platform sends group_openid (not group_id), so the SDK DTO cannot be used
// for routing.
type qqGroupMessageData struct {
	ID           string                 `json:"id"`
	Author       *qqMessageAuthor       `json:"author"`
	Content      string                 `json:"content"`
	GroupOpenID  string                 `json:"group_openid"`
	GroupID      string                 `json:"group_id"`
	Timestamp    string                 `json:"timestamp"`
	MessageType  int                    `json:"message_type"`
	MessageScene *qqMessageScene        `json:"message_scene"`
	Attachments  []*qqMessageAttachment `json:"attachments"`
	Mentions     []*qqMessageAuthor     `json:"mentions"`
	ArkData      json.RawMessage        `json:"ark_data"`
	MsgElements  []json.RawMessage      `json:"msg_elements"`
}

func (m *qqGroupMessageData) chatID() string {
	if m == nil {
		return ""
	}
	if m.GroupOpenID != "" {
		return m.GroupOpenID
	}
	return m.GroupID
}

func (m *qqGroupMessageData) mentionsBot() bool {
	if m == nil {
		return false
	}
	for _, mention := range m.Mentions {
		if mention != nil && mention.IsYou {
			return true
		}
	}
	return false
}

func (m *qqGroupMessageData) senderID() string {
	if m == nil || m.Author == nil {
		return ""
	}
	if m.Author.ID != "" {
		return m.Author.ID
	}
	if m.Author.MemberOpenID != "" {
		return m.Author.MemberOpenID
	}
	return m.Author.UserOpenID
}

func (m *qqGroupMessageData) botgoAttachments() []*dto.MessageAttachment {
	if m == nil || len(m.Attachments) == 0 {
		return nil
	}
	out := make([]*dto.MessageAttachment, 0, len(m.Attachments))
	for _, a := range m.Attachments {
		if a == nil {
			continue
		}
		url := a.URL
		filename := a.FileName
		contentType := a.ContentType
		if a.VoiceWavURL != "" {
			url = a.VoiceWavURL
			if filename == "" {
				filename = "voice.wav"
			}
			contentType = "audio/wav"
		}
		out = append(out, &dto.MessageAttachment{
			URL:         url,
			FileName:    filename,
			ContentType: contentType,
			Height:      a.Height,
			Width:       a.Width,
			Size:        int(a.Size),
		})
	}
	return out
}

// dispatchGatewayEvent routes one raw gateway/webhook event to the same
// handlers the previous transport fed: group messages, C2C messages,
// interactions, friend events and lifecycle notifications.
func (c *QQChannel) dispatchGatewayEvent(eventType string, message []byte) error {
	switch dto.EventType(eventType) {
	case dto.EventGroupAtMessageCreate:
		var data qqGroupMessageData
		if err := json.Unmarshal(message, &data); err != nil {
			return fmt.Errorf("qq parse group at message: %w", err)
		}
		return c.handleGroupMessageData(&data, true)
	case eventGroupMessageCreate:
		if !c.receiveAllGroupMessages() {
			return nil
		}
		var data qqGroupMessageData
		if err := json.Unmarshal(message, &data); err != nil {
			return fmt.Errorf("qq parse group message: %w", err)
		}
		return c.handleGroupMessageData(&data, false)
	case dto.EventC2CMessageCreate:
		var data qqC2CMessageData
		if err := json.Unmarshal(message, &data); err != nil {
			return fmt.Errorf("qq parse c2c message: %w", err)
		}
		return c.handleC2CMessageData(&data)
	case dto.EventInteractionCreate:
		return c.handleInteractionRaw(message)
	case dto.EventC2CFriendAdd, dto.EventC2CFriendDel:
		return c.handleC2CFriendRaw(eventType, message)
	default:
		return c.handleLifecycleEventRaw(dto.EventType(eventType), message)
	}
}

// handleGroupMessageData is the shared path for GROUP_AT_MESSAGE_CREATE and
// GROUP_MESSAGE_CREATE.
func (c *QQChannel) handleGroupMessageData(data *qqGroupMessageData, mentioned bool) error {
	if data == nil {
		return nil
	}
	mentioned = mentioned || data.mentionsBot()
	if mentioned && c.isDuplicate(data.ID) {
		return nil
	}

	chatID := data.chatID()
	senderID := data.senderID()
	if senderID == "" {
		logger.WarnC("qq", "Received group message with no sender OpenID")
		return nil
	}
	if chatID == "" {
		logger.WarnC("qq", "Received group message with no group OpenID")
		return nil
	}
	if data.GroupOpenID == "" {
		logger.WarnCF("qq", "Group message has no group_openid; using legacy group_id", map[string]any{
			"group_id": data.GroupID,
		})
	}
	if !c.config.IsGroupAllowed(chatID) {
		logger.WarnCF("qq", "Ignoring group message from a group outside allowed_groups", map[string]any{
			"group_openid": chatID,
		})
		return nil
	}

	sender := bus.SenderInfo{
		Platform:    "qq",
		PlatformID:  senderID,
		CanonicalID: identity.BuildCanonicalID("qq", senderID),
	}
	if data.Author != nil {
		sender.Username = data.Author.Username
		sender.DisplayName = firstNonEmpty(data.Author.MemberNickname, data.Author.Username)
	}
	if !c.IsAllowedSender(sender) {
		return nil
	}

	content := stripQQMentions(strings.TrimSpace(data.Content))
	if content == "" {
		content = qqStructuredFallback(data)
	}

	// AT events always count as a mention. Full-message events rely on the
	// configured group trigger (mention_only / prefixes). Check the trigger
	// before downloading attachments so ignored messages do not create media.
	respond, cleaned := c.ShouldRespondInGroup(mentioned, content)
	if !respond {
		// Record non-triggered group messages without calling isDuplicate or
		// downloading attachments; SQLite deduplicates by message ID.
		if historyContent := qqGroupHistoryContent(content, data.Attachments); historyContent != "" {
			inboundCtx := c.buildGroupInboundContext(chatID, senderID, data, mentioned)
			c.CaptureGroupHistory(chatID, historyContent, nil, inboundCtx, sender)
		}
		return nil
	}
	content = cleaned

	// Do not dedup ignored full messages: the platform may deliver the same
	// message again as GROUP_AT_MESSAGE_CREATE, which must still be processed.
	if !mentioned && c.isDuplicate(data.ID) {
		return nil
	}

	hasVoice, voiceText := qqVoiceASRText(data.Attachments)
	if hasVoice {
		if voiceText == "" {
			c.replyVoiceNotRecognized(c.ctx, chatID, data.ID, "group")
			return nil
		}
		content = appendContent(content, voiceText)
	}

	mediaPaths, attachmentNotes := c.extractInboundAttachments(
		chatID,
		data.ID,
		qqBotgoAttachments(qqNonVoiceAttachments(data.Attachments)),
	)
	for _, note := range attachmentNotes {
		content = appendContent(content, note)
	}
	if content == "" && len(mediaPaths) == 0 {
		logger.DebugC("qq", "Received empty group message with no attachments, ignoring")
		return nil
	}

	logger.InfoCF("qq", "Received group message", map[string]any{
		"sender":       senderID,
		"group":        chatID,
		"group_openid": chatID,
		"mentioned":    mentioned,
		"length":       len(content),
		"media_count":  len(mediaPaths),
	})

	c.recordChatState(chatID, "group", data.ID, newSeqCounter())

	inboundCtx := c.buildGroupInboundContext(chatID, senderID, data, mentioned)

	if len(mediaPaths) == 0 && c.tryHandleMenuCommand(c.ctx, chatID, content) {
		return nil
	}

	c.HandleInboundContext(c.ctx, chatID, content, mediaPaths, inboundCtx, sender)

	return nil
}

func (c *QQChannel) buildGroupInboundContext(
	chatID, senderID string,
	data *qqGroupMessageData,
	mentioned bool,
) bus.InboundContext {
	metadata := map[string]string{
		"account_id": senderID,
		"group_id":   chatID,
	}
	if data.Author != nil && data.Author.MemberRole != "" {
		metadata["member_role"] = data.Author.MemberRole
	}
	return bus.InboundContext{
		Channel:   c.Name(),
		Account:   c.accountID(),
		ChatID:    chatID,
		ChatType:  "group",
		SenderID:  senderID,
		MessageID: data.ID,
		Mentioned: mentioned,
		Raw:       metadata,
	}
}

func qqGroupHistoryContent(content string, attachments []*qqMessageAttachment) string {
	_, voiceText := qqVoiceASRText(attachments)
	if voiceText != "" {
		content = appendContent(content, voiceText)
	}
	for _, att := range qqBotgoAttachments(qqNonVoiceAttachments(attachments)) {
		content = appendContent(content, qqAttachmentNote(att))
	}
	return content
}

var qqMentionPattern = regexp.MustCompile(`<@[^>]+>`)

func stripQQMentions(text string) string {
	return strings.TrimSpace(qqMentionPattern.ReplaceAllString(text, ""))
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

type qqMsgElement struct {
	Content     string         `json:"content"`
	MsgElements []qqMsgElement `json:"msg_elements"`
}

// qqStructuredFallback extracts readable text from card and reference message
// elements when the plain content field is empty.
func qqStructuredFallback(data *qqGroupMessageData) string {
	if data == nil {
		return ""
	}

	var parts []string

	for _, raw := range data.MsgElements {
		var element qqMsgElement
		if err := json.Unmarshal(raw, &element); err != nil {
			continue
		}
		parts = append(parts, qqElementText(element)...)
	}

	if len(data.ArkData) > 0 {
		var ark struct {
			Prompt string         `json:"prompt"`
			Fields map[string]any `json:"fields"`
		}
		if err := json.Unmarshal(data.ArkData, &ark); err == nil {
			if prompt := strings.TrimSpace(ark.Prompt); prompt != "" {
				parts = append(parts, prompt)
			}
			for _, key := range []string{"title", "desc", "description"} {
				if v, ok := ark.Fields[key].(string); ok && strings.TrimSpace(v) != "" {
					parts = append(parts, strings.TrimSpace(v))
				}
			}
		}
	}

	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func qqElementText(element qqMsgElement) []string {
	var parts []string
	if content := strings.TrimSpace(element.Content); content != "" {
		parts = append(parts, content)
	}
	for _, child := range element.MsgElements {
		parts = append(parts, qqElementText(child)...)
	}
	return parts
}
