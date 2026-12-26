package probe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
)

func TestProbeChannel_NilConfigAndNotFound(t *testing.T) {
	res := ProbeChannel(context.Background(), nil, "tg")
	if res.OK || res.ReasonCode != "invalid_config" {
		t.Fatalf("unexpected nil config result: %+v", res)
	}

	cfg := config.DefaultConfig()
	res = ProbeChannel(context.Background(), cfg, "missing")
	if res.OK || res.ReasonCode != "not_found" {
		t.Fatalf("unexpected not_found result: %+v", res)
	}
}

func TestProbeChannel_TelegramSuccessAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bottest-token/getMe" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true,
			"result": map[string]any{
				"username": "picoclaw_test_bot",
			},
		})
	}))
	defer srv.Close()

	cfg := config.DefaultConfig()
	bc := &config.Channel{
		Type:     config.ChannelTelegram,
		Enabled:  true,
		Settings: config.RawNode(`{"base_url":"` + srv.URL + `"}`),
	}
	tgSettings := &config.TelegramSettings{}
	if err := bc.Decode(tgSettings); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	tgSettings.Token.Set("test-token")
	cfg.Channels["tg"] = bc

	res := ProbeChannel(context.Background(), cfg, "tg")
	if !res.OK || res.ReasonCode != "ok" || res.Stage != "telegram.getMe" {
		t.Fatalf("expected telegram probe ok, got: %+v", res)
	}
	if res.Detail != "bot @picoclaw_test_bot" {
		t.Fatalf("unexpected detail: %q", res.Detail)
	}
}

func TestProbeChannelConfig_MissingCredentialsAndUnsupported(t *testing.T) {
	tests := []struct {
		name       string
		channel    *config.Channel
		wantStage  string
		wantReason string
	}{
		{
			name:       "nil channel",
			channel:    nil,
			wantStage:  "decode_settings",
			wantReason: "invalid_config",
		},
		{
			name: "telegram missing token",
			channel: &config.Channel{
				Type:     config.ChannelTelegram,
				Settings: config.RawNode(`{}`),
			},
			wantStage:  "telegram.getMe",
			wantReason: "missing_credentials",
		},
		{
			name: "discord missing token",
			channel: &config.Channel{
				Type:     config.ChannelDiscord,
				Settings: config.RawNode(`{}`),
			},
			wantStage:  "discord.users.me",
			wantReason: "missing_credentials",
		},
		{
			name: "slack missing token",
			channel: &config.Channel{
				Type:     config.ChannelSlack,
				Settings: config.RawNode(`{}`),
			},
			wantStage:  "slack.auth.test",
			wantReason: "missing_credentials",
		},
		{
			name: "feishu missing creds",
			channel: &config.Channel{
				Type:     config.ChannelFeishu,
				Settings: config.RawNode(`{}`),
			},
			wantStage:  "feishu.tenant_access_token",
			wantReason: "missing_credentials",
		},
		{
			name: "dingtalk missing creds",
			channel: &config.Channel{
				Type:     config.ChannelDingTalk,
				Settings: config.RawNode(`{}`),
			},
			wantStage:  "dingtalk.access_token",
			wantReason: "missing_credentials",
		},
		{
			name: "qq missing creds",
			channel: &config.Channel{
				Type:     config.ChannelQQ,
				Settings: config.RawNode(`{}`),
			},
			wantStage:  "qq.access_token",
			wantReason: "missing_credentials",
		},
		{
			name: "unsupported channel type",
			channel: &config.Channel{
				Type:     config.ChannelPico,
				Settings: config.RawNode(`{}`),
			},
			wantStage:  "unsupported",
			wantReason: "unsupported",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := ProbeChannelConfig(context.Background(), tc.channel)
			if res.OK {
				t.Fatalf("expected non-ok result, got: %+v", res)
			}
			if res.Stage != tc.wantStage || res.ReasonCode != tc.wantReason {
				t.Fatalf("got stage=%q reason=%q, want stage=%q reason=%q",
					res.Stage, res.ReasonCode, tc.wantStage, tc.wantReason)
			}
		})
	}
}
