package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/sipeed/picoclaw/pkg/audio/tts"
	"github.com/sipeed/picoclaw/pkg/config"
)

type voiceProviderConfigResponse struct {
	BaseURL             string   `json:"base_url"`
	Model               string   `json:"model"`
	DesignModel         string   `json:"design_model,omitempty"`
	DefaultMode         string   `json:"default_mode"`
	DefaultVoice        string   `json:"default_voice"`
	DefaultStyle        string   `json:"default_style,omitempty"`
	VoiceDesign         string   `json:"voice_design,omitempty"`
	DefaultInstruction  string   `json:"default_instruction,omitempty"`
	OptimizeTextPreview bool     `json:"optimize_text_preview"`
	SampleRate          int      `json:"sample_rate,omitempty"`
	APIKeySet           bool     `json:"api_key_set"`
	SupportedModes      []string `json:"supported_modes"`
}

type voiceCleanupConfigResponse struct {
	Enabled  bool `json:"enabled"`
	MaxAge   int  `json:"max_age_minutes"`
	Interval int  `json:"interval_minutes"`
}

type voiceConfigResponse struct {
	Enabled        bool                                   `json:"enabled"`
	ActiveProvider string                                 `json:"active_provider"`
	Providers      map[string]voiceProviderConfigResponse `json:"providers"`
	Presets        []tts.ProviderPreset                   `json:"presets"`
	MediaCleanup   voiceCleanupConfigResponse             `json:"media_cleanup"`
	Ready          bool                                   `json:"ready"`
	Reason         string                                 `json:"reason,omitempty"`
}

type voiceProviderConfigUpdate struct {
	BaseURL             string  `json:"base_url"`
	Model               string  `json:"model"`
	DesignModel         string  `json:"design_model"`
	DefaultMode         string  `json:"default_mode"`
	DefaultVoice        string  `json:"default_voice"`
	DefaultStyle        string  `json:"default_style"`
	VoiceDesign         string  `json:"voice_design"`
	DefaultInstruction  string  `json:"default_instruction"`
	OptimizeTextPreview bool    `json:"optimize_text_preview"`
	SampleRate          int     `json:"sample_rate"`
	APIKey              *string `json:"api_key"`
	ClearAPIKey         bool    `json:"clear_api_key"`
}

type voiceCleanupConfigUpdate struct {
	Enabled  bool `json:"enabled"`
	MaxAge   int  `json:"max_age_minutes"`
	Interval int  `json:"interval_minutes"`
}

type voiceConfigUpdate struct {
	Enabled        bool                                 `json:"enabled"`
	ActiveProvider string                               `json:"active_provider"`
	Providers      map[string]voiceProviderConfigUpdate `json:"providers"`
	MediaCleanup   voiceCleanupConfigUpdate             `json:"media_cleanup"`
}

func (h *Handler) registerVoiceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/voice/config", h.handleGetVoiceConfig)
	mux.HandleFunc("PUT /api/voice/config", h.handleUpdateVoiceConfig)
}

func (h *Handler) handleGetVoiceConfig(w http.ResponseWriter, _ *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, "Failed to load config", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(buildVoiceConfigResponse(cfg)); err != nil {
		http.Error(w, "Failed to encode response", http.StatusInternalServerError)
	}
}

func (h *Handler) handleUpdateVoiceConfig(w http.ResponseWriter, r *http.Request) {
	h.configMu.Lock()
	defer h.configMu.Unlock()

	var update voiceConfigUpdate
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&update); err != nil {
		http.Error(w, fmt.Sprintf("Invalid JSON: %v", err), http.StatusBadRequest)
		return
	}

	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, "Failed to load config", http.StatusInternalServerError)
		return
	}

	active := strings.TrimSpace(update.ActiveProvider)
	if active != "" {
		if _, ok := tts.ProviderPresetByID(active); !ok {
			http.Error(w, fmt.Sprintf("Unsupported voice provider %q", active), http.StatusBadRequest)
			return
		}
	}

	if cfg.Voice.TTS.Providers == nil {
		cfg.Voice.TTS.Providers = make(map[string]config.VoiceTTSProviderConfig)
	}
	for providerID, requested := range update.Providers {
		if _, ok := tts.ProviderPresetByID(providerID); !ok {
			http.Error(w, fmt.Sprintf("Unsupported voice provider %q", providerID), http.StatusBadRequest)
			return
		}
		profile := cfg.Voice.TTS.Providers[providerID]
		profile.BaseURL = strings.TrimSpace(requested.BaseURL)
		profile.Model = strings.TrimSpace(requested.Model)
		profile.DesignModel = strings.TrimSpace(requested.DesignModel)
		profile.DefaultMode = strings.ToLower(strings.TrimSpace(requested.DefaultMode))
		profile.DefaultVoice = strings.TrimSpace(requested.DefaultVoice)
		profile.DefaultStyle = strings.TrimSpace(requested.DefaultStyle)
		profile.VoiceDesign = strings.TrimSpace(requested.VoiceDesign)
		profile.DefaultInstruction = strings.TrimSpace(requested.DefaultInstruction)
		profile.OptimizeTextPreview = requested.OptimizeTextPreview
		profile.SampleRate = requested.SampleRate
		if providerID == tts.ProviderQwenAudio {
			profile.SampleRate = 24000
		} else {
			profile.SampleRate = 0
		}
		if requested.ClearAPIKey {
			profile.APIKey = config.SecureString{}
		} else if requested.APIKey != nil {
			key := strings.TrimSpace(*requested.APIKey)
			if key != "" {
				profile.APIKey = *config.NewSecureString(key)
			}
		}

		if profile.BaseURL != "" {
			if err := tts.ValidateProviderBaseURL(providerID, profile.BaseURL); err != nil {
				http.Error(w, fmt.Sprintf("%s: %v", providerID, err), http.StatusBadRequest)
				return
			}
		}
		cfg.Voice.TTS.Providers[providerID] = profile
	}
	cfg.Voice.TTS.ActiveProvider = active

	cfg.Tools.SendTTS.Enabled = update.Enabled
	cfg.Tools.MediaCleanup.Enabled = update.MediaCleanup.Enabled
	cfg.Tools.MediaCleanup.MaxAge = update.MediaCleanup.MaxAge
	cfg.Tools.MediaCleanup.Interval = update.MediaCleanup.Interval

	if cfg.Tools.MediaCleanup.Enabled &&
		(cfg.Tools.MediaCleanup.MaxAge <= 0 || cfg.Tools.MediaCleanup.Interval <= 0) {
		http.Error(w, "Media cleanup age and interval must be greater than zero", http.StatusBadRequest)
		return
	}
	if update.Enabled {
		if err := tts.ValidateConfiguredProvider(cfg); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}

	if err := config.SaveConfig(h.configPath, cfg); err != nil {
		http.Error(w, "Failed to save config", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func buildVoiceConfigResponse(cfg *config.Config) voiceConfigResponse {
	response := voiceConfigResponse{
		Enabled:        cfg.Tools.IsToolEnabled("send_tts"),
		ActiveProvider: strings.TrimSpace(cfg.Voice.TTS.ActiveProvider),
		Providers:      make(map[string]voiceProviderConfigResponse),
		Presets:        tts.ProviderPresets(),
		MediaCleanup: voiceCleanupConfigResponse{
			Enabled:  cfg.Tools.MediaCleanup.Enabled,
			MaxAge:   cfg.Tools.MediaCleanup.MaxAge,
			Interval: cfg.Tools.MediaCleanup.Interval,
		},
	}
	for _, preset := range tts.ProviderPresets() {
		profile := cfg.Voice.TTS.Providers[preset.ID]
		response.Providers[preset.ID] = voiceProviderConfigResponse{
			BaseURL:             profile.BaseURL,
			Model:               profile.Model,
			DesignModel:         profile.DesignModel,
			DefaultMode:         profile.DefaultMode,
			DefaultVoice:        profile.DefaultVoice,
			DefaultStyle:        profile.DefaultStyle,
			VoiceDesign:         profile.VoiceDesign,
			DefaultInstruction:  profile.DefaultInstruction,
			OptimizeTextPreview: profile.OptimizeTextPreview,
			SampleRate:          profile.SampleRate,
			APIKeySet:           strings.TrimSpace(profile.APIKey.String()) != "",
			SupportedModes:      preset.SupportedModes,
		}
	}
	if response.Enabled {
		if err := tts.ValidateConfiguredProvider(cfg); err != nil {
			response.Reason = err.Error()
		} else {
			response.Ready = true
		}
	} else {
		response.Reason = "voice synthesis is disabled"
	}
	return response
}
