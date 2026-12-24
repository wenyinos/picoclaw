package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func TestChannelPairingAPI_ApproveListRevokeAndExempt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PICOCLAW_HOME", home)

	cfgPath := filepath.Join(home, "config.json")
	cfg := config.DefaultConfig()
	cfg.Channels["telegram"] = &config.Channel{
		Enabled:  true,
		Type:     "telegram",
		DMPolicy: config.DMPolicyPairing,
	}
	cfg.Channels["pico"] = &config.Channel{
		Enabled: true,
		Type:    "pico",
	}
	if err := config.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	h := NewHandler(cfgPath)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	store := channels.NewPairingStore(home)
	sender := bus.SenderInfo{
		Platform:    "telegram",
		PlatformID:  "42",
		CanonicalID: "telegram:42",
		Username:    "bob",
	}
	code, _, err := store.RequestPairing("telegram", sender)
	if err != nil {
		t.Fatalf("RequestPairing: %v", err)
	}

	// GET pending list
	req := httptest.NewRequest(http.MethodGet, "/api/channels/telegram/pairing", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET pairing = %d, body=%s", rec.Code, rec.Body.String())
	}
	var snap channelPairingResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode GET response: %v", err)
	}
	if len(snap.Pending) != 1 || snap.Pending[0].Code != code {
		t.Fatalf("unexpected pending: %+v", snap.Pending)
	}

	// POST approve
	body, _ := json.Marshal(map[string]string{"code": code})
	req = httptest.NewRequest(http.MethodPost, "/api/channels/telegram/pairing/approve", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST approve = %d, body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode approve response: %v", err)
	}
	if len(snap.Pending) != 0 || len(snap.Approved) != 1 || snap.Approved[0].CanonicalID != "telegram:42" {
		t.Fatalf("unexpected state after approve: %+v", snap)
	}

	// DELETE revoke
	escaped := url.PathEscape("telegram:42")
	req = httptest.NewRequest(http.MethodDelete, "/api/channels/telegram/pairing/"+escaped, nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE revoke = %d, body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode revoke response: %v", err)
	}
	if len(snap.Approved) != 0 {
		t.Fatalf("expected empty approved after revoke, got %+v", snap.Approved)
	}

	// POST approve on exempt channel rejected with 400
	req = httptest.NewRequest(http.MethodPost, "/api/channels/pico/pairing/approve", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("approve on pico = %d, want 400", rec.Code)
	}

	// GET whatsapp_native resolves to config key "whatsapp"
	req = httptest.NewRequest(http.MethodGet, "/api/channels/whatsapp_native/pairing", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET whatsapp_native pairing = %d, body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode whatsapp_native response: %v", err)
	}
	if snap.Channel != "whatsapp" || snap.Exempt {
		t.Fatalf("unexpected whatsapp_native response: %+v", snap)
	}

	// GET static channel missing from config falls back to defaults
	delete(cfg.Channels, config.ChannelIRC)
	if err := config.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig(without irc): %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/channels/irc/pairing", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET missing irc pairing = %d, body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode irc response: %v", err)
	}
	if snap.Channel != "irc" {
		t.Fatalf("irc channel = %q, want %q", snap.Channel, "irc")
	}
}
