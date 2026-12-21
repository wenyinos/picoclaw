package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/sipeed/picoclaw/pkg/updater"
)

const updateTargetBinary = "picoclaw-launcher"

// applyOfficialUpdate is a package-level hook so tests can observe the fixed
// official channel and target without replacing the running executable.
var applyOfficialUpdate = updater.UpdateSelfChannel

// registerUpdateRoutes registers the self-update endpoint.
func (h *Handler) registerUpdateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/update", h.handleUpdate)
}

type updateRequest struct {
	Channel string `json:"channel,omitempty"`
	URL     string `json:"url,omitempty"`
	Binary  string `json:"binary,omitempty"`
}

type updateResponse struct {
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

func (h *Handler) handleUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		_ = json.NewEncoder(w).Encode(updateResponse{Status: "error", Message: "method not allowed"})
		return
	}

	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	var req updateRequest
	if err := dec.Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(updateResponse{Status: "error", Message: "invalid request body"})
		return
	}
	if strings.TrimSpace(req.URL) != "" || strings.TrimSpace(req.Binary) != "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(updateResponse{
			Status:  "error",
			Message: "custom update url or binary is not allowed",
		})
		return
	}

	channel := strings.ToLower(strings.TrimSpace(req.Channel))
	switch channel {
	case "":
		channel = "stable"
	case "stable", "nightly":
	default:
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(updateResponse{Status: "error", Message: "unsupported update channel"})
		return
	}

	if !h.updateInFlight.CompareAndSwap(false, true) {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(updateResponse{Status: "error", Message: "update already in progress"})
		return
	}
	defer h.updateInFlight.Store(false)

	if err := applyOfficialUpdate(channel, updateTargetBinary); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(updateResponse{Status: "error", Message: err.Error()})
		return
	}

	_ = json.NewEncoder(w).Encode(updateResponse{Status: "ok", Message: "update applied; restart to use new version"})
}
