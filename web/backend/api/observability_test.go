package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/usage"
)

func TestHandleUsageSummary_LocalFallbackEmpty(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PICOCLAW_HOME", home)

	h := NewHandler(filepath.Join(home, "config.json"))
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodGet, "/api/usage/summary?window=7d", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Source  string        `json:"source"`
		Summary usage.Summary `json:"summary"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if resp.Source != "local" {
		t.Fatalf("expected source local, got %q", resp.Source)
	}
	if resp.Summary.Window != "7d" || resp.Summary.Requests != 0 {
		t.Fatalf("unexpected summary: %+v", resp.Summary)
	}
}

func TestHandleUsageSummary_LocalFallbackWithData(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PICOCLAW_HOME", home)

	dbPath := usage.DefaultDBPath(home)
	ledger, err := usage.Open(dbPath)
	if err != nil {
		t.Fatalf("open ledger: %v", err)
	}
	if err := ledger.RecordSync(context.Background(), usage.Record{
		Timestamp:        time.Now(),
		Provider:         "openai",
		Model:            "gpt-4o",
		Purpose:          "chat",
		PromptTokens:     120,
		CompletionTokens: 80,
		TotalTokens:      200,
	}); err != nil {
		t.Fatalf("record sync: %v", err)
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close ledger: %v", err)
	}

	h := NewHandler(filepath.Join(home, "config.json"))
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodGet, "/api/usage/summary?window=24h", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Source  string        `json:"source"`
		Summary usage.Summary `json:"summary"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if resp.Source != "local" || resp.Summary.Requests != 1 || resp.Summary.TotalTokens != 200 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestHandleGatewayLogsStream_ProxiesSSE(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PICOCLAW_HOME", home)

	const token = "test-internal-token"
	var gotAuth string
	var gotQuery string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/internal/logs/stream" {
			http.NotFound(w, r)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("data: \"hello from gateway\"\n\n"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}))
	defer upstream.Close()

	// Parse upstream host/port and write a PID file pointing to it.
	addr := strings.TrimPrefix(upstream.URL, "http://")
	parts := strings.Split(addr, ":")
	port, err := strconv.Atoi(parts[1])
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	pidContent, err := json.Marshal(map[string]any{
		"pid":   os.Getpid(),
		"host":  parts[0],
		"port":  port,
		"token": token,
	})
	if err != nil {
		t.Fatalf("marshal pid: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, "gateway.pid"), pidContent, 0o600); err != nil {
		t.Fatalf("write pid file: %v", err)
	}

	h := NewHandler(filepath.Join(home, "config.json"))
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodGet, "/api/gateway/logs/stream?tail=10", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if gotAuth != "Bearer "+token {
		t.Fatalf("expected bearer auth header, got %q", gotAuth)
	}
	if gotQuery != "tail=10" {
		t.Fatalf("expected query tail=10, got %q", gotQuery)
	}
	if !strings.Contains(rec.Body.String(), "hello from gateway") {
		t.Fatalf("expected proxied SSE payload, got %q", rec.Body.String())
	}
}
