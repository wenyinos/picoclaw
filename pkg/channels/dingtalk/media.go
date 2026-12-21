package dingtalk

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/utils"
)

// SendMedia uploads parts to DingTalk and delivers them as an image or file
// message. Images first try a markdown image using the returned media id and
// then fall back to the robot image message; files always use the robot API.
func (c *DingTalkChannel) SendMedia(ctx context.Context, msg bus.OutboundMediaMessage) ([]string, error) {
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}

	for _, part := range msg.Parts {
		if err := c.sendMediaPart(ctx, msg, part); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

func (c *DingTalkChannel) sendMediaPart(
	ctx context.Context,
	msg bus.OutboundMediaMessage,
	part bus.MediaPart,
) error {
	ref := strings.TrimSpace(part.Ref)
	caption := strings.TrimSpace(part.Caption)

	if ref == "" {
		if caption == "" {
			return nil
		}
		_, err := c.Send(ctx, bus.OutboundMessage{
			Channel: "dingtalk",
			ChatID:  msg.ChatID,
			Context: msg.Context,
			Content: caption,
		})
		return err
	}

	data, filename, contentType, err := c.loadMediaPart(ctx, part)
	if err != nil {
		return fmt.Errorf("dingtalk media %q: %v: %w", ref, err, channels.ErrSendFailed)
	}

	// Captions are delivered as a normal message because DingTalk image/file
	// robot messages do not carry text.
	if caption != "" {
		if _, err := c.Send(ctx, bus.OutboundMessage{
			Channel: "dingtalk",
			ChatID:  msg.ChatID,
			Context: msg.Context,
			Content: caption,
		}); err != nil {
			return err
		}
	}

	mediaType := "file"
	if part.Type == "image" || strings.HasPrefix(normalizeDingTalkContentType(contentType), "image/") {
		mediaType = "image"
	}

	mediaID, uploadErr := c.api.uploadMedia(ctx, mediaType, filename, data)
	if uploadErr != nil && mediaType == "image" {
		// Some tenants only accept type=file for image payloads; retry as a
		// plain file so the media is still delivered.
		mediaID, uploadErr = c.api.uploadMedia(ctx, "file", filename, data)
		if uploadErr == nil {
			mediaType = "file"
		}
	}
	if uploadErr != nil {
		return fmt.Errorf("dingtalk media upload %q: %v: %w", filename, uploadErr, channels.ErrSendFailed)
	}

	if mediaType == "image" {
		return c.sendMediaImage(ctx, msg, mediaID, ref)
	}
	return c.sendMediaFile(ctx, msg, mediaID, filename)
}

func (c *DingTalkChannel) sendMediaImage(
	ctx context.Context,
	msg bus.OutboundMediaMessage,
	mediaID, ref string,
) error {
	// Markdown image with media_id works for tenants that resolve media ids in
	// markdown; otherwise the robot image message is attempted below.
	if webhook, ok := c.sessionWebhook(msg.ChatID); ok {
		if err := c.sendWebhookMarkdown(ctx, webhook, fmt.Sprintf("![image](%s)", mediaID)); err == nil {
			return nil
		}
	}

	if !c.robotConfigured() {
		return fmt.Errorf(
			"dingtalk image send requires robot_code when no session webhook accepts the media id: %w",
			channels.ErrSendFailed,
		)
	}

	photoURL := mediaID
	if isHTTPURL(ref) {
		photoURL = ref
	}
	chatType := c.chatTypeFor(msg.ChatID, msg.Context.ChatType)
	if err := c.api.sendRobotMessage(
		ctx,
		c.config.RobotCode,
		msg.ChatID,
		chatType,
		"sampleImageMsg",
		map[string]any{"photoURL": photoURL},
	); err != nil {
		return fmt.Errorf(
			"dingtalk image message failed (DingTalk image messages require a public photo URL): %v: %w",
			err,
			channels.ErrSendFailed,
		)
	}
	return nil
}

func (c *DingTalkChannel) sendMediaFile(
	ctx context.Context,
	msg bus.OutboundMediaMessage,
	mediaID, filename string,
) error {
	if !c.robotConfigured() {
		return fmt.Errorf("dingtalk file send requires robot_code: %w", channels.ErrSendFailed)
	}

	param := map[string]any{
		"mediaId":  mediaID,
		"fileName": filename,
	}
	if fileType := strings.TrimPrefix(strings.ToLower(filepath.Ext(filename)), "."); fileType != "" {
		param["fileType"] = fileType
	}

	chatType := c.chatTypeFor(msg.ChatID, msg.Context.ChatType)
	if err := c.api.sendRobotMessage(
		ctx,
		c.config.RobotCode,
		msg.ChatID,
		chatType,
		"sampleFileMsg",
		param,
	); err != nil {
		return fmt.Errorf("dingtalk file message: %v: %w", err, channels.ErrSendFailed)
	}
	return nil
}

func (c *DingTalkChannel) loadMediaPart(
	ctx context.Context,
	part bus.MediaPart,
) (data []byte, filename, contentType string, err error) {
	ref := strings.TrimSpace(part.Ref)
	filename = sanitizeDingTalkFilename(part.Filename)
	contentType = normalizeDingTalkContentType(part.ContentType)

	switch {
	case ref == "":
		return nil, "", "", fmt.Errorf("empty media ref")

	case strings.HasPrefix(ref, "media://"):
		store := c.GetMediaStore()
		if store == nil {
			return nil, "", "", fmt.Errorf("no media store available")
		}
		localPath, meta, resolveErr := store.ResolveWithMeta(ref)
		if resolveErr != nil {
			return nil, "", "", resolveErr
		}
		if filename == "" {
			filename = sanitizeDingTalkFilename(meta.Filename)
		}
		if contentType == "" {
			contentType = normalizeDingTalkContentType(meta.ContentType)
		}
		if isHTTPURL(localPath) {
			return c.downloadMediaPart(ctx, localPath, filename, contentType)
		}
		return c.readLocalMediaPart(localPath, filename, contentType)

	case isHTTPURL(ref):
		return c.downloadMediaPart(ctx, ref, filename, contentType)

	default:
		return nil, "", "", fmt.Errorf("unsupported outbound media ref: only media:// or http(s):// allowed")
	}
}

func (c *DingTalkChannel) readLocalMediaPart(
	path, filename, contentType string,
) ([]byte, string, string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, "", "", fmt.Errorf("stat media: %w", err)
	}
	if info.IsDir() {
		return nil, "", "", fmt.Errorf("media path is a directory")
	}
	if info.Size() > dingTalkMediaMaxBytes {
		return nil, "", "", fmt.Errorf(
			"media too large (%d bytes, limit %d)",
			info.Size(),
			dingTalkMediaMaxBytes,
		)
	}
	if info.Size() == 0 {
		return nil, "", "", fmt.Errorf("media file is empty")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", "", fmt.Errorf("read media: %w", err)
	}
	if filename == "" {
		filename = sanitizeDingTalkFilename(filepath.Base(path))
	}
	if contentType == "" {
		contentType = detectDingTalkContentType(path, data)
	}
	return data, filename, contentType, nil
}

func (c *DingTalkChannel) downloadMediaPart(
	ctx context.Context,
	resourceURL, filename, contentType string,
) ([]byte, string, string, error) {
	client := c.remoteMediaClient
	if client == nil {
		if err := utils.ValidateSafeHTTPURL(resourceURL, nil, nil); err != nil {
			return nil, "", "", fmt.Errorf("remote media URL rejected: %w", err)
		}
		var err error
		client, err = utils.CreateSafeHTTPClient(utils.SafeHTTPClientOptions{
			Timeout:      60 * time.Second,
			MaxRedirects: 5,
		})
		if err != nil {
			return nil, "", "", fmt.Errorf("create remote media client: %w", err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, resourceURL, nil)
	if err != nil {
		return nil, "", "", fmt.Errorf("create media request: %w", err)
	}
	utils.AllowConfiguredProxyFirstHop(req, client.Transport)
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", "", fmt.Errorf("download media: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", "", fmt.Errorf("download media returned HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, dingTalkMediaMaxBytes+1))
	if err != nil {
		return nil, "", "", fmt.Errorf("read media: %w", err)
	}
	if len(data) > dingTalkMediaMaxBytes {
		return nil, "", "", fmt.Errorf("media too large (limit %d)", dingTalkMediaMaxBytes)
	}
	if len(data) == 0 {
		return nil, "", "", fmt.Errorf("media is empty")
	}

	if filename == "" {
		if parsed, parseErr := url.Parse(resourceURL); parseErr == nil {
			filename = sanitizeDingTalkFilename(filepath.Base(parsed.Path))
		}
	}
	if contentType == "" {
		contentType = normalizeDingTalkContentType(resp.Header.Get("Content-Type"))
	}
	if contentType == "" {
		contentType = detectDingTalkContentType(filename, data)
	}
	return data, filename, contentType, nil
}

func sanitizeDingTalkFilename(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	switch name {
	case ".", "/", "":
		return ""
	default:
		return name
	}
}

func normalizeDingTalkContentType(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if idx := strings.Index(value, ";"); idx >= 0 {
		value = strings.TrimSpace(value[:idx])
	}
	return value
}

func detectDingTalkContentType(filename string, data []byte) string {
	if ext := strings.ToLower(filepath.Ext(filename)); ext != "" {
		if byExt := normalizeDingTalkContentType(mime.TypeByExtension(ext)); byExt != "" {
			return byExt
		}
	}
	if len(data) == 0 {
		return ""
	}
	sample := data
	if len(sample) > 512 {
		sample = sample[:512]
	}
	return normalizeDingTalkContentType(http.DetectContentType(sample))
}

func isHTTPURL(value string) bool {
	return strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://")
}
