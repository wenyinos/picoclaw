package dingtalk

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/utils"
)

const (
	dingTalkAPIBaseURL  = "https://api.dingtalk.com"
	dingTalkOAPIBaseURL = "https://oapi.dingtalk.com"
	// dingTalkMediaMaxBytes is the DingTalk media upload limit for images and
	// files. Larger parts are rejected before uploading.
	dingTalkMediaMaxBytes = 20 << 20
	dingTalkHTTPTimeout   = 15 * time.Second
	// dingTalkTokenSafetyMargin refreshes the cached token slightly before the
	// platform reports it as expired.
	dingTalkTokenSafetyMargin = time.Minute
	dingTalkCardBasePath      = "/v1.0/aiInteraction/cards"
)

// apiClient wraps the DingTalk HTTP APIs used for access tokens, media uploads,
// AI cards and robot messages. Base URLs are fields so tests can point them at
// an httptest server.
type apiClient struct {
	httpClient   *http.Client
	baseURL      string
	oapiBaseURL  string
	clientID     string
	clientSecret string
	now          func() time.Time

	mu        sync.Mutex
	token     string
	expiresAt time.Time
}

func newAPIClient(clientID, clientSecret string) *apiClient {
	return &apiClient{
		httpClient:   &http.Client{Timeout: dingTalkHTTPTimeout},
		baseURL:      dingTalkAPIBaseURL,
		oapiBaseURL:  dingTalkOAPIBaseURL,
		clientID:     clientID,
		clientSecret: clientSecret,
		now:          time.Now,
	}
}

func (a *apiClient) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

// accessToken returns a cached app access token, refreshing it when expired.
// The mutex is held across the HTTP call to avoid a token stampede.
func (a *apiClient) accessToken(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	now := a.clock()
	if a.token != "" && now.Before(a.expiresAt) {
		return a.token, nil
	}

	query := url.Values{}
	query.Set("appkey", a.clientID)
	query.Set("appsecret", a.clientSecret)
	endpoint := a.oapiBaseURL + "/gettoken?" + query.Encode()

	body, status, err := a.doRequest(ctx, http.MethodGet, endpoint, "", nil, "")
	if err != nil {
		return "", fmt.Errorf("dingtalk gettoken: %s", utils.SanitizeErrorForLog(err))
	}

	var resp struct {
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("dingtalk gettoken: HTTP %d: %s", status, truncateBody(body))
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", fmt.Errorf("dingtalk gettoken: decode response: %w", err)
	}
	if resp.ErrCode != 0 {
		return "", fmt.Errorf("dingtalk gettoken: errcode=%d errmsg=%s", resp.ErrCode, resp.ErrMsg)
	}
	if strings.TrimSpace(resp.AccessToken) == "" {
		return "", fmt.Errorf("dingtalk gettoken: empty access_token")
	}

	ttl := time.Duration(resp.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	ttl -= dingTalkTokenSafetyMargin
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	a.token = resp.AccessToken
	a.expiresAt = now.Add(ttl)
	return a.token, nil
}

// uploadMedia uploads bytes as an image or file and returns the media_id.
func (a *apiClient) uploadMedia(
	ctx context.Context,
	mediaType, filename string,
	data []byte,
) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("dingtalk media upload: empty file")
	}
	if len(data) > dingTalkMediaMaxBytes {
		return "", fmt.Errorf(
			"dingtalk media upload: file too large (%d bytes, limit %d)",
			len(data),
			dingTalkMediaMaxBytes,
		)
	}
	if mediaType != "image" && mediaType != "voice" && mediaType != "video" {
		mediaType = "file"
	}
	if strings.TrimSpace(filename) == "" {
		filename = "media"
	}

	token, err := a.accessToken(ctx)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("media", filename)
	if err != nil {
		return "", fmt.Errorf("dingtalk media upload: build form: %w", err)
	}
	if _, err := part.Write(data); err != nil {
		return "", fmt.Errorf("dingtalk media upload: write form: %w", err)
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("dingtalk media upload: close form: %w", err)
	}

	endpoint := fmt.Sprintf(
		"%s/media/upload?access_token=%s&type=%s",
		a.oapiBaseURL,
		url.QueryEscape(token),
		url.QueryEscape(mediaType),
	)
	body, status, err := a.doRequest(ctx, http.MethodPost, endpoint, "", &buf, writer.FormDataContentType())
	if err != nil {
		return "", fmt.Errorf("dingtalk media upload: %s", utils.SanitizeErrorForLog(err))
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("dingtalk media upload: HTTP %d: %s", status, truncateBody(body))
	}

	var resp struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
		MediaID string `json:"media_id"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", fmt.Errorf("dingtalk media upload: decode response: %w", err)
	}
	if resp.ErrCode != 0 {
		return "", fmt.Errorf("dingtalk media upload: errcode=%d errmsg=%s", resp.ErrCode, resp.ErrMsg)
	}
	if strings.TrimSpace(resp.MediaID) == "" {
		return "", fmt.Errorf("dingtalk media upload: empty media_id")
	}
	return resp.MediaID, nil
}

type cardParamMap struct {
	CardParamMap map[string]string `json:"cardParamMap"`
}

type cardCreateRequest struct {
	CardTemplateID     string       `json:"cardTemplateId"`
	OutTrackID         string       `json:"outTrackId"`
	RobotCode          string       `json:"robotCode,omitempty"`
	OpenConversationID string       `json:"openConversationId,omitempty"`
	CardData           cardParamMap `json:"cardData"`
	CallbackType       string       `json:"callbackType,omitempty"`
}

type cardUpdateRequest struct {
	CardData          cardParamMap   `json:"cardData"`
	CardUpdateOptions map[string]any `json:"cardUpdateOptions,omitempty"`
}

// createCard creates an AI streaming card and returns its card ID.
func (a *apiClient) createCard(ctx context.Context, req cardCreateRequest) (string, error) {
	token, err := a.accessToken(ctx)
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return "", fmt.Errorf("dingtalk card create: encode request: %w", err)
	}

	body, status, err := a.doRequest(
		ctx,
		http.MethodPost,
		a.baseURL+dingTalkCardBasePath,
		token,
		bytes.NewReader(payload),
		"application/json",
	)
	if err != nil {
		return "", fmt.Errorf("dingtalk card create: %w", err)
	}
	if err := apiErrorFromBody("card create", status, body); err != nil {
		return "", err
	}

	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil {
		return "", fmt.Errorf("dingtalk card create: decode response: %w", err)
	}
	cardID := cardIDFromResponse(decoded)
	if cardID == "" {
		return "", fmt.Errorf("dingtalk card create: response missing card id")
	}
	return cardID, nil
}

// updateCard replaces the card content. A non-nil error means the caller must
// fall back to a normal text/webhook reply.
func (a *apiClient) updateCard(ctx context.Context, cardID, title, content string) error {
	token, err := a.accessToken(ctx)
	if err != nil {
		return err
	}
	req := cardUpdateRequest{
		CardData: cardParamMap{CardParamMap: map[string]string{
			"title":   title,
			"content": content,
		}},
		CardUpdateOptions: map[string]any{"updateCardDataByKey": true},
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("dingtalk card update: encode request: %w", err)
	}

	endpoint := a.baseURL + dingTalkCardBasePath + "/" + url.PathEscape(cardID)
	body, status, err := a.doRequest(
		ctx,
		http.MethodPut,
		endpoint,
		token,
		bytes.NewReader(payload),
		"application/json",
	)
	if err != nil {
		return fmt.Errorf("dingtalk card update: %w", err)
	}
	return apiErrorFromBody("card update", status, body)
}

// sendRobotMessage sends a robot message to a group or a direct chat.
// msgParam is marshalled to a JSON string because that is what the DingTalk
// robot API expects.
func (a *apiClient) sendRobotMessage(
	ctx context.Context,
	robotCode, chatID, chatType, msgKey string,
	msgParam map[string]any,
) error {
	if strings.TrimSpace(robotCode) == "" {
		return fmt.Errorf("dingtalk robot message: robot_code is required")
	}
	if strings.TrimSpace(chatID) == "" {
		return fmt.Errorf("dingtalk robot message: chat id is required")
	}

	token, err := a.accessToken(ctx)
	if err != nil {
		return err
	}

	paramJSON, err := json.Marshal(msgParam)
	if err != nil {
		return fmt.Errorf("dingtalk robot message: encode msgParam: %w", err)
	}

	endpoint := a.baseURL + "/v1.0/robot/groupMessages/send"
	payload := map[string]any{
		"robotCode":          robotCode,
		"openConversationId": chatID,
		"msgKey":             msgKey,
		"msgParam":           string(paramJSON),
	}
	if chatType != "group" {
		endpoint = a.baseURL + "/v1.0/robot/oToMessages/batchSend"
		payload = map[string]any{
			"robotCode": robotCode,
			"userIds":   []string{chatID},
			"msgKey":    msgKey,
			"msgParam":  string(paramJSON),
		}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("dingtalk robot message: encode request: %w", err)
	}

	respBody, status, err := a.doRequest(
		ctx,
		http.MethodPost,
		endpoint,
		token,
		bytes.NewReader(body),
		"application/json",
	)
	if err != nil {
		return fmt.Errorf("dingtalk robot message: %w", err)
	}
	return apiErrorFromBody("robot message", status, respBody)
}

func (a *apiClient) doRequest(
	ctx context.Context,
	method, endpoint, token string,
	body io.Reader,
	contentType string,
) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, 0, fmt.Errorf("%s", utils.SanitizeErrorForLog(err))
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("x-acs-dingtalk-access-token", token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("%s", utils.SanitizeErrorForLog(err))
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return data, resp.StatusCode, nil
}

// apiErrorFromBody returns an error when the HTTP status or DingTalk response
// code indicates a failure. A successful body may carry no code at all.
func apiErrorFromBody(op string, status int, body []byte) error {
	var decoded map[string]any
	_ = json.Unmarshal(body, &decoded)

	code := jsonString(decoded["code"])
	message := jsonString(decoded["message"])
	if message == "" {
		message = jsonString(decoded["errmsg"])
	}
	if code != "" && code != "0" && !strings.EqualFold(code, "success") {
		return fmt.Errorf("dingtalk %s: code=%s message=%s", op, code, message)
	}
	if errcode := jsonInt(decoded["errcode"]); errcode != 0 {
		return fmt.Errorf("dingtalk %s: errcode=%d message=%s", op, errcode, message)
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("dingtalk %s: HTTP %d: %s", op, status, truncateBody(body))
	}
	return nil
}

func cardIDFromResponse(decoded map[string]any) string {
	candidates := []any{decoded["cardId"], decoded["card_id"]}
	for _, key := range []string{"result", "data"} {
		if nested, ok := decoded[key].(map[string]any); ok {
			candidates = append(candidates, nested["cardId"], nested["card_id"])
		}
	}
	for _, candidate := range candidates {
		if id, ok := candidate.(string); ok && strings.TrimSpace(id) != "" {
			return id
		}
	}
	return ""
}

func jsonString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case fmt.Stringer:
		return typed.String()
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return ""
	}
}

func jsonInt(value any) int {
	switch typed := value.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	case json.Number:
		parsed, err := typed.Int64()
		if err == nil {
			return int(parsed)
		}
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		if err == nil {
			return parsed
		}
	}
	return 0
}

func truncateBody(body []byte) string {
	const limit = 512
	text := strings.TrimSpace(string(body))
	if len(text) > limit {
		return text[:limit] + "..."
	}
	return text
}

func randomID() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(raw[:])
}
