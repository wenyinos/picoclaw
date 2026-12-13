package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
)

func settingsNode(t *testing.T, value map[string]any) config.RawNode {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("Marshal settings: %v", err)
	}
	return config.RawNode(data)
}

func TestProbeTelegramUsesBaseURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bottest-token/getMe" {
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"username":"testbot"}}`))
	}))
	defer srv.Close()

	bc := &config.Channel{
		Type: config.ChannelTelegram,
		Settings: settingsNode(t, map[string]any{
			"token":    "test-token",
			"base_url": srv.URL,
		}),
	}
	result := probeChannelConfig(context.Background(), bc)
	if !result.OK || result.ReasonCode != "ok" {
		t.Fatalf("result = %+v", result)
	}
	if result.Detail != "bot @testbot" {
		t.Fatalf("detail = %q", result.Detail)
	}
}

func TestProbeTelegramHTTPFailureIsSanitized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "secret-looking raw body", http.StatusUnauthorized)
	}))
	defer srv.Close()

	bc := &config.Channel{
		Type: config.ChannelTelegram,
		Settings: settingsNode(t, map[string]any{
			"token":    "test-token",
			"base_url": srv.URL,
		}),
	}
	result := probeChannelConfig(context.Background(), bc)
	if result.OK || result.ReasonCode != "http_error" || result.HTTPStatus != http.StatusUnauthorized {
		t.Fatalf("result = %+v", result)
	}
	if result.Detail != "" {
		t.Fatalf("failure detail leaked data: %q", result.Detail)
	}
}

func TestProbeMissingCredentials(t *testing.T) {
	bc := &config.Channel{
		Type:     config.ChannelTelegram,
		Settings: settingsNode(t, map[string]any{}),
	}
	result := probeChannelConfig(context.Background(), bc)
	if result.OK || result.ReasonCode != "missing_credentials" {
		t.Fatalf("result = %+v", result)
	}
}

func TestProbeUnsupportedChannel(t *testing.T) {
	bc := &config.Channel{
		Type:     config.ChannelWeixin,
		Settings: settingsNode(t, map[string]any{"token": "x"}),
	}
	result := probeChannelConfig(context.Background(), bc)
	if result.OK || result.ReasonCode != "unsupported" {
		t.Fatalf("result = %+v", result)
	}
}
