package qq

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/tencent-connect/botgo/dto"
	"github.com/tencent-connect/botgo/event"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const qqVoiceUnrecognizedReply = "没听清，再说一遍"

// qqC2CMessageData mirrors the official C2C event so attachments expose
// voice_wav_url and asr_refer_text, which botgo v0.2.1 does not map.
type qqC2CMessageData struct {
	ID           string                 `json:"id"`
	Author       *qqMessageAuthor       `json:"author"`
	Content      string                 `json:"content"`
	Timestamp    string                 `json:"timestamp"`
	MessageType  int                    `json:"message_type"`
	MessageScene *qqMessageScene        `json:"message_scene"`
	Attachments  []*qqMessageAttachment `json:"attachments"`
	ArkData      json.RawMessage        `json:"ark_data"`
	MsgElements  []json.RawMessage      `json:"msg_elements"`
}

func (m *qqC2CMessageData) senderID() string {
	if m == nil || m.Author == nil {
		return ""
	}
	if m.Author.ID != "" {
		return m.Author.ID
	}
	if m.Author.UserOpenID != "" {
		return m.Author.UserOpenID
	}
	return m.Author.MemberOpenID
}

func qqVoiceASRText(attachments []*qqMessageAttachment) (bool, string) {
	hasVoice := false
	text := ""
	for _, attachment := range attachments {
		if attachment == nil || !strings.EqualFold(strings.TrimSpace(attachment.ContentType), "voice") {
			continue
		}
		hasVoice = true
		if text == "" {
			text = strings.TrimSpace(attachment.ASRReferText)
		}
	}
	return hasVoice, text
}

func qqNonVoiceAttachments(attachments []*qqMessageAttachment) []*qqMessageAttachment {
	out := make([]*qqMessageAttachment, 0, len(attachments))
	for _, attachment := range attachments {
		if attachment == nil {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(attachment.ContentType), "voice") {
			continue
		}
		out = append(out, attachment)
	}
	return out
}

func qqBotgoAttachments(attachments []*qqMessageAttachment) []*dto.MessageAttachment {
	if len(attachments) == 0 {
		return nil
	}
	out := make([]*dto.MessageAttachment, 0, len(attachments))
	for _, attachment := range attachments {
		if attachment == nil {
			continue
		}
		url := attachment.URL
		filename := attachment.FileName
		contentType := attachment.ContentType
		if attachment.VoiceWavURL != "" {
			url = attachment.VoiceWavURL
			if filename == "" {
				filename = "voice.wav"
			}
			contentType = "audio/wav"
		}
		out = append(out, &dto.MessageAttachment{
			URL:         url,
			FileName:    filename,
			ContentType: contentType,
			Height:      attachment.Height,
			Width:       attachment.Width,
			Size:        int(attachment.Size),
		})
	}
	return out
}

func (c *QQChannel) registerC2CRawHandler() {
	event.RegisterHandler(dto.WSDispatchEvent, dto.EventC2CMessageCreate,
		func(_ *dto.WSPayload, message []byte) error {
			var data qqC2CMessageData
			if err := event.ParseData(message, &data); err != nil {
				return fmt.Errorf("qq parse c2c message: %w", err)
			}
			return c.handleC2CMessageData(&data)
		})
}

func (c *QQChannel) handleC2CMessageData(data *qqC2CMessageData) error {
	if data == nil {
		return nil
	}
	if c.isDuplicate(data.ID) {
		return nil
	}

	senderID := data.senderID()
	if senderID == "" {
		logger.WarnC("qq", "Received message with no sender ID")
		return nil
	}

	sender := bus.SenderInfo{
		Platform:    "qq",
		PlatformID:  senderID,
		CanonicalID: identity.BuildCanonicalID("qq", senderID),
	}
	if data.Author != nil {
		sender.Username = data.Author.Username
		sender.DisplayName = firstNonEmpty(data.Author.Username, data.Author.MemberNickname)
	}
	if !c.IsAllowedSender(sender) {
		return nil
	}

	content := strings.TrimSpace(data.Content)
	hasVoice, voiceText := qqVoiceASRText(data.Attachments)
	if hasVoice {
		if voiceText == "" {
			c.replyVoiceNotRecognized(c.ctx, senderID, data.ID, "direct")
			return nil
		}
		content = appendContent(content, voiceText)
	}

	mediaPaths, attachmentNotes := c.extractInboundAttachments(
		senderID,
		data.ID,
		qqBotgoAttachments(qqNonVoiceAttachments(data.Attachments)),
	)
	for _, note := range attachmentNotes {
		content = appendContent(content, note)
	}
	if content == "" && len(mediaPaths) == 0 {
		logger.DebugC("qq", "Received empty C2C message with no attachments, ignoring")
		return nil
	}

	logger.InfoCF("qq", "Received C2C message", map[string]any{
		"sender":      senderID,
		"length":      len(content),
		"media_count": len(mediaPaths),
	})

	c.chatType.Store(senderID, "direct")
	c.lastMsgID.Store(senderID, data.ID)
	c.lastEventID.Delete(senderID)
	c.msgSeqCounters.Store(senderID, new(atomic.Uint64))

	metadata := map[string]string{
		"account_id": senderID,
	}
	inboundCtx := bus.InboundContext{
		Channel:   c.Name(),
		Account:   c.accountID(),
		ChatID:    senderID,
		ChatType:  "direct",
		SenderID:  senderID,
		MessageID: data.ID,
		Raw:       metadata,
	}
	c.HandleInboundContext(c.ctx, senderID, content, mediaPaths, inboundCtx, sender)
	return nil
}

func (c *QQChannel) replyVoiceNotRecognized(
	ctx context.Context,
	chatID,
	messageID,
	chatKind string,
) {
	c.chatType.Store(chatID, chatKind)
	c.lastMsgID.Store(chatID, messageID)
	c.lastEventID.Delete(chatID)
	c.msgSeqCounters.Store(chatID, new(atomic.Uint64))

	_, err := c.Send(ctx, bus.OutboundMessage{
		Channel: c.Name(),
		ChatID:  chatID,
		Context: bus.NewOutboundContext(c.Name(), chatID, messageID),
		Content: qqVoiceUnrecognizedReply,
	})
	if err != nil {
		logger.WarnCF("qq", "Failed to send voice recognition prompt", map[string]any{
			"chat_id": chatID,
			"error":   err.Error(),
		})
	}
}
