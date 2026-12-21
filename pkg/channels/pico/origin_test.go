package pico

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

func TestCheckOrigin_DefaultSameOrigin(t *testing.T) {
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
		useTLS bool
		want   bool
	}{
		{
			name:   "no origin allowed for native client",
			host:   "127.0.0.1:18790",
			origin: "",
			want:   true,
		},
		{
			name:   "same origin http explicit port",
			host:   "127.0.0.1:18790",
			origin: "http://127.0.0.1:18790",
			want:   true,
		},
		{
			name:   "same origin http default port normalized",
			host:   "example.com",
			origin: "http://example.com:80",
			want:   true,
		},
		{
			name:   "same origin https default port normalized",
			host:   "example.com",
			origin: "https://example.com:443",
			useTLS: true,
			want:   true,
		},
		{
			name:   "same origin ipv6",
			host:   "[::1]:18790",
			origin: "http://[::1]:18790",
			want:   true,
		},
		{
			name:   "same origin ipv6 default port",
			host:   "[::1]",
			origin: "http://[::1]:80",
			want:   true,
		},
		{
			name:   "cross origin different host rejected",
			host:   "127.0.0.1:18790",
			origin: "http://evil.example:18790",
			want:   false,
		},
		{
			name:   "cross origin different port rejected",
			host:   "127.0.0.1:18790",
			origin: "http://127.0.0.1:9999",
			want:   false,
		},
		{
			name:   "cross origin https vs http default port mismatch",
			host:   "example.com",
			origin: "https://example.com",
			useTLS: false,
			want:   false,
		},
		{
			name:   "malformed origin rejected",
			host:   "127.0.0.1:18790",
			origin: "http://[::1]:badport",
			want:   false,
		},
		{
			name:   "null origin rejected",
			host:   "127.0.0.1:18790",
			origin: "null",
			want:   false,
		},
		{
			name:   "non-http origin scheme rejected",
			host:   "127.0.0.1:18790",
			origin: "ws://127.0.0.1:18790",
			want:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/pico/ws", nil)
			req.Host = tc.host
			if tc.useTLS {
				req.TLS = &tls.ConnectionState{}
			}
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if got := ch.upgrader.CheckOrigin(req); got != tc.want {
				t.Fatalf("CheckOrigin(host=%q, origin=%q, tls=%v) = %v, want %v",
					tc.host, tc.origin, tc.useTLS, got, tc.want)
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
