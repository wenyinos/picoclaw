package matrix

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	loginPath       = "/_matrix/client/v3/login"
	syncPath        = "/_matrix/client/v3/sync"
	uploadPath      = "/_matrix/media/v3/upload"
	clientMediaPath = "/_matrix/client/v1/media/download/"
	legacyMediaPath = "/_matrix/media/v3/download/"
)

type matrixError struct {
	ErrCode string `json:"errcode"`
	Error   string `json:"error"`
}

type loginRequest struct {
	Type               string          `json:"type"`
	Identifier         loginIdentifier `json:"identifier"`
	Password           string          `json:"password"`
	DeviceID           string          `json:"device_id,omitempty"`
	InitialDisplayName string          `json:"initial_device_display_name,omitempty"`
}

type loginIdentifier struct {
	Type string `json:"type"`
	User string `json:"user"`
}

type loginResponse struct {
	UserID      string `json:"user_id"`
	AccessToken string `json:"access_token"`
	DeviceID    string `json:"device_id"`
}

// ensureLoggedIn resolves credentials: an access token is used as-is, otherwise
// the channel performs an m.login.password login.
func (c *MatrixChannel) ensureLoggedIn(ctx context.Context) error {
	if token := strings.TrimSpace(c.cfg.AccessToken.String()); token != "" {
		c.accessToken = token
		return nil
	}
	password := c.cfg.Password.String()
	if password == "" {
		return fmt.Errorf("matrix: access_token and password are both empty")
	}
	if strings.TrimSpace(c.cfg.UserID) == "" {
		return fmt.Errorf("matrix: user_id is required for password login")
	}

	req := loginRequest{
		Type: "m.login.password",
		Identifier: loginIdentifier{
			Type: "m.id.user",
			User: c.cfg.UserID,
		},
		Password:           password,
		DeviceID:           c.cfg.DeviceID,
		InitialDisplayName: "PicoClaw",
	}
	var resp loginResponse
	if err := c.doJSON(ctx, http.MethodPost, loginPath, req, &resp); err != nil {
		return fmt.Errorf("matrix login: %w", err)
	}
	if resp.AccessToken == "" {
		return fmt.Errorf("matrix login: homeserver returned an empty access_token")
	}
	c.accessToken = resp.AccessToken
	if resp.UserID != "" {
		c.userID = resp.UserID
	}
	if resp.DeviceID != "" {
		c.deviceID = resp.DeviceID
	}
	return nil
}

func (c *MatrixChannel) syncClient() *http.Client {
	if c.syncHTTPClient != nil {
		return c.syncHTTPClient
	}
	return c.httpClient
}

func (c *MatrixChannel) doJSON(ctx context.Context, method, path string, body, out any) error {
	return c.doJSONWithClient(ctx, c.httpClient, method, path, body, out)
}

func (c *MatrixChannel) doJSONWithClient(ctx context.Context, client *http.Client, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("matrix: marshal request: %w", err)
		}
		reader = bytes.NewReader(payload)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.homeserver+path, reader)
	if err != nil {
		return fmt.Errorf("matrix: build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.accessToken)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("matrix: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return fmt.Errorf("matrix: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return matrixStatusError(method, path, resp.StatusCode, data)
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("matrix: decode response: %w", err)
		}
	}
	return nil
}

func matrixStatusError(method, path string, status int, data []byte) error {
	var me matrixError
	_ = json.Unmarshal(data, &me)
	detail := strings.TrimSpace(me.ErrCode + " " + me.Error)
	if detail == "" {
		detail = strings.TrimSpace(string(data))
	}
	base := fmt.Errorf("matrix: %s %s: HTTP %d: %s", method, path, status, detail)
	switch {
	case status == http.StatusTooManyRequests:
		return fmt.Errorf("%w: %v", channels.ErrRateLimit, base)
	case status >= 500:
		return fmt.Errorf("%w: %v", channels.ErrTemporary, base)
	default:
		return fmt.Errorf("%w: %v", channels.ErrSendFailed, base)
	}
}

func (c *MatrixChannel) syncLoop(ctx context.Context) {
	defer c.wg.Done()
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		err := c.syncOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			logger.WarnCF(componentName, "Sync failed", map[string]any{
				"error": err.Error(),
			})
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if backoff < 30*time.Second {
				backoff *= 2
				if backoff > 30*time.Second {
					backoff = 30 * time.Second
				}
			}
			continue
		}
		backoff = time.Second
	}
}

func (c *MatrixChannel) syncOnce(ctx context.Context) error {
	path := syncPath + "?timeout=30000"
	if since := c.getSince(); since != "" {
		path += "&since=" + url.QueryEscape(since)
	}
	var resp syncResponse
	if err := c.doJSONWithClient(ctx, c.syncClient(), http.MethodGet, path, nil, &resp); err != nil {
		return err
	}
	return c.handleSyncResponse(ctx, &resp)
}

func (c *MatrixChannel) joinRoom(ctx context.Context, roomID string) error {
	path := "/_matrix/client/v3/join/" + url.PathEscape(roomID)
	var resp struct {
		RoomID string `json:"room_id"`
	}
	return c.doJSON(ctx, http.MethodPost, path, struct{}{}, &resp)
}

func (c *MatrixChannel) sendRoomEvent(ctx context.Context, roomID, eventType string, content any) (string, error) {
	if c.e2ee != nil && eventType == "m.room.message" {
		encryptedRoom, err := c.e2ee.IsEncrypted(ctx, roomID)
		if err != nil {
			return "", fmt.Errorf("matrix: check room encryption: %w", err)
		}
		if encryptedRoom {
			if msgType, ok := contentMsgType(content); ok && msgType != "m.text" && msgType != "m.notice" && !contentHasEncryptedFile(content) {
				return "", fmt.Errorf("matrix: encrypted room media requires an encrypted file payload")
			}
			encrypted, isEncrypted, err := c.e2ee.Encrypt(ctx, roomID, content)
			if err != nil {
				return "", fmt.Errorf("matrix: encrypt event: %w", err)
			}
			if !isEncrypted {
				return "", fmt.Errorf("matrix: room encryption state changed while sending")
			}
			eventType = "m.room.encrypted"
			content = encrypted
		}
	}
	path := fmt.Sprintf(
		"/_matrix/client/v3/rooms/%s/send/%s/%s",
		url.PathEscape(roomID),
		eventType,
		url.PathEscape(c.nextTxnID()),
	)
	var resp struct {
		EventID string `json:"event_id"`
	}
	if err := c.doJSON(ctx, http.MethodPut, path, content, &resp); err != nil {
		return "", err
	}
	return resp.EventID, nil
}

func (c *MatrixChannel) sendTextEvent(ctx context.Context, roomID, threadRoot, replyTo, content string) (string, error) {
	body := c.formatMessageContent(content)
	if threadRoot != "" {
		relates := map[string]any{
			"rel_type": "m.thread",
			"event_id": threadRoot,
		}
		if replyTo != "" {
			relates["m.in_reply_to"] = map[string]string{"event_id": replyTo}
		}
		body["m.relates_to"] = relates
	} else if replyTo != "" {
		body["m.relates_to"] = map[string]any{
			"m.in_reply_to": map[string]string{"event_id": replyTo},
		}
	}
	return c.sendRoomEvent(ctx, roomID, "m.room.message", body)
}

func (c *MatrixChannel) setTyping(ctx context.Context, roomID string, typing bool) error {
	path := fmt.Sprintf(
		"/_matrix/client/v3/rooms/%s/typing/%s",
		url.PathEscape(roomID),
		url.PathEscape(c.userID),
	)
	body := map[string]any{"typing": typing}
	if typing {
		body["timeout"] = 30000
	}
	return c.doJSON(ctx, http.MethodPut, path, body, nil)
}

func (c *MatrixChannel) sendReaction(ctx context.Context, roomID, eventID, key string) (string, error) {
	body := map[string]any{
		"m.relates_to": map[string]string{
			"rel_type": "m.annotation",
			"event_id": eventID,
			"key":      key,
		},
	}
	return c.sendRoomEvent(ctx, roomID, "m.reaction", body)
}

func (c *MatrixChannel) redactEvent(ctx context.Context, roomID, eventID, reason string) error {
	path := fmt.Sprintf(
		"/_matrix/client/v3/rooms/%s/redact/%s/%s",
		url.PathEscape(roomID),
		url.PathEscape(eventID),
		url.PathEscape(c.nextTxnID()),
	)
	return c.doJSON(ctx, http.MethodPut, path, map[string]string{"reason": reason}, nil)
}

func (c *MatrixChannel) joinedMembers(ctx context.Context, roomID string) (int, error) {
	path := fmt.Sprintf("/_matrix/client/v3/rooms/%s/joined_members", url.PathEscape(roomID))
	var resp struct {
		Joined map[string]json.RawMessage `json:"joined"`
	}
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return 0, err
	}
	return len(resp.Joined), nil
}

func (c *MatrixChannel) roomEventSender(ctx context.Context, roomID, eventID string) (string, error) {
	path := fmt.Sprintf(
		"/_matrix/client/v3/rooms/%s/event/%s",
		url.PathEscape(roomID),
		url.PathEscape(eventID),
	)
	var resp struct {
		Sender string `json:"sender"`
	}
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return "", err
	}
	return resp.Sender, nil
}

func (c *MatrixChannel) uploadMedia(ctx context.Context, localPath, filename, contentType string) (string, error) {
	info, err := os.Stat(localPath)
	if err != nil {
		return "", fmt.Errorf("matrix: stat media: %w", err)
	}
	file, err := os.Open(localPath)
	if err != nil {
		return "", fmt.Errorf("matrix: open media: %w", err)
	}
	defer file.Close()
	return c.uploadMediaReader(ctx, file, info.Size(), filename, contentType)
}

func (c *MatrixChannel) uploadMediaBytes(ctx context.Context, data []byte, filename, contentType string) (string, error) {
	return c.uploadMediaReader(ctx, bytes.NewReader(data), int64(len(data)), filename, contentType)
}

func (c *MatrixChannel) uploadMediaReader(ctx context.Context, reader io.Reader, size int64, filename, contentType string) (string, error) {
	maxBytes := c.maxAttachmentBytes()
	if size > maxBytes {
		return "", fmt.Errorf("matrix: attachment %s exceeds %d bytes: %w", filename, maxBytes, channels.ErrSendFailed)
	}

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	header := make(textproto.MIMEHeader)
	disposition := `form-data; name="file"`
	if filename != "" {
		disposition += fmt.Sprintf(`; filename="%s"`, escapeQuotes(filename))
	}
	header.Set("Content-Disposition", disposition)
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	part, err := writer.CreatePart(header)
	if err != nil {
		return "", fmt.Errorf("matrix: build upload: %w", err)
	}
	if _, err := io.Copy(part, reader); err != nil {
		return "", fmt.Errorf("matrix: read media: %w", err)
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("matrix: finish upload: %w", err)
	}

	path := uploadPath
	if filename != "" {
		path += "?filename=" + url.QueryEscape(filename)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.homeserver+path, &buf)
	if err != nil {
		return "", fmt.Errorf("matrix: build upload request: %w", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if c.accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.accessToken)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("matrix: upload media: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", fmt.Errorf("matrix: read upload response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", matrixStatusError(http.MethodPost, path, resp.StatusCode, data)
	}
	var out struct {
		ContentURI string `json:"content_uri"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", fmt.Errorf("matrix: decode upload response: %w", err)
	}
	if out.ContentURI == "" {
		return "", fmt.Errorf("matrix: upload returned an empty content_uri")
	}
	return out.ContentURI, nil
}

func (c *MatrixChannel) downloadMedia(ctx context.Context, mxcURI string) ([]byte, string, error) {
	server, mediaID, err := parseMXCURI(mxcURI)
	if err != nil {
		return nil, "", err
	}

	paths := []string{
		clientMediaPath + url.PathEscape(server) + "/" + url.PathEscape(mediaID),
		legacyMediaPath + url.PathEscape(server) + "/" + url.PathEscape(mediaID),
	}
	var lastErr error
	for _, path := range paths {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.homeserver+path, nil)
		if err != nil {
			lastErr = err
			continue
		}
		if c.accessToken != "" {
			req.Header.Set("Authorization", "Bearer "+c.accessToken)
		}
		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, c.maxAttachmentBytes()+1))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = matrixStatusError(http.MethodGet, path, resp.StatusCode, body)
			continue
		}
		if int64(len(body)) > c.maxAttachmentBytes() {
			lastErr = fmt.Errorf("matrix: media exceeds %d bytes", c.maxAttachmentBytes())
			continue
		}
		return body, resp.Header.Get("Content-Type"), nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("matrix: media download failed")
	}
	return nil, "", lastErr
}

func (c *MatrixChannel) maxAttachmentBytes() int64 {
	if c.cfg != nil && c.cfg.MaxAttachmentBytes > 0 {
		return c.cfg.MaxAttachmentBytes
	}
	return defaultMaxAttachmentBytes
}

func parseMXCURI(uri string) (server, mediaID string, err error) {
	uri = strings.TrimSpace(uri)
	if !strings.HasPrefix(uri, "mxc://") {
		return "", "", fmt.Errorf("matrix: unsupported media URI %q", uri)
	}
	rest := strings.TrimPrefix(uri, "mxc://")
	parts := strings.SplitN(rest, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("matrix: malformed media URI %q", uri)
	}
	return parts[0], parts[1], nil
}

func sanitizeFilename(name string) string {
	name = strings.TrimSpace(name)
	if idx := strings.LastIndexAny(name, `/\`); idx >= 0 {
		name = name[idx+1:]
	}
	name = strings.ReplaceAll(name, "\x00", "")
	if name == "" || name == "." || name == ".." {
		return "attachment"
	}
	return name
}

func escapeQuotes(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	return strings.ReplaceAll(value, `"`, `\"`)
}

func mediaTempDir() string {
	return filepath.Join(os.TempDir(), "picoclaw_media")
}

func nowUnixNano() int64 {
	return time.Now().UnixNano()
}

// contentMsgType extracts the Matrix msgtype from a message content value.
func contentMsgType(content any) (string, bool) {
	switch value := content.(type) {
	case map[string]any:
		msgType, _ := value["msgtype"].(string)
		return msgType, msgType != ""
	}
	data, err := json.Marshal(content)
	if err != nil {
		return "", false
	}
	var decoded struct {
		MsgType string `json:"msgtype"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil || decoded.MsgType == "" {
		return "", false
	}
	return decoded.MsgType, true
}
