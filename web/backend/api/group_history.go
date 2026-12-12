package api

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/sipeed/picoclaw/pkg/config"
)

type groupHistoryImageInput struct {
	Enabled             bool  `json:"enabled"`
	MaxSourceBytes      int64 `json:"max_source_bytes"`
	MaxImagesPerMessage int   `json:"max_images_per_message"`
	MaxModelImageBytes  int64 `json:"max_model_image_bytes"`
	MaxTotalModelBytes  int64 `json:"max_total_model_bytes"`
}

type groupHistorySettings struct {
	Enabled              bool                   `json:"enabled"`
	GroupFileEnabled     bool                   `json:"group_file_enabled"`
	RetentionDays        int                    `json:"retention_days"`
	MaxFileBytes         int64                  `json:"max_file_bytes"`
	InjectIntoContext    bool                   `json:"inject_into_context"`
	InjectRecentMessages int                    `json:"inject_recent_messages"`
	InjectMaxChars       int                    `json:"inject_max_chars"`
	ImageInput           groupHistoryImageInput `json:"image_input"`
}

func (h *Handler) registerGroupHistoryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/tools/group-history", h.handleGetGroupHistorySettings)
	mux.HandleFunc("PUT /api/tools/group-history", h.handleUpdateGroupHistorySettings)
}

func (h *Handler) handleGetGroupHistorySettings(w http.ResponseWriter, _ *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, "Failed to load config", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(groupHistorySettingsFromConfig(cfg))
}

func (h *Handler) handleUpdateGroupHistorySettings(w http.ResponseWriter, r *http.Request) {
	h.configMu.Lock()
	defer h.configMu.Unlock()

	var update groupHistorySettings
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&update); err != nil {
		http.Error(w, fmt.Sprintf("Invalid JSON: %v", err), http.StatusBadRequest)
		return
	}
	if update.RetentionDays < 0 || update.RetentionDays > 365 {
		http.Error(w, "retention_days must be between 0 and 365", http.StatusBadRequest)
		return
	}
	if update.MaxFileBytes < 0 {
		http.Error(w, "max_file_bytes must not be negative", http.StatusBadRequest)
		return
	}
	if update.InjectRecentMessages < 0 || update.InjectRecentMessages > 100 {
		http.Error(w, "inject_recent_messages must be between 0 and 100", http.StatusBadRequest)
		return
	}
	if update.InjectMaxChars < 0 || update.InjectMaxChars > 20000 {
		http.Error(w, "inject_max_chars must be between 0 and 20000", http.StatusBadRequest)
		return
	}

	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, "Failed to load config", http.StatusInternalServerError)
		return
	}
	gh := &cfg.Tools.GroupHistory
	gh.Enabled = update.Enabled
	cfg.Tools.GroupFile.Enabled = update.GroupFileEnabled
	gh.RetentionDays = update.RetentionDays
	gh.MaxFileBytes = update.MaxFileBytes
	gh.InjectIntoContext = update.InjectIntoContext
	gh.InjectRecentMessages = update.InjectRecentMessages
	gh.InjectMaxChars = update.InjectMaxChars

	ii := &cfg.Tools.ImageInput
	enabled := update.ImageInput.Enabled
	ii.Enabled = &enabled
	ii.MaxSourceBytes = update.ImageInput.MaxSourceBytes
	ii.MaxImagesPerMessage = update.ImageInput.MaxImagesPerMessage
	ii.MaxModelImageBytes = update.ImageInput.MaxModelImageBytes
	ii.MaxTotalModelBytes = update.ImageInput.MaxTotalModelBytes

	if err := config.SaveConfig(h.configPath, cfg); err != nil {
		http.Error(w, "Failed to save config", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func groupHistorySettingsFromConfig(cfg *config.Config) groupHistorySettings {
	gh := cfg.Tools.GroupHistory
	ii := cfg.Tools.ImageInput
	return groupHistorySettings{
		Enabled:              gh.Enabled,
		GroupFileEnabled:     cfg.Tools.GroupFile.Enabled,
		RetentionDays:        gh.EffectiveRetentionDays(),
		MaxFileBytes:         gh.EffectiveMaxFileBytes(),
		InjectIntoContext:    gh.InjectIntoContext,
		InjectRecentMessages: gh.EffectiveInjectRecentMessages(),
		InjectMaxChars:       gh.EffectiveInjectMaxChars(),
		ImageInput: groupHistoryImageInput{
			Enabled:             ii.IsEnabled(),
			MaxSourceBytes:      ii.EffectiveMaxSourceBytes(),
			MaxImagesPerMessage: ii.EffectiveMaxImagesPerMessage(),
			MaxModelImageBytes:  ii.EffectiveMaxModelImageBytes(),
			MaxTotalModelBytes:  ii.EffectiveMaxTotalModelBytes(),
		},
	}
}
