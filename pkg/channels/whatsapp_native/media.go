//go:build whatsapp_native

package whatsapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/media"
)

// Capabilities declares the native WhatsApp feature set for the dashboard.
func (c *WhatsAppNativeChannel) Capabilities() channels.CapabilitySet {
	return channels.CapabilitySet{
		channels.CapabilityMessageEdit:  true,
		channels.CapabilityTyping:       true,
		channels.CapabilityMedia:        true,
		channels.CapabilityFile:         true,
		channels.CapabilityImage:        true,
		channels.CapabilityVoice:        true,
		channels.CapabilityGroupHistory: true,
	}
}

// StartTyping sends a composing presence and returns an idempotent stop func.
func (c *WhatsAppNativeChannel) StartTyping(ctx context.Context, chatID string) (func(), error) {
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil || !client.IsConnected() {
		return nil, fmt.Errorf("whatsapp connection not established")
	}
	jid, err := parseJID(chatID)
	if err != nil {
		return nil, err
	}
	if err := client.SendChatPresence(ctx, jid, types.ChatPresenceComposing, types.ChatPresenceMediaText); err != nil {
		return nil, err
	}
	stopped := false
	return func() {
		if stopped {
			return
		}
		stopped = true
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = client.SendChatPresence(stopCtx, jid, types.ChatPresencePaused, types.ChatPresenceMediaText)
	}, nil
}

// EditMessage edits a previously sent message in place.
func (c *WhatsAppNativeChannel) EditMessage(ctx context.Context, chatID, messageID, content string) error {
	if !c.IsRunning() {
		return channels.ErrNotRunning
	}
	// WhatsApp does not reliably apply edits in the LID self-chat; callers must
	// send a new message so the placeholder is not left on stale content.
	if isWhatsAppLIDSelfChat(chatID, c.ownLID()) {
		return fmt.Errorf("whatsapp: message editing is not supported in LID self-chat")
	}
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil || !client.IsConnected() {
		return fmt.Errorf("whatsapp connection not established")
	}
	to, err := parseJID(chatID)
	if err != nil {
		return err
	}
	edit := client.BuildEdit(to, types.MessageID(messageID), &waE2E.Message{
		Conversation: proto.String(content),
	})
	_, err = client.SendMessage(ctx, to, edit)
	return err
}

// SendMedia uploads and sends image/video/audio/document parts.
func (c *WhatsAppNativeChannel) SendMedia(ctx context.Context, msg bus.OutboundMediaMessage) ([]string, error) {
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}
	if c.mediaStore == nil {
		return nil, fmt.Errorf("media store not configured")
	}
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil || !client.IsConnected() {
		return nil, fmt.Errorf("whatsapp connection not established")
	}
	to, err := parseJID(msg.ChatID)
	if err != nil {
		return nil, err
	}

	var ids []string
	for _, part := range msg.Parts {
		localPath, meta, resolveErr := c.mediaStore.ResolveWithMeta(part.Ref)
		if resolveErr != nil {
			return ids, fmt.Errorf("resolve media ref %s: %w", part.Ref, resolveErr)
		}
		data, readErr := os.ReadFile(localPath)
		if readErr != nil {
			return ids, fmt.Errorf("read media %s: %w", localPath, readErr)
		}
		mediaType := whatsmeow.MediaDocument
		switch strings.ToLower(part.Type) {
		case "image":
			mediaType = whatsmeow.MediaImage
		case "video":
			mediaType = whatsmeow.MediaVideo
		case "audio":
			mediaType = whatsmeow.MediaAudio
		}
		upload, uploadErr := client.Upload(ctx, data, mediaType)
		if uploadErr != nil {
			return ids, fmt.Errorf("upload media: %w", uploadErr)
		}
		fileName := part.Filename
		if fileName == "" {
			fileName = meta.Filename
		}
		if fileName == "" {
			fileName = filepath.Base(localPath)
		}
		mimeType := part.ContentType
		if mimeType == "" {
			mimeType = meta.ContentType
		}
		caption := part.Caption

		waMsg := buildWhatsAppMediaMessage(mediaType, upload, fileName, mimeType, caption)
		resp, sendErr := client.SendMessage(ctx, to, waMsg)
		if sendErr != nil {
			return ids, fmt.Errorf("send media: %w", sendErr)
		}
		if resp.ID != "" {
			ids = append(ids, string(resp.ID))
			c.recordSentMessage(string(resp.ID))
		}
	}
	return ids, nil
}

func buildWhatsAppMediaMessage(
	mediaType whatsmeow.MediaType,
	upload whatsmeow.UploadResponse,
	fileName, mimeType, caption string,
) *waE2E.Message {
	switch mediaType {
	case whatsmeow.MediaImage:
		return &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
			URL:           proto.String(upload.URL),
			DirectPath:    proto.String(upload.DirectPath),
			MediaKey:      upload.MediaKey,
			FileSHA256:    upload.FileSHA256,
			FileEncSHA256: upload.FileEncSHA256,
			FileLength:    proto.Uint64(upload.FileLength),
			Mimetype:      proto.String(mimeType),
			Caption:       proto.String(caption),
		}}
	case whatsmeow.MediaVideo:
		return &waE2E.Message{VideoMessage: &waE2E.VideoMessage{
			URL:           proto.String(upload.URL),
			DirectPath:    proto.String(upload.DirectPath),
			MediaKey:      upload.MediaKey,
			FileSHA256:    upload.FileSHA256,
			FileEncSHA256: upload.FileEncSHA256,
			FileLength:    proto.Uint64(upload.FileLength),
			Mimetype:      proto.String(mimeType),
			Caption:       proto.String(caption),
		}}
	case whatsmeow.MediaAudio:
		return &waE2E.Message{AudioMessage: &waE2E.AudioMessage{
			URL:           proto.String(upload.URL),
			DirectPath:    proto.String(upload.DirectPath),
			MediaKey:      upload.MediaKey,
			FileSHA256:    upload.FileSHA256,
			FileEncSHA256: upload.FileEncSHA256,
			FileLength:    proto.Uint64(upload.FileLength),
			Mimetype:      proto.String(mimeType),
		}}
	default:
		return &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{
			URL:           proto.String(upload.URL),
			DirectPath:    proto.String(upload.DirectPath),
			MediaKey:      upload.MediaKey,
			FileSHA256:    upload.FileSHA256,
			FileEncSHA256: upload.FileEncSHA256,
			FileLength:    proto.Uint64(upload.FileLength),
			Mimetype:      proto.String(mimeType),
			FileName:      proto.String(fileName),
			Title:         proto.String(fileName),
			Caption:       proto.String(caption),
		}}
	}
}

// downloadInboundMedia stores supported inbound media in the media store and
// returns refs plus a placeholder for text-only model input.
func (c *WhatsAppNativeChannel) downloadInboundMedia(msg *waE2E.Message, chatID, messageID string) ([]string, string) {
	if c.mediaStore == nil || msg == nil {
		return nil, ""
	}
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil {
		return nil, ""
	}

	var downloadable whatsmeow.DownloadableMessage
	placeholder := ""
	mimeType := ""
	fileName := ""
	switch {
	case msg.GetImageMessage() != nil:
		downloadable = msg.GetImageMessage()
		placeholder = "[image]"
		mimeType = msg.GetImageMessage().GetMimetype()
	case msg.GetVideoMessage() != nil:
		downloadable = msg.GetVideoMessage()
		placeholder = "[video]"
		mimeType = msg.GetVideoMessage().GetMimetype()
	case msg.GetAudioMessage() != nil:
		downloadable = msg.GetAudioMessage()
		placeholder = "[voice]"
		mimeType = msg.GetAudioMessage().GetMimetype()
	case msg.GetDocumentMessage() != nil:
		downloadable = msg.GetDocumentMessage()
		placeholder = "[file]"
		mimeType = msg.GetDocumentMessage().GetMimetype()
		fileName = msg.GetDocumentMessage().GetFileName()
	case msg.GetStickerMessage() != nil:
		downloadable = msg.GetStickerMessage()
		placeholder = "[image]"
		mimeType = msg.GetStickerMessage().GetMimetype()
	default:
		return nil, ""
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	data, err := client.Download(ctx, downloadable)
	if err != nil {
		logger.WarnCF("whatsapp", "Failed to download inbound media", map[string]any{
			"chat_id": chatID,
			"error":   err.Error(),
		})
		return nil, placeholder
	}
	if c.config != nil && c.config.MaxAttachmentBytes > 0 && int64(len(data)) > c.config.MaxAttachmentBytes {
		logger.WarnCF("whatsapp", "Inbound media exceeds configured limit", map[string]any{
			"chat_id": chatID,
			"size":    len(data),
		})
		return nil, placeholder
	}
	tmp, err := os.CreateTemp("", "whatsapp-inbound-*")
	if err != nil {
		return nil, placeholder
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return nil, placeholder
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return nil, placeholder
	}
	ref, storeErr := c.mediaStore.Store(tmp.Name(), media.MediaMeta{
		Filename:      fileName,
		ContentType:   mimeType,
		Source:        "whatsapp",
		CleanupPolicy: media.CleanupPolicyDeleteOnCleanup,
	}, channels.BuildMediaScope("whatsapp", chatID, messageID))
	if storeErr != nil {
		os.Remove(tmp.Name())
		return nil, placeholder
	}
	return []string{ref}, placeholder
}
