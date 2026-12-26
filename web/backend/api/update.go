package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/updater"
)

const updateTargetBinary = "picoclaw-launcher"

// Package-level hooks so tests can exercise update endpoints without hitting
// the network or replacing the running executable.
var (
	applyOfficialUpdate    = updater.UpdateSelfChannel
	checkLatestRelease     = updater.CheckLatestRelease
	checkRollbackAvailable = updater.CheckRollbackAvailable
	rollbackBinary         = updater.RollbackBinary
)

// registerUpdateRoutes registers the self-update endpoints.
func (h *Handler) registerUpdateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/update", h.handleUpdate)
	mux.HandleFunc("GET /api/update/check", h.handleUpdateCheck)
	mux.HandleFunc("POST /api/update/rollback", h.handleUpdateRollback)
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

type updateCheckResponse struct {
	Channel           string `json:"channel"`
	CurrentVersion    string `json:"current_version"`
	LatestVersion     string `json:"latest_version,omitempty"`
	UpdateAvailable   bool   `json:"update_available"`
	ReleaseURL        string `json:"release_url,omitempty"`
	PublishedAt       string `json:"published_at,omitempty"`
	RollbackAvailable bool   `json:"rollback_available"`
	Error             string `json:"error,omitempty"`
}

func writeUpdateJSON(w http.ResponseWriter, statusCode int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		logger.WarnCF("api", "failed to encode update response", map[string]any{
			"error": err.Error(),
		})
	}
}

func (h *Handler) handleUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeUpdateJSON(w, http.StatusMethodNotAllowed, updateResponse{Status: "error", Message: "method not allowed"})
		return
	}

	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	var req updateRequest
	if err := dec.Decode(&req); err != nil {
		writeUpdateJSON(w, http.StatusBadRequest, updateResponse{Status: "error", Message: "invalid request body"})
		return
	}
	if strings.TrimSpace(req.URL) != "" || strings.TrimSpace(req.Binary) != "" {
		writeUpdateJSON(w, http.StatusBadRequest, updateResponse{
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
		writeUpdateJSON(
			w,
			http.StatusBadRequest,
			updateResponse{Status: "error", Message: "unsupported update channel"},
		)
		return
	}

	if !h.updateInFlight.CompareAndSwap(false, true) {
		writeUpdateJSON(w, http.StatusConflict, updateResponse{Status: "error", Message: "update already in progress"})
		return
	}
	defer h.updateInFlight.Store(false)

	if err := applyOfficialUpdate(channel, updateTargetBinary); err != nil {
		writeUpdateJSON(w, http.StatusInternalServerError, updateResponse{Status: "error", Message: err.Error()})
		return
	}

	writeUpdateJSON(
		w,
		http.StatusOK,
		updateResponse{Status: "ok", Message: "update applied; restart to use new version"},
	)
}

func (h *Handler) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	channel := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("channel")))
	switch channel {
	case "":
		channel = "stable"
	case "stable", "nightly":
	default:
		writeUpdateJSON(
			w,
			http.StatusBadRequest,
			updateResponse{Status: "error", Message: "unsupported update channel"},
		)
		return
	}

	current := strings.TrimSpace(config.Version)
	resp := updateCheckResponse{
		Channel:           channel,
		CurrentVersion:    current,
		RollbackAvailable: checkRollbackAvailable(),
	}

	info, err := checkLatestRelease(channel)
	if err != nil {
		resp.Error = err.Error()
		writeUpdateJSON(w, http.StatusOK, resp)
		return
	}

	resp.LatestVersion = info.TagName
	resp.ReleaseURL = info.HTMLURL
	resp.PublishedAt = info.PublishedAt
	resp.UpdateAvailable = isNewerVersionTag(current, info.TagName)
	writeUpdateJSON(w, http.StatusOK, resp)
}

func isNewerVersionTag(current, latest string) bool {
	c := strings.TrimPrefix(strings.TrimSpace(current), "v")
	l := strings.TrimPrefix(strings.TrimSpace(latest), "v")
	if l == "" {
		return false
	}
	if c == "" || strings.EqualFold(c, "dev") {
		return true
	}
	return c != l
}

func (h *Handler) handleUpdateRollback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeUpdateJSON(w, http.StatusMethodNotAllowed, updateResponse{Status: "error", Message: "method not allowed"})
		return
	}

	if !checkRollbackAvailable() {
		writeUpdateJSON(
			w,
			http.StatusNotFound,
			updateResponse{Status: "error", Message: "no rollback backup available"},
		)
		return
	}

	if !h.updateInFlight.CompareAndSwap(false, true) {
		writeUpdateJSON(w, http.StatusConflict, updateResponse{Status: "error", Message: "update already in progress"})
		return
	}
	defer h.updateInFlight.Store(false)

	if err := rollbackBinary(); err != nil {
		writeUpdateJSON(w, http.StatusInternalServerError, updateResponse{Status: "error", Message: err.Error()})
		return
	}

	writeUpdateJSON(
		w,
		http.StatusOK,
		updateResponse{Status: "ok", Message: "rollback applied; restart to use previous version"},
	)
}
