package matrix

import (
	"context"
	"fmt"
	"html"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/logger"
)

// formatMessageContent builds the m.room.message content for a text body.
// HTML is enabled by default; message_format=plain|text disables it.
func (c *MatrixChannel) formatMessageContent(content string) map[string]any {
	body := map[string]any{
		"msgtype": "m.text",
		"body":    content,
	}
	if c.htmlEnabled() {
		body["format"] = "org.matrix.custom.html"
		body["formatted_body"] = plainToHTML(content)
	}
	return body
}

func (c *MatrixChannel) htmlEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(c.cfg.MessageFormat)) {
	case "plain", "text":
		return false
	default:
		return true
	}
}

func plainToHTML(content string) string {
	escaped := html.EscapeString(content)
	escaped = strings.ReplaceAll(escaped, "\r\n", "\n")
	return strings.ReplaceAll(escaped, "\n", "<br>")
}

func (c *MatrixChannel) sendMediaPart(
	ctx context.Context,
	roomID, threadRoot, localPath string,
	part bus.MediaPart,
) (string, error) {
	filename := strings.TrimSpace(part.Filename)
	if filename == "" {
		filename = filepath.Base(localPath)
	}
	filename = sanitizeFilename(filename)

	contentType := strings.TrimSpace(part.ContentType)
	if contentType == "" {
		contentType = mime.TypeByExtension(filepath.Ext(filename))
	}

	info, err := os.Stat(localPath)
	if err != nil {
		return "", fmt.Errorf("matrix: stat media: %w", err)
	}

	contentURI, err := c.uploadMedia(ctx, localPath, filename, contentType)
	if err != nil {
		return "", err
	}

	msgType := mediaMessageType(part.Type)
	body := map[string]any{
		"msgtype":  msgType,
		"body":     filename,
		"filename": filename,
		"url":      contentURI,
		"info": map[string]any{
			"mimetype": contentType,
			"size":     info.Size(),
		},
	}
	if threadRoot != "" {
		body["m.relates_to"] = map[string]string{
			"rel_type": "m.thread",
			"event_id": threadRoot,
		}
	}

	eventID, err := c.sendRoomEvent(ctx, roomID, "m.room.message", body)
	if err == nil {
		return eventID, nil
	}
	if msgType != "m.image" {
		return "", err
	}

	// Some homeservers reject image events without dimensions; degrade to a
	// generic file so the attachment is still delivered.
	logger.WarnCF(componentName, "Image send failed; falling back to m.file", map[string]any{
		"filename": filename,
		"error":    err.Error(),
	})
	body["msgtype"] = "m.file"
	eventID, fallbackErr := c.sendRoomEvent(ctx, roomID, "m.room.message", body)
	if fallbackErr != nil {
		return "", fallbackErr
	}
	return eventID, nil
}

func mediaMessageType(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "image":
		return "m.image"
	case "audio":
		return "m.audio"
	case "video":
		return "m.video"
	default:
		return "m.file"
	}
}

var _ channels.MediaSender = (*MatrixChannel)(nil)
