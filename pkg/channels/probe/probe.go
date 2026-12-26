package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
)

// Result is the sanitized outcome of a channel connectivity test.
// It never contains tokens, QR payloads or raw platform responses.
type Result struct {
	OK         bool   `json:"ok"`
	Stage      string `json:"stage"`
	ReasonCode string `json:"reason_code"`
	HTTPStatus int    `json:"http_status,omitempty"`
	LatencyMS  int64  `json:"latency_ms"`
	Detail     string `json:"detail,omitempty"`
}

const defaultTimeout = 10 * time.Second

// ProbeChannel looks up channelName in cfg and runs a sanitized connectivity probe.
func ProbeChannel(ctx context.Context, cfg *config.Config, channelName string) Result {
	if cfg == nil {
		return Result{Stage: "lookup", ReasonCode: "invalid_config", Detail: "config is nil"}
	}
	bc := cfg.Channels.Get(strings.TrimSpace(channelName))
	if bc == nil {
		return Result{Stage: "lookup", ReasonCode: "not_found", Detail: "channel not found"}
	}
	return ProbeChannelConfig(ctx, bc)
}

// ProbeChannelConfig runs a sanitized connectivity probe for the given channel config.
func ProbeChannelConfig(ctx context.Context, bc *config.Channel) Result {
	started := time.Now()
	result := probeChannelConfig(ctx, bc)
	result.LatencyMS = time.Since(started).Milliseconds()
	return result
}

func probeChannelConfig(ctx context.Context, bc *config.Channel) Result {
	if bc == nil {
		return Result{Stage: "decode_settings", ReasonCode: "invalid_config"}
	}
	decoded, err := bc.GetDecoded()
	if err != nil || decoded == nil {
		return Result{Stage: "decode_settings", ReasonCode: "invalid_config"}
	}
	switch settings := decoded.(type) {
	case *config.TelegramSettings:
		return probeTelegram(ctx, settings)
	case *config.DiscordSettings:
		return probeDiscord(ctx, settings)
	case *config.SlackSettings:
		return probeSlack(ctx, settings)
	case *config.FeishuSettings:
		return probeFeishu(ctx, settings)
	case *config.DingTalkSettings:
		return probeDingTalk(ctx, settings)
	case *config.QQSettings:
		return probeQQ(ctx, settings)
	default:
		return Result{
			Stage:      "unsupported",
			ReasonCode: "unsupported",
			Detail:     "connection probe is not available for this channel type",
		}
	}
}

func probeTelegram(ctx context.Context, settings *config.TelegramSettings) Result {
	if settings.Token.String() == "" {
		return missingCredential("telegram.getMe")
	}
	base := strings.TrimRight(strings.TrimSpace(settings.BaseURL), "/")
	if base == "" {
		base = "https://api.telegram.org"
	}
	client := probeHTTPClient(settings.Proxy)
	status, body, err := probeRequest(ctx, client, http.MethodGet,
		base+"/bot"+settings.Token.String()+"/getMe", nil, nil)
	result := probeResultFromHTTP("telegram.getMe", status, err)
	if !result.OK {
		return result
	}
	var decoded struct {
		OK     bool `json:"ok"`
		Result struct {
			Username string `json:"username"`
		} `json:"result"`
	}
	if json.Unmarshal(body, &decoded) != nil || !decoded.OK {
		return platformError("telegram.getMe", status)
	}
	result.Detail = "bot @" + decoded.Result.Username
	return result
}

func probeDiscord(ctx context.Context, settings *config.DiscordSettings) Result {
	if settings.Token.String() == "" {
		return missingCredential("discord.users.me")
	}
	client := probeHTTPClient(settings.Proxy)
	status, body, err := probeRequest(ctx, client, http.MethodGet,
		"https://discord.com/api/v10/users/@me",
		map[string]string{"Authorization": "Bot " + settings.Token.String()}, nil)
	result := probeResultFromHTTP("discord.users.me", status, err)
	if !result.OK {
		return result
	}
	var decoded struct {
		Username string `json:"username"`
	}
	if json.Unmarshal(body, &decoded) != nil {
		return platformError("discord.users.me", status)
	}
	result.Detail = "bot @" + decoded.Username
	return result
}

func probeSlack(ctx context.Context, settings *config.SlackSettings) Result {
	if settings.BotToken.String() == "" {
		return missingCredential("slack.auth.test")
	}
	client := probeHTTPClient("")
	status, body, err := probeRequest(ctx, client, http.MethodPost,
		"https://slack.com/api/auth.test",
		map[string]string{"Authorization": "Bearer " + settings.BotToken.String()}, nil)
	result := probeResultFromHTTP("slack.auth.test", status, err)
	if !result.OK {
		return result
	}
	var decoded struct {
		OK   bool   `json:"ok"`
		Team string `json:"team"`
	}
	if json.Unmarshal(body, &decoded) != nil || !decoded.OK {
		return platformError("slack.auth.test", status)
	}
	result.Detail = "team " + decoded.Team
	return result
}

func probeFeishu(ctx context.Context, settings *config.FeishuSettings) Result {
	if settings.AppID == "" || settings.AppSecret.String() == "" {
		return missingCredential("feishu.tenant_access_token")
	}
	base := "https://open.feishu.cn"
	if settings.IsLark {
		base = "https://open.larksuite.com"
	}
	payload, _ := json.Marshal(map[string]string{
		"app_id":     settings.AppID,
		"app_secret": settings.AppSecret.String(),
	})
	client := probeHTTPClient("")
	status, body, err := probeRequest(ctx, client, http.MethodPost,
		base+"/open-apis/auth/v3/tenant_access_token/internal",
		map[string]string{"Content-Type": "application/json"}, payload)
	result := probeResultFromHTTP("feishu.tenant_access_token", status, err)
	if !result.OK {
		return result
	}
	var decoded struct {
		Code int `json:"code"`
	}
	if json.Unmarshal(body, &decoded) != nil || decoded.Code != 0 {
		return platformError("feishu.tenant_access_token", status)
	}
	result.Detail = "tenant token issued"
	return result
}

func probeDingTalk(ctx context.Context, settings *config.DingTalkSettings) Result {
	if settings.ClientID == "" || settings.ClientSecret.String() == "" {
		return missingCredential("dingtalk.access_token")
	}
	payload, _ := json.Marshal(map[string]string{
		"appKey":    settings.ClientID,
		"appSecret": settings.ClientSecret.String(),
	})
	client := probeHTTPClient("")
	status, body, err := probeRequest(ctx, client, http.MethodPost,
		"https://api.dingtalk.com/v1.0/oauth2/accessToken",
		map[string]string{"Content-Type": "application/json"}, payload)
	result := probeResultFromHTTP("dingtalk.access_token", status, err)
	if !result.OK {
		return result
	}
	var decoded struct {
		AccessToken string `json:"accessToken"`
	}
	if json.Unmarshal(body, &decoded) != nil || decoded.AccessToken == "" {
		return platformError("dingtalk.access_token", status)
	}
	result.Detail = "access token issued"
	return result
}

func probeQQ(ctx context.Context, settings *config.QQSettings) Result {
	if settings.AppID == "" || settings.AppSecret.String() == "" {
		return missingCredential("qq.access_token")
	}
	payload, _ := json.Marshal(map[string]string{
		"appId":        settings.AppID,
		"clientSecret": settings.AppSecret.String(),
	})
	client := probeHTTPClient("")
	status, body, err := probeRequest(ctx, client, http.MethodPost,
		"https://bots.qq.com/app/getAppAccessToken",
		map[string]string{"Content-Type": "application/json"}, payload)
	result := probeResultFromHTTP("qq.access_token", status, err)
	if !result.OK {
		return result
	}
	var decoded struct {
		AccessToken string `json:"access_token"`
	}
	if json.Unmarshal(body, &decoded) != nil || decoded.AccessToken == "" {
		return platformError("qq.access_token", status)
	}
	result.Detail = "access token issued"
	return result
}

func missingCredential(stage string) Result {
	return Result{Stage: stage, ReasonCode: "missing_credentials"}
}

func platformError(stage string, status int) Result {
	return Result{
		Stage:      stage,
		ReasonCode: "platform_error",
		HTTPStatus: status,
	}
}

func probeResultFromHTTP(stage string, status int, err error) Result {
	result := Result{Stage: stage, HTTPStatus: status}
	if err != nil {
		result.ReasonCode = "network_error"
		return result
	}
	if status < 200 || status >= 300 {
		result.ReasonCode = "http_error"
		return result
	}
	result.OK = true
	result.ReasonCode = "ok"
	return result
}

func probeRequest(
	ctx context.Context,
	client *http.Client,
	method, endpoint string,
	headers map[string]string,
	body []byte,
) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return 0, nil, err
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	if tr, ok := client.Transport.(*http.Transport); ok && tr != defaultProbeTransport {
		defer tr.CloseIdleConnections()
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, payload, nil
}

var defaultProbeTransport = &http.Transport{
	MaxIdleConnsPerHost: 4,
	IdleConnTimeout:     30 * time.Second,
}

func probeHTTPClient(proxy string) *http.Client {
	if raw := strings.TrimSpace(proxy); raw != "" {
		if parsed, err := url.Parse(raw); err == nil {
			transport := &http.Transport{
				Proxy: http.ProxyURL(parsed),
			}
			return &http.Client{Transport: transport, Timeout: defaultTimeout}
		}
	}
	return &http.Client{Transport: defaultProbeTransport, Timeout: defaultTimeout}
}
