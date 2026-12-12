package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	ppid "github.com/sipeed/picoclaw/pkg/pid"
	"github.com/sipeed/picoclaw/pkg/proactive"
)

func (h *Handler) registerProactiveRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/proactive/targets", h.handleListProactiveTargets)
	mux.HandleFunc("POST /api/proactive/targets", h.handleCreateProactiveTarget)
	mux.HandleFunc("PUT /api/proactive/targets", h.handleUpdateProactiveTarget)
	mux.HandleFunc("DELETE /api/proactive/targets", h.handleDeleteProactiveTarget)
	mux.HandleFunc("POST /api/proactive/send", h.handleProactiveSend)
	mux.HandleFunc("GET /api/proactive/settings", h.handleGetProactiveSettings)
	mux.HandleFunc("PUT /api/proactive/settings", h.handleUpdateProactiveSettings)
}

type proactiveSettingsResponse struct {
	Enabled             bool `json:"enabled"`
	AllowHTTP           bool `json:"allow_http"`
	MirrorUserInput     bool `json:"mirror_user_input"`
	DeliverModelAnswers bool `json:"deliver_model_answers"`
}

func (h *Handler) handleGetProactiveSettings(w http.ResponseWriter, _ *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, "Failed to load config", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(proactiveSettingsResponse{
		Enabled:             cfg.ProactiveDelivery.Enabled,
		AllowHTTP:           cfg.ProactiveDelivery.AllowHTTP,
		MirrorUserInput:     cfg.ProactiveDelivery.MirrorUserInput,
		DeliverModelAnswers: cfg.ProactiveDelivery.DeliverModelAnswers,
	})
}

func (h *Handler) handleUpdateProactiveSettings(w http.ResponseWriter, r *http.Request) {
	h.configMu.Lock()
	defer h.configMu.Unlock()

	var update proactiveSettingsResponse
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&update); err != nil {
		http.Error(w, fmt.Sprintf("Invalid JSON: %v", err), http.StatusBadRequest)
		return
	}
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, "Failed to load config", http.StatusInternalServerError)
		return
	}
	cfg.ProactiveDelivery.Enabled = update.Enabled
	cfg.ProactiveDelivery.AllowHTTP = update.AllowHTTP
	cfg.ProactiveDelivery.MirrorUserInput = update.MirrorUserInput
	cfg.ProactiveDelivery.DeliverModelAnswers = update.DeliverModelAnswers
	if err := config.SaveConfig(h.configPath, cfg); err != nil {
		http.Error(w, "Failed to save config", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (h *Handler) proactiveRegistry() (*proactive.Registry, *config.Config, error) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		return nil, nil, err
	}
	registry, err := proactive.NewRegistryFromConfig(cfg.ProactiveDelivery, cfg.WorkspacePath())
	if err != nil {
		return nil, nil, err
	}
	return registry, cfg, nil
}

func (h *Handler) handleListProactiveTargets(w http.ResponseWriter, _ *http.Request) {
	registry, cfg, err := h.proactiveRegistry()
	if err != nil {
		http.Error(w, "Failed to load proactive targets", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"enabled": cfg.ProactiveDelivery.Enabled,
		"targets": registry.List(),
	})
}

func (h *Handler) handleCreateProactiveTarget(w http.ResponseWriter, r *http.Request) {
	registry, _, err := h.proactiveRegistry()
	if err != nil {
		http.Error(w, "Failed to load proactive targets", http.StatusInternalServerError)
		return
	}
	var target proactive.Target
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&target); err != nil {
		http.Error(w, fmt.Sprintf("Invalid JSON: %v", err), http.StatusBadRequest)
		return
	}
	created, err := registry.Create(target)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"target": created})
}

func (h *Handler) handleUpdateProactiveTarget(w http.ResponseWriter, r *http.Request) {
	registry, _, err := h.proactiveRegistry()
	if err != nil {
		http.Error(w, "Failed to load proactive targets", http.StatusInternalServerError)
		return
	}
	var target proactive.Target
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&target); err != nil {
		http.Error(w, fmt.Sprintf("Invalid JSON: %v", err), http.StatusBadRequest)
		return
	}
	updated, err := registry.Update(target)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"target": updated})
}

func (h *Handler) handleDeleteProactiveTarget(w http.ResponseWriter, r *http.Request) {
	registry, _, err := h.proactiveRegistry()
	if err != nil {
		http.Error(w, "Failed to load proactive targets", http.StatusInternalServerError)
		return
	}
	botID := strings.TrimSpace(r.URL.Query().Get("bot_id"))
	targetID := strings.TrimSpace(r.URL.Query().Get("target_id"))
	if botID == "" || targetID == "" {
		http.Error(w, "bot_id and target_id are required", http.StatusBadRequest)
		return
	}
	if err := registry.Delete(botID, targetID); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

// handleProactiveSend proxies a send request to the running gateway, which
// owns the live channel manager. The dashboard never sends directly.
func (h *Handler) handleProactiveSend(w http.ResponseWriter, r *http.Request) {
	pidData := ppid.ReadPidFileWithCheck(globalConfigDir())
	if pidData == nil || pidData.Token == "" {
		http.Error(w, "Gateway is not running", http.StatusServiceUnavailable)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "Request too large", http.StatusRequestEntityTooLarge)
		return
	}
	host := pidData.Host
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	url := fmt.Sprintf("http://%s:%d/api/proactive/send", host, pidData.Port)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		http.Error(w, "Failed to build gateway request", http.StatusInternalServerError)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+pidData.Token)

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "Failed to reach gateway: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}
