package matrix

import (
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"maunium.net/go/mautrix/event"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/commands"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/media"
)

type syncResponse struct {
	NextBatch   string `json:"next_batch"`
	AccountData struct {
		Events []matrixEvent `json:"events"`
	} `json:"account_data"`
	Rooms struct {
		Join   map[string]syncJoinedRoom  `json:"join"`
		Invite map[string]syncInvitedRoom `json:"invite"`
	} `json:"rooms"`
}

type syncJoinedRoom struct {
	Timeline struct {
		Events []matrixEvent `json:"events"`
	} `json:"timeline"`
}

type syncInvitedRoom struct {
	InviteState struct {
		Events []matrixEvent `json:"events"`
	} `json:"invite_state"`
}

type matrixEvent struct {
	Type     string          `json:"type"`
	EventID  string          `json:"event_id"`
	Sender   string          `json:"sender"`
	StateKey *string         `json:"state_key,omitempty"`
	Content  json.RawMessage `json:"content"`
}

type messageContent struct {
	MsgType       string                   `json:"msgtype"`
	Body          string                   `json:"body"`
	URL           string                   `json:"url"`
	File          *event.EncryptedFileInfo `json:"file,omitempty"`
	Filename      string                   `json:"filename"`
	Format        string                   `json:"format"`
	FormattedBody string                   `json:"formatted_body"`
	Info          *mediaInfo               `json:"info,omitempty"`
	Mentions      *mentions                `json:"m.mentions,omitempty"`
	RelatesTo     *relatesTo               `json:"m.relates_to,omitempty"`
}

type mediaInfo struct {
	MimeType string `json:"mimetype,omitempty"`
	Size     int64  `json:"size,omitempty"`
	Width    int    `json:"w,omitempty"`
	Height   int    `json:"h,omitempty"`
}

type mentions struct {
	UserIDs []string `json:"user_ids"`
}

type relatesTo struct {
	RelType   string `json:"rel_type"`
	EventID   string `json:"event_id"`
	InReplyTo *struct {
		EventID string `json:"event_id"`
	} `json:"m.in_reply_to,omitempty"`
}

func (c *MatrixChannel) handleSyncResponse(ctx context.Context, resp *syncResponse) error {
	if resp == nil {
		return nil
	}

	for _, event := range resp.AccountData.Events {
		if event.Type != "m.direct" {
			continue
		}
		var mapping map[string][]string
		if err := json.Unmarshal(event.Content, &mapping); err != nil {
			logger.DebugCF(componentName, "Failed to decode m.direct account data", map[string]any{
				"error": err.Error(),
			})
			continue
		}
		for _, rooms := range mapping {
			for _, roomID := range rooms {
				c.markDirectRoom(roomID)
			}
		}
	}

	for roomID := range resp.Rooms.Invite {
		if !c.cfg.JoinOnInvite {
			continue
		}
		if err := c.joinRoom(ctx, roomID); err != nil {
			logger.WarnCF(componentName, "Failed to join invited room", map[string]any{
				"room_id": roomID,
				"error":   err.Error(),
			})
			continue
		}
		logger.InfoCF(componentName, "Joined invited room", map[string]any{
			"room_id": roomID,
		})
	}

	for roomID, room := range resp.Rooms.Join {
		for _, event := range room.Timeline.Events {
			c.handleRoomEvent(ctx, roomID, event)
		}
	}

	if resp.NextBatch != "" {
		c.setSince(resp.NextBatch)
		if err := c.saveSince(resp.NextBatch); err != nil {
			return err
		}
	}
	return nil
}

func (c *MatrixChannel) handleRoomEvent(ctx context.Context, roomID string, event matrixEvent) {
	if event.Type == "m.room.encrypted" {
		if c.e2ee == nil {
			logger.WarnCF(componentName, "Skipping encrypted room event: E2EE is not available", map[string]any{
				"room_id":  roomID,
				"event_id": event.EventID,
			})
			return
		}
		decrypted, ok := c.e2ee.Decrypt(ctx, roomID, event)
		if !ok {
			logger.WarnCF(componentName, "Failed to decrypt room event", map[string]any{
				"room_id":  roomID,
				"event_id": event.EventID,
			})
			return
		}
		event = decrypted
	}
	if event.Type != "m.room.message" {
		return
	}
	if event.Sender == c.userID {
		return
	}
	if event.EventID == "" {
		return
	}

	var content messageContent
	if err := json.Unmarshal(event.Content, &content); err != nil {
		logger.DebugCF(componentName, "Failed to decode message event", map[string]any{
			"room_id":  roomID,
			"event_id": event.EventID,
			"error":    err.Error(),
		})
		return
	}
	if content.RelatesTo != nil && content.RelatesTo.RelType == "m.replace" {
		return
	}

	switch content.MsgType {
	case "m.text", "m.notice", "m.image", "m.file", "m.audio", "m.video":
	default:
		return
	}

	replyTo := ""
	if content.RelatesTo != nil && content.RelatesTo.InReplyTo != nil {
		replyTo = content.RelatesTo.InReplyTo.EventID
	}
	threadRoot := c.threadRootFor(content)

	mentionsBot := c.isMentioned(content)
	direct := c.isDirectRoom(ctx, roomID)
	local := localpart(event.Sender)
	sender := bus.SenderInfo{
		Platform:    "matrix",
		PlatformID:  event.Sender,
		CanonicalID: identity.BuildCanonicalID("matrix", event.Sender),
		Username:    local,
		DisplayName: local,
	}
	if direct {
		if !c.AuthorizeDM(ctx, sender, func(replyCtx context.Context, text string) error {
			_, err := c.sendTextEvent(replyCtx, roomID, threadRoot, event.EventID, text)
			return err
		}) {
			return
		}
	} else {
		if !c.IsAllowedSender(sender) {
			return
		}
		if !c.groupTriggerAllowed(ctx, roomID, content, mentionsBot, replyTo) {
			return
		}
	}

	chatID := roomID
	if threadRoot != "" {
		chatID += threadSuffix + threadRoot
	}

	var body string
	var mediaPaths []string
	switch content.MsgType {
	case "m.text", "m.notice":
		body = content.Body
	default:
		body = mediaAnnotation(content.MsgType, content.Body)
		if content.URL != "" || content.File != nil {
			ref, err := c.downloadMediaToStore(ctx, content, chatID, event.EventID)
			if err != nil {
				logger.WarnCF(componentName, "Failed to download media", map[string]any{
					"room_id":  roomID,
					"event_id": event.EventID,
					"error":    err.Error(),
				})
			} else if ref != "" {
				mediaPaths = append(mediaPaths, ref)
			}
		}
	}

	if strings.TrimSpace(body) == "" && len(mediaPaths) == 0 {
		return
	}

	chatType := "group"
	if direct {
		chatType = "direct"
	}
	raw := map[string]string{
		"room_id":        roomID,
		"event_id":       event.EventID,
		"is_direct":      fmt.Sprintf("%t", direct),
		"sender_user_id": event.Sender,
	}
	if threadRoot != "" {
		raw["thread_root"] = threadRoot
	}

	inboundCtx := bus.InboundContext{
		Channel:          c.Name(),
		ChatID:           chatID,
		ChatType:         chatType,
		TopicID:          threadRoot,
		SenderID:         event.Sender,
		MessageID:        event.EventID,
		Mentioned:        mentionsBot,
		ReplyToMessageID: replyTo,
		Raw:              raw,
	}

	if ctx == nil {
		ctx = context.Background()
	}
	if err := c.HandleInboundContext(ctx, chatID, body, mediaPaths, inboundCtx, sender); err != nil {
		logger.ErrorCF(componentName, "Failed to publish inbound message", map[string]any{
			"room_id":  roomID,
			"event_id": event.EventID,
			"error":    err.Error(),
		})
	}
}

func (c *MatrixChannel) threadRootFor(content messageContent) string {
	if content.RelatesTo != nil && content.RelatesTo.RelType == "m.thread" && content.RelatesTo.EventID != "" {
		return content.RelatesTo.EventID
	}
	// auto mode starts a session per reply chain even when the client did not
	// wrap the message in an explicit m.thread relation.
	if strings.EqualFold(strings.TrimSpace(c.cfg.ThreadsMode), "auto") &&
		content.RelatesTo != nil && content.RelatesTo.InReplyTo != nil {
		return content.RelatesTo.InReplyTo.EventID
	}
	return ""
}

func (c *MatrixChannel) isMentioned(content messageContent) bool {
	if content.Mentions != nil {
		for _, userID := range content.Mentions.UserIDs {
			if userID == c.userID {
				return true
			}
		}
	}
	local := localpart(c.userID)
	if local != "" && strings.Contains(strings.ToLower(content.Body), strings.ToLower(local)) {
		return true
	}
	if c.userID != "" {
		if strings.Contains(content.FormattedBody, c.userID) ||
			strings.Contains(content.FormattedBody, "matrix.to/#/"+c.userID) {
			return true
		}
	}
	return false
}

func (c *MatrixChannel) groupTriggerAllowed(
	ctx context.Context,
	roomID string,
	content messageContent,
	mentioned bool,
	replyTo string,
) bool {
	if mentioned || commands.HasCommandPrefix(content.Body) {
		return true
	}
	if strings.TrimSpace(replyTo) == "" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(c.cfg.TriggerOnReply)) {
	case "any":
		return true
	case "bot-only":
		return c.isBotAuthoredEvent(ctx, roomID, replyTo)
	default:
		return false
	}
}

func (c *MatrixChannel) isBotAuthoredEvent(ctx context.Context, roomID, eventID string) bool {
	if c.wasSentByBot(eventID) {
		return true
	}
	sender, err := c.roomEventSender(ctx, roomID, eventID)
	if err != nil {
		logger.DebugCF(componentName, "Failed to resolve replied event sender", map[string]any{
			"room_id":  roomID,
			"event_id": eventID,
			"error":    err.Error(),
		})
		return false
	}
	return sender == c.userID
}

func (c *MatrixChannel) isDirectRoom(ctx context.Context, roomID string) bool {
	if c.knownDirectRoom(roomID) {
		return true
	}
	if count, ok := c.cachedJoinedCount(roomID); ok {
		return count == 2
	}
	count, err := c.joinedMembers(ctx, roomID)
	if err != nil {
		logger.DebugCF(componentName, "Failed to resolve joined members; treating room as group", map[string]any{
			"room_id": roomID,
			"error":   err.Error(),
		})
		return false
	}
	c.cacheJoinedCount(roomID, count)
	return count == 2
}

func (c *MatrixChannel) downloadMediaToStore(
	ctx context.Context,
	content messageContent,
	chatID, eventID string,
) (string, error) {
	mediaURL := content.URL
	if content.File != nil {
		if content.File.URL == "" {
			return "", fmt.Errorf("matrix: encrypted media is missing its URL")
		}
		mediaURL = string(content.File.URL)
	}
	if mediaURL == "" {
		return "", fmt.Errorf("matrix: media is missing its URL")
	}

	data, contentType, err := c.downloadMedia(ctx, mediaURL)
	if err != nil {
		return "", err
	}
	if content.File != nil {
		data, err = decryptMediaData(data, content.File)
		if err != nil {
			return "", err
		}
	}

	filename := sanitizeFilename(content.Body)
	if filename == "attachment" && content.Filename != "" {
		filename = sanitizeFilename(content.Filename)
	}
	if content.Info != nil && content.Info.MimeType != "" {
		contentType = content.Info.MimeType
	} else if contentType == "" || strings.EqualFold(contentType, "application/octet-stream") {
		if inferred := mime.TypeByExtension(filepath.Ext(filename)); inferred != "" {
			contentType = inferred
		}
	}

	dir := mediaTempDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("matrix: create media dir: %w", err)
	}
	file, err := os.CreateTemp(dir, "matrix-*")
	if err != nil {
		return "", fmt.Errorf("matrix: create media file: %w", err)
	}
	path := file.Name()
	if _, err := file.Write(data); err != nil {
		file.Close()
		os.Remove(path)
		return "", fmt.Errorf("matrix: write media file: %w", err)
	}
	if err := file.Close(); err != nil {
		os.Remove(path)
		return "", fmt.Errorf("matrix: close media file: %w", err)
	}

	store := c.GetMediaStore()
	if store == nil {
		return path, nil
	}
	ref, err := store.Store(path, media.MediaMeta{
		Filename:      filename,
		ContentType:   contentType,
		Source:        "matrix",
		CleanupPolicy: media.CleanupPolicyDeleteOnCleanup,
	}, channels.BuildMediaScope(c.Name(), chatID, eventID))
	if err != nil {
		return path, nil
	}
	return ref, nil
}

func mediaAnnotation(msgType, body string) string {
	kind := strings.TrimPrefix(msgType, "m.")
	name := sanitizeFilename(body)
	if name == "" || name == "attachment" {
		return "[" + kind + "]"
	}
	return "[" + kind + "] " + name
}

func localpart(userID string) string {
	userID = strings.TrimPrefix(strings.TrimSpace(userID), "@")
	if idx := strings.Index(userID, ":"); idx >= 0 {
		userID = userID[:idx]
	}
	return userID
}
