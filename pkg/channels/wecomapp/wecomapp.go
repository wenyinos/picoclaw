package wecomapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
)

// maxWeComTextChars is the per-message text budget mandated by the WeCom
// application message API.
const maxWeComTextChars = 2048

// thinkingMessage is sent after an inbound message when SendThinkingMessage is
// enabled. WeCom applications cannot edit messages, so the placeholder has no
// message ID and is never replaced.
const thinkingMessage = "正在思考中..."

// WeComAppChannel is a WeCom self-built application channel. Inbound messages
// arrive over an HTTP callback; replies are pushed through the WeCom API.
type WeComAppChannel struct {
	*channels.BaseChannel

	config *config.WeComAppSettings
	api    *apiClient

	ctx    context.Context
	cancel context.CancelFunc

	replayMu   sync.Mutex
	seenNonces map[string]int64
	seenMsgIDs map[string]int64
}

var (
	_ channels.Channel                 = (*WeComAppChannel)(nil)
	_ channels.WebhookHandler          = (*WeComAppChannel)(nil)
	_ channels.MediaSender             = (*WeComAppChannel)(nil)
	_ channels.CapabilityProvider      = (*WeComAppChannel)(nil)
	_ channels.VoiceCapabilityProvider = (*WeComAppChannel)(nil)
)

// NewWeComAppChannel validates the settings and builds the channel. The
// channel does not perform network calls here; the first API call lazily
// fetches the access token.
func NewWeComAppChannel(
	bc *config.Channel,
	settings *config.WeComAppSettings,
	messageBus *bus.MessageBus,
) (*WeComAppChannel, error) {
	if settings == nil {
		return nil, fmt.Errorf("wecom_app settings are required")
	}
	switch {
	case strings.TrimSpace(settings.CorpID) == "":
		return nil, fmt.Errorf("wecom_app corp_id is required")
	case strings.TrimSpace(settings.AgentID) == "":
		return nil, fmt.Errorf("wecom_app agent_id is required")
	case settings.Secret.String() == "":
		return nil, fmt.Errorf("wecom_app secret is required")
	case settings.Token.String() == "":
		return nil, fmt.Errorf("wecom_app token is required")
	case settings.EncodingAESKey.String() == "":
		return nil, fmt.Errorf("wecom_app encoding_aes_key is required")
	}
	if _, err := decodeEncodingAESKey(settings.EncodingAESKey.String()); err != nil {
		return nil, err
	}

	api, err := newAPIClient(settings)
	if err != nil {
		return nil, err
	}

	name := config.ChannelWeComApp
	var allowFrom []string
	opts := []channels.BaseChannelOption{}
	if bc != nil {
		if bcName := strings.TrimSpace(bc.Name()); bcName != "" {
			name = bcName
		}
		allowFrom = bc.AllowFrom
		if bc.ReasoningChannelID != "" {
			opts = append(opts, channels.WithReasoningChannelID(bc.ReasoningChannelID))
		}
	}

	ch := &WeComAppChannel{
		BaseChannel: channels.NewBaseChannel(name, settings, messageBus, allowFrom, opts...),
		config:      settings,
		api:         api,
		ctx:         context.Background(),
	}
	ch.SetOwner(ch)
	return ch, nil
}

func (c *WeComAppChannel) Start(ctx context.Context) error {
	if c.IsRunning() {
		return nil
	}
	c.ctx, c.cancel = context.WithCancel(ctx)
	c.SetRunning(true)
	logger.InfoCF("wecom_app", "WeCom application channel started", map[string]any{
		"webhook_path": c.WebhookPath(),
	})
	return nil
}

func (c *WeComAppChannel) Stop(_ context.Context) error {
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
	c.SetRunning(false)
	logger.InfoC("wecom_app", "WeCom application channel stopped")
	return nil
}

// Send pushes a text reply. Long messages are split into 2048-character
// segments. Markdown-looking content is sent with msgtype=markdown and falls
// back to plain text when the API rejects it.
func (c *WeComAppChannel) Send(ctx context.Context, msg bus.OutboundMessage) ([]string, error) {
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}
	content := strings.TrimSpace(msg.Content)
	if content == "" {
		return nil, nil
	}
	chatID := strings.TrimSpace(msg.ChatID)
	if chatID == "" {
		return nil, fmt.Errorf("%w: empty chat ID", channels.ErrSendFailed)
	}

	for _, chunk := range channels.SplitMessage(content, maxWeComTextChars) {
		if strings.TrimSpace(chunk) == "" {
			continue
		}
		if err := c.sendTextChunk(ctx, chatID, chunk); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

func (c *WeComAppChannel) sendTextChunk(ctx context.Context, chatID, chunk string) error {
	if looksLikeMarkdown(chunk) {
		err := c.api.sendMessage(ctx, wecomSendMessageRequest{
			ToUser:   chatID,
			MsgType:  "markdown",
			Markdown: &wecomContent{Content: chunk},
		})
		if err == nil {
			return nil
		}
		logger.WarnCF("wecom_app", "Markdown send failed, falling back to text", map[string]any{
			"chat_id": chatID,
			"error":   err.Error(),
		})
	}
	return c.api.sendMessage(ctx, wecomSendMessageRequest{
		ToUser:  chatID,
		MsgType: "text",
		Text:    &wecomContent{Content: chunk},
	})
}

// SendMedia uploads each part as temporary media and then sends the matching
// message type.
func (c *WeComAppChannel) SendMedia(ctx context.Context, msg bus.OutboundMediaMessage) ([]string, error) {
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}
	chatID := strings.TrimSpace(msg.ChatID)
	if chatID == "" {
		return nil, fmt.Errorf("%w: empty chat ID", channels.ErrSendFailed)
	}

	for _, part := range msg.Parts {
		if strings.TrimSpace(part.Ref) == "" {
			if caption := strings.TrimSpace(part.Caption); caption != "" {
				if err := c.sendTextChunk(ctx, chatID, caption); err != nil {
					return nil, err
				}
			}
			continue
		}

		if err := c.sendMediaPart(ctx, chatID, part); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

func (c *WeComAppChannel) sendMediaPart(ctx context.Context, chatID string, part bus.MediaPart) error {
	localPath, filename, contentType, cleanup, err := c.resolveOutboundPart(ctx, part)
	if err != nil {
		return fmt.Errorf("%w: resolve media %q: %v", channels.ErrSendFailed, part.Ref, err)
	}
	defer cleanup()

	info, err := os.Stat(localPath)
	if err != nil {
		return fmt.Errorf("%w: stat media %q: %v", channels.ErrSendFailed, localPath, err)
	}
	if info.Size() == 0 {
		return fmt.Errorf("%w: media %q is empty", channels.ErrSendFailed, filename)
	}
	if limit := c.maxAttachmentBytes(); info.Size() > limit {
		return fmt.Errorf("%w: media %q is %d bytes, limit is %d", channels.ErrSendFailed, filename, info.Size(), limit)
	}

	kind := uploadKindForPart(part, filename, contentType)
	mediaID, err := c.api.uploadMedia(ctx, kind, localPath, filename)
	if err != nil {
		return err
	}
	if err := c.sendUploadedMedia(ctx, chatID, kind, mediaID, filename); err != nil {
		return err
	}

	if caption := strings.TrimSpace(part.Caption); caption != "" {
		return c.sendTextChunk(ctx, chatID, caption)
	}
	return nil
}

func (c *WeComAppChannel) sendUploadedMedia(ctx context.Context, chatID, kind, mediaID, filename string) error {
	payload := wecomSendMessageRequest{
		ToUser:  chatID,
		MsgType: kind,
	}
	switch kind {
	case "image":
		payload.Image = &wecomMediaRef{MediaID: mediaID}
	case "voice":
		payload.Voice = &wecomMediaRef{MediaID: mediaID}
	case "video":
		payload.Video = &wecomVideoBody{
			MediaID: mediaID,
			Title:   truncateBytes(strings.TrimSuffix(filename, filepath.Ext(filename)), 64),
		}
	default:
		payload.File = &wecomMediaRef{MediaID: mediaID}
	}
	return c.api.sendMessage(ctx, payload)
}

// Capabilities declares the runtime feature set used by the dashboard.
func (c *WeComAppChannel) Capabilities() channels.CapabilitySet {
	return channels.CapabilitySet{
		channels.CapabilityMedia:        true,
		channels.CapabilityFile:         true,
		channels.CapabilityImage:        true,
		channels.CapabilityVoice:        true,
		channels.CapabilityGroupHistory: false,
	}
}

// VoiceCapabilities reports ASR/TTS support. Inbound voice messages carry a
// Recognition field; TTS replies are delivered through temporary media.
func (c *WeComAppChannel) VoiceCapabilities() channels.VoiceCapabilities {
	return channels.VoiceCapabilities{ASR: true, TTS: true}
}

func looksLikeMarkdown(content string) bool {
	markers := []string{
		"```", "**", "## ", "### ", "](", "---", "> ", "- [", "* [",
	}
	for _, marker := range markers {
		if strings.Contains(content, marker) {
			return true
		}
	}
	return false
}

func truncateBytes(value string, limit int) string {
	if limit <= 0 || len(value) <= limit {
		return value
	}
	size := 0
	var out strings.Builder
	for _, r := range value {
		width := len(string(r))
		if size+width > limit {
			break
		}
		size += width
		out.WriteRune(r)
	}
	return out.String()
}

func (c *WeComAppChannel) newSenderInfo(senderID string) bus.SenderInfo {
	return bus.SenderInfo{
		Platform:    "wecom_app",
		PlatformID:  senderID,
		CanonicalID: identity.BuildCanonicalID("wecom_app", senderID),
		DisplayName: senderID,
	}
}
