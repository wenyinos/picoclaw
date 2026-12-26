package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	ppid "github.com/sipeed/picoclaw/pkg/pid"
	"github.com/sipeed/picoclaw/pkg/usage"
)

func (h *Handler) registerObservabilityRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/gateway/logs/stream", h.handleGatewayLogsStream)
	mux.HandleFunc("GET /api/gateway/events/stream", h.handleGatewayEventsStream)
	mux.HandleFunc("GET /api/usage/summary", h.handleUsageSummary)
}

func gatewayBaseURL(pidData *ppid.PidFileData) string {
	host := pidData.Host
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(pidData.Port))
}

func (h *Handler) proxyGatewaySSE(w http.ResponseWriter, r *http.Request, internalPath string) {
	pidData := ppid.ReadPidFileWithCheck(globalConfigDir())
	if pidData == nil || pidData.Token == "" {
		writeError(w, http.StatusServiceUnavailable, "gateway is not running")
		return
	}

	targetURL := gatewayBaseURL(pidData) + internalPath
	if r.URL.RawQuery != "" {
		targetURL += "?" + r.URL.RawQuery
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, targetURL, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("build gateway SSE request: %v", err))
		return
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+pidData.Token)

	// No client timeout for long-lived SSE proxy streams; cancellation propagates via r.Context().
	client := &http.Client{Timeout: 0}
	resp, err := client.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("failed to reach gateway SSE stream: %v", err))
		return
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		writeError(w, resp.StatusCode, strings.TrimSpace(string(body)))
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	buf := make([]byte, 4096)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := w.Write(buf[:n]); writeErr != nil {
				return
			}
			flusher.Flush()
		}
		if readErr != nil {
			return
		}
	}
}

func (h *Handler) handleGatewayLogsStream(w http.ResponseWriter, r *http.Request) {
	h.proxyGatewaySSE(w, r, "/api/internal/logs/stream")
}

func (h *Handler) handleGatewayEventsStream(w http.ResponseWriter, r *http.Request) {
	h.proxyGatewaySSE(w, r, "/api/internal/events/stream")
}

func (h *Handler) handleUsageSummary(w http.ResponseWriter, r *http.Request) {
	window := strings.TrimSpace(r.URL.Query().Get("window"))
	if window == "" {
		window = "24h"
	}

	pidData := ppid.ReadPidFileWithCheck(globalConfigDir())
	if pidData != nil && pidData.Token != "" {
		targetURL := gatewayBaseURL(pidData) + "/api/internal/usage/summary?window=" + url.QueryEscape(window)
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, targetURL, nil)
		if err == nil {
			req.Header.Set("Authorization", "Bearer "+pidData.Token)
			client := &http.Client{Timeout: 5 * time.Second}
			resp, doErr := client.Do(req)
			if doErr == nil {
				defer func() { _ = resp.Body.Close() }()
				if resp.StatusCode == http.StatusOK {
					var summary usage.Summary
					if decErr := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&summary); decErr == nil {
						writeJSON(w, http.StatusOK, map[string]any{
							"source":  "gateway",
							"summary": summary,
						})
						return
					}
				}
			}
		}
	}

	// Fallback to read-only query of local token-usage.db when gateway is stopped or unreachable.
	summary, err := usage.QuerySummaryFromFile(r.Context(), usage.DefaultDBPath(globalConfigDir()), window)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("query local token usage: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source":  "local",
		"summary": summary,
	})
}
