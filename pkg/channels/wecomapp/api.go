package wecomapp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/utils"
)

const (
	defaultAPIBaseURL     = "https://qyapi.weixin.qq.com"
	defaultTokenTTL       = 7200 * time.Second
	tokenRefreshSkew      = 5 * time.Minute
	apiRequestTimeout     = 30 * time.Second
	maxWeComAPIErrorBody  = 4 << 10
	maxWeComDownloadBytes = 20 << 20
)

// wecomAPIError carries a WeCom errcode/errmsg pair.
type wecomAPIError struct {
	op      string
	code    int
	message string
}

func (e *wecomAPIError) Error() string {
	return fmt.Sprintf("wecom %s: errcode=%d errmsg=%s", e.op, e.code, e.message)
}

// Unwrap maps WeCom error codes onto the channel retry semantics used by the
// manager.
func (e *wecomAPIError) Unwrap() error {
	switch e.code {
	case 45009, 45033: // API frequency limit.
		return channels.ErrRateLimit
	case -1: // System busy.
		return channels.ErrTemporary
	default:
		return channels.ErrSendFailed
	}
}

// apiClient speaks the WeCom application HTTP API and caches the access token.
// All methods are safe for concurrent use.
type apiClient struct {
	baseURL string
	corpID  string
	agentID int
	secret  string
	client  *http.Client
	now     func() time.Time

	mu        sync.Mutex
	token     string
	expiresAt time.Time
}

func newAPIClient(settings *config.WeComAppSettings) (*apiClient, error) {
	agentID, err := strconv.Atoi(strings.TrimSpace(settings.AgentID))
	if err != nil {
		return nil, fmt.Errorf("invalid agent_id %q: %w", settings.AgentID, err)
	}
	if agentID <= 0 {
		return nil, fmt.Errorf("invalid agent_id %q: must be a positive integer", settings.AgentID)
	}

	baseURL := strings.TrimSpace(settings.APIBaseURL)
	if baseURL == "" {
		baseURL = defaultAPIBaseURL
	}
	baseURL = strings.TrimRight(baseURL, "/")

	client := &http.Client{Timeout: apiRequestTimeout}
	if proxy := strings.TrimSpace(settings.Proxy); proxy != "" {
		proxyURL, parseErr := url.Parse(proxy)
		if parseErr != nil {
			return nil, fmt.Errorf("invalid proxy URL %q: %w", proxy, parseErr)
		}
		if transport, ok := http.DefaultTransport.(*http.Transport); ok {
			cloned := transport.Clone()
			cloned.Proxy = http.ProxyURL(proxyURL)
			client.Transport = cloned
		} else {
			client.Transport = &http.Transport{Proxy: http.ProxyURL(proxyURL)}
		}
	}

	return &apiClient{
		baseURL: baseURL,
		corpID:  settings.CorpID,
		agentID: agentID,
		secret:  settings.Secret.String(),
		client:  client,
		now:     time.Now,
	}, nil
}

// accessToken returns a cached token, refreshing it five minutes before the
// announced expiry.
func (c *apiClient) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	if c.token != "" && now.Before(c.expiresAt) {
		return c.token, nil
	}

	endpoint := c.baseURL + "/cgi-bin/gettoken?corpid=" +
		url.QueryEscape(c.corpID) + "&corpsecret=" + url.QueryEscape(c.secret)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf("%w: build token request: %s", channels.ErrTemporary, utils.SanitizeErrorForLog(err))
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: request token: %s", channels.ErrTemporary, utils.SanitizeErrorForLog(err))
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxWeComAPIErrorBody))
	if err != nil {
		return "", fmt.Errorf("%w: read token response: %v", channels.ErrTemporary, err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: token endpoint returned HTTP %d", channels.ErrTemporary, resp.StatusCode)
	}

	var payload struct {
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("%w: decode token response: %v", channels.ErrTemporary, err)
	}
	if payload.ErrCode != 0 {
		return "", &wecomAPIError{op: "gettoken", code: payload.ErrCode, message: payload.ErrMsg}
	}
	if payload.AccessToken == "" {
		return "", fmt.Errorf("%w: token response missing access_token", channels.ErrTemporary)
	}

	ttl := time.Duration(payload.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = defaultTokenTTL
	}
	refreshAt := ttl - tokenRefreshSkew
	if refreshAt <= 0 {
		refreshAt = ttl / 2
	}
	c.token = payload.AccessToken
	c.expiresAt = now.Add(refreshAt)
	return c.token, nil
}

// wecomSendMessageRequest mirrors the /cgi-bin/message/send payload.
type wecomSendMessageRequest struct {
	ToUser   string          `json:"touser"`
	MsgType  string          `json:"msgtype"`
	AgentID  int             `json:"agentid"`
	Text     *wecomContent   `json:"text,omitempty"`
	Markdown *wecomContent   `json:"markdown,omitempty"`
	Image    *wecomMediaRef  `json:"image,omitempty"`
	Voice    *wecomMediaRef  `json:"voice,omitempty"`
	Video    *wecomVideoBody `json:"video,omitempty"`
	File     *wecomMediaRef  `json:"file,omitempty"`
	Safe     int             `json:"safe,omitempty"`
}

type wecomContent struct {
	Content string `json:"content"`
}

type wecomMediaRef struct {
	MediaID string `json:"media_id"`
}

type wecomVideoBody struct {
	MediaID     string `json:"media_id"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
}

func (c *apiClient) sendMessage(ctx context.Context, payload wecomSendMessageRequest) error {
	payload.AgentID = c.agentID
	token, err := c.accessToken(ctx)
	if err != nil {
		return err
	}
	endpoint := c.baseURL + "/cgi-bin/message/send?access_token=" + url.QueryEscape(token)
	return c.postJSON(ctx, "message/send", endpoint, payload)
}

// uploadMedia uploads a temporary media file and returns its media_id.
func (c *apiClient) uploadMedia(ctx context.Context, kind, localPath, filename string) (string, error) {
	if filename == "" {
		filename = filepath.Base(localPath)
	}
	data, err := os.ReadFile(localPath)
	if err != nil {
		return "", fmt.Errorf("%w: read media file: %v", channels.ErrSendFailed, err)
	}

	token, err := c.accessToken(ctx)
	if err != nil {
		return "", err
	}
	endpoint := c.baseURL + "/cgi-bin/media/upload?access_token=" + url.QueryEscape(token) +
		"&type=" + url.QueryEscape(kind)

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("media", filename)
	if err != nil {
		return "", fmt.Errorf("%w: build multipart form: %v", channels.ErrSendFailed, err)
	}
	if _, err := part.Write(data); err != nil {
		return "", fmt.Errorf("%w: write multipart form: %v", channels.ErrSendFailed, err)
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("%w: close multipart form: %v", channels.ErrSendFailed, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &buf)
	if err != nil {
		return "", fmt.Errorf("%w: build upload request: %s", channels.ErrSendFailed, utils.SanitizeErrorForLog(err))
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: upload media: %s", channels.ErrTemporary, utils.SanitizeErrorForLog(err))
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxWeComAPIErrorBody))
	if err != nil {
		return "", fmt.Errorf("%w: read upload response: %v", channels.ErrTemporary, err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: upload endpoint returned HTTP %d", channels.ErrTemporary, resp.StatusCode)
	}

	var payload struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
		MediaID string `json:"media_id"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("%w: decode upload response: %v", channels.ErrTemporary, err)
	}
	if payload.ErrCode != 0 {
		return "", &wecomAPIError{op: "media/upload", code: payload.ErrCode, message: payload.ErrMsg}
	}
	if payload.MediaID == "" {
		return "", fmt.Errorf("%w: upload response missing media_id", channels.ErrSendFailed)
	}
	return payload.MediaID, nil
}

// downloadMedia fetches a temporary media object by media_id.
func (c *apiClient) downloadMedia(ctx context.Context, mediaID string) ([]byte, string, string, error) {
	if strings.TrimSpace(mediaID) == "" {
		return nil, "", "", fmt.Errorf("%w: media_id is empty", channels.ErrSendFailed)
	}
	token, err := c.accessToken(ctx)
	if err != nil {
		return nil, "", "", err
	}
	endpoint := c.baseURL + "/cgi-bin/media/get?access_token=" + url.QueryEscape(token) +
		"&media_id=" + url.QueryEscape(mediaID)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, "", "", fmt.Errorf(
			"%w: build media request: %s",
			channels.ErrSendFailed,
			utils.SanitizeErrorForLog(err),
		)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, "", "", fmt.Errorf("%w: download media: %s", channels.ErrTemporary, utils.SanitizeErrorForLog(err))
	}
	defer resp.Body.Close()

	contentType := resp.Header.Get("Content-Type")
	if resp.StatusCode != http.StatusOK {
		return nil, "", "", fmt.Errorf("%w: media endpoint returned HTTP %d", channels.ErrTemporary, resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxWeComDownloadBytes+1))
	if err != nil {
		return nil, "", "", fmt.Errorf("%w: read media: %v", channels.ErrTemporary, err)
	}
	if len(data) > maxWeComDownloadBytes {
		return nil, "", "", fmt.Errorf("%w: media exceeds %d bytes", channels.ErrSendFailed, maxWeComDownloadBytes)
	}

	// WeCom reports media errors as a JSON body with HTTP 200.
	if isJSONContentType(contentType) {
		var payload struct {
			ErrCode int    `json:"errcode"`
			ErrMsg  string `json:"errmsg"`
		}
		if json.Unmarshal(data, &payload) == nil && payload.ErrCode != 0 {
			return nil, "", "", &wecomAPIError{op: "media/get", code: payload.ErrCode, message: payload.ErrMsg}
		}
	}

	filename := ""
	if disposition := resp.Header.Get("Content-Disposition"); disposition != "" {
		if _, params, parseErr := mime.ParseMediaType(disposition); parseErr == nil {
			filename = sanitizeFilename(params["filename"])
		}
	}
	return data, contentType, filename, nil
}

func (c *apiClient) postJSON(ctx context.Context, op, endpoint string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("%w: encode %s request: %v", channels.ErrSendFailed, op, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%w: build %s request: %s", channels.ErrSendFailed, op, utils.SanitizeErrorForLog(err))
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %s request: %s", channels.ErrTemporary, op, utils.SanitizeErrorForLog(err))
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxWeComAPIErrorBody))
	if err != nil {
		return fmt.Errorf("%w: read %s response: %v", channels.ErrTemporary, op, err)
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return fmt.Errorf("%w: %s returned HTTP 429", channels.ErrRateLimit, op)
	}
	if resp.StatusCode >= 500 {
		return fmt.Errorf("%w: %s returned HTTP %d", channels.ErrTemporary, op, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: %s returned HTTP %d", channels.ErrSendFailed, op, resp.StatusCode)
	}

	var result struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return fmt.Errorf("%w: decode %s response: %v", channels.ErrTemporary, op, err)
	}
	if result.ErrCode != 0 {
		return &wecomAPIError{op: op, code: result.ErrCode, message: result.ErrMsg}
	}
	return nil
}

func isJSONContentType(value string) bool {
	mediaType, _, err := mime.ParseMediaType(value)
	if err != nil {
		mediaType = strings.TrimSpace(strings.Split(value, ";")[0])
	}
	return strings.EqualFold(mediaType, "application/json") || strings.EqualFold(mediaType, "text/json")
}
