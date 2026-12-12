package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/sipeed/picoclaw/pkg/config"
)

type approvalSettings struct {
	Enabled        bool     `json:"enabled"`
	Tools          []string `json:"tools"`
	TimeoutSeconds int      `json:"timeout_seconds"`
}

func (h *Handler) registerApprovalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/tools/approval", h.handleGetApprovalSettings)
	mux.HandleFunc("PUT /api/tools/approval", h.handleUpdateApprovalSettings)
}

func (h *Handler) handleGetApprovalSettings(w http.ResponseWriter, _ *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, "Failed to load config", http.StatusInternalServerError)
		return
	}
	tools := append([]string(nil), cfg.Tools.Approval.Tools...)
	if tools == nil {
		tools = []string{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(approvalSettings{
		Enabled:        cfg.Tools.Approval.Enabled,
		Tools:          tools,
		TimeoutSeconds: cfg.Tools.Approval.EffectiveTimeoutSeconds(),
	})
}

func (h *Handler) handleUpdateApprovalSettings(w http.ResponseWriter, r *http.Request) {
	h.configMu.Lock()
	defer h.configMu.Unlock()

	var update approvalSettings
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&update); err != nil {
		http.Error(w, fmt.Sprintf("Invalid JSON: %v", err), http.StatusBadRequest)
		return
	}
	if update.TimeoutSeconds < 0 || update.TimeoutSeconds > 600 {
		http.Error(w, "timeout_seconds must be between 0 and 600", http.StatusBadRequest)
		return
	}
	tools := make([]string, 0, len(update.Tools))
	for _, tool := range update.Tools {
		if trimmed := strings.TrimSpace(tool); trimmed != "" {
			tools = append(tools, trimmed)
		}
	}
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, "Failed to load config", http.StatusInternalServerError)
		return
	}
	cfg.Tools.Approval = config.ApprovalConfig{
		Enabled:        update.Enabled,
		Tools:          tools,
		TimeoutSeconds: update.TimeoutSeconds,
	}
	if err := config.SaveConfig(h.configPath, cfg); err != nil {
		http.Error(w, "Failed to save config", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}
