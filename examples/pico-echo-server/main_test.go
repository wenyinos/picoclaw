package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
)

func TestEchoServerAuthRejectsQueryToken(t *testing.T) {
	s := &server{token: "secret"}
	ts := httptest.NewServer(http.HandlerFunc(s.handleWS))
	defer ts.Close()

	req, err := http.NewRequest(http.MethodGet, ts.URL+"/ws?token=secret", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("query token status = %d, want 401", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/ws", nil)
	req.Header.Set("Authorization", "Bearer secret")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		t.Fatal("valid Bearer header was rejected")
	}
}

func TestPicoClientConfigExampleLoadsStrictly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	raw := `{
  "version": 3,
  "channel_list": {
    "pico_client": {
      "enabled": false,
      "type": "pico_client",
      "settings": {
        "url": "ws://localhost:9090/ws",
        "token": "test-token",
        "session_id": "test-session"
      }
    }
  }
}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	bc := cfg.Channels.Get("pico_client")
	if bc == nil || bc.Type != "pico_client" {
		t.Fatalf("channel = %+v", bc)
	}
	var settings config.PicoClientSettings
	if err := bc.Decode(&settings); err != nil {
		t.Fatal(err)
	}
	if settings.URL != "ws://localhost:9090/ws" || settings.SessionID != "test-session" {
		t.Fatalf("settings = %+v", settings)
	}
}
