package pico

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

func TestCheckOrigin_EmptyAllowlistAllowsAll(t *testing.T) {
	bc := &config.Channel{Type: config.ChannelPico, Enabled: true}
	cfg := &config.PicoSettings{}
	cfg.SetToken("test-token")
	ch, err := NewPicoChannel(bc, cfg, bus.NewMessageBus())
	if err != nil {
		t.Fatalf("NewPicoChannel: %v", err)
	}

	tests := []struct {
		name   string
		host   string
		origin string
	}{
		{
			name:   "no origin allowed for native client",
			host:   "127.0.0.1:18790",
			origin: "",
		},
		{
			name:   "launcher proxy origin allowed",
			host:   "127.0.0.1:18790",
			origin: "http://127.0.0.1:18800",
		},
		{
			name:   "reverse proxy domain origin allowed",
			host:   "127.0.0.1:18790",
			origin: "https://chat.example.com",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/pico/ws", nil)
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if !ch.upgrader.CheckOrigin(req) {
				t.Fatalf("CheckOrigin(host=%q, origin=%q) = false, want true", tc.host, tc.origin)
			}
		})
	}
}

func TestCheckOrigin_AllowlistConfigured(t *testing.T) {
	bc := &config.Channel{Type: config.ChannelPico, Enabled: true}
	cfg := &config.PicoSettings{
		AllowOrigins: []string{"https://app.example.com"},
	}
	cfg.SetToken("test-token")
	ch, err := NewPicoChannel(bc, cfg, bus.NewMessageBus())
	if err != nil {
		t.Fatalf("NewPicoChannel: %v", err)
	}

	allowedReq := httptest.NewRequest(http.MethodGet, "/pico/ws", nil)
	allowedReq.Host = "api.example.com"
	allowedReq.Header.Set("Origin", "https://app.example.com")
	if !ch.upgrader.CheckOrigin(allowedReq) {
		t.Fatal("expected allowlisted origin to be accepted")
	}

	deniedReq := httptest.NewRequest(http.MethodGet, "/pico/ws", nil)
	deniedReq.Host = "api.example.com"
	deniedReq.Header.Set("Origin", "https://evil.example.com")
	if ch.upgrader.CheckOrigin(deniedReq) {
		t.Fatal("expected non-allowlisted origin to be rejected")
	}

	emptyReq := httptest.NewRequest(http.MethodGet, "/pico/ws", nil)
	emptyReq.Host = "api.example.com"
	if ch.upgrader.CheckOrigin(emptyReq) {
		t.Fatal("expected empty origin to be rejected when explicit allowlist excludes it")
	}
}
