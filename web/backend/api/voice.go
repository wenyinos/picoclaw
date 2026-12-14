package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/audio/tts"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
)

type voiceProviderConfigResponse struct {
	BaseURL             string   `json:"base_url"`
	Model               string   `json:"model"`
	DesignModel         string   `json:"design_model,omitempty"`
	DefaultMode         string   `json:"default_mode"`
	DefaultVoice        string   `json:"default_voice"`
	DefaultStyle        string   `json:"default_style,omitempty"`
	VoiceDesign         string   `json:"voice_design,omitempty"`
	VoiceDesignMode     string   `json:"voice_design_mode"`
	DefaultInstruction  string   `json:"default_instruction,omitempty"`
	InstructionMode     string   `json:"instruction_mode"`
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
	VoiceDesignMode     string  `json:"voice_design_mode"`
	DefaultInstruction  string  `json:"default_instruction"`
	InstructionMode     string  `json:"instruction_mode"`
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

type voiceTestRequest struct {
	Provider string                    `json:"provider"`
	Profile  voiceProviderConfigUpdate `json:"profile"`
}

type voiceTestResponse struct {
	OK         bool   `json:"ok"`
	Provider   string `json:"provider"`
	LatencyMS  int64  `json:"latency_ms"`
	AudioBytes int64  `json:"audio_bytes"`
}

const (
	voiceTestText              = "PicoClaw 语音配置检测成功。"
	voiceTestDesignDescription = "自然清晰的女声，语速适中"
	voiceTestStyleInstruction  = "温柔自然，语速适中"
)

func (h *Handler) registerVoiceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/voice/config", h.handleGetVoiceConfig)
	mux.HandleFunc("PUT /api/voice/config", h.handleUpdateVoiceConfig)
	mux.HandleFunc("POST /api/voice/test", h.handleTestVoiceConfig)
	mux.HandleFunc("POST /api/voice/cache/clean", h.handleCleanVoiceCache)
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
		profile, err := mergeVoiceProviderConfig(cfg.Voice.TTS.Providers[providerID], providerID, requested)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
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

func (h *Handler) handleCleanVoiceCache(w http.ResponseWriter, _ *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, "Failed to load config", http.StatusInternalServerError)
		return
	}
	result, err := media.CleanupTTSCache(
		media.WorkspaceMediaDir(cfg.WorkspacePath()),
		time.Minute,
	)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to clean audio cache: %v", err), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"removed_files": result.RemovedFiles,
		"freed_bytes":   result.FreedBytes,
	})
}

func (h *Handler) handleTestVoiceConfig(w http.ResponseWriter, r *http.Request) {
	var request voiceTestRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&request); err != nil {
		http.Error(w, fmt.Sprintf("Invalid JSON: %v", err), http.StatusBadRequest)
		return
	}
	providerID := strings.TrimSpace(request.Provider)
	if _, ok := tts.ProviderPresetByID(providerID); !ok {
		http.Error(w, fmt.Sprintf("Unsupported voice provider %q", providerID), http.StatusBadRequest)
		return
	}

	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, "Failed to load config", http.StatusInternalServerError)
		return
	}
	profile, err := mergeVoiceProviderConfig(cfg.Voice.TTS.Providers[providerID], providerID, request.Profile)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	provider, err := tts.NewProviderFromProfile(providerID, profile)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	started := time.Now()
	var audioBytes int64
	if requestProvider, ok := provider.(tts.RequestTTSProvider); ok {
		synthesis := tts.SynthesisRequest{Text: voiceTestText}
		if designMode, ok := provider.(tts.VoiceDesignModeProvider); ok &&
			designMode.VoiceDesignMode() == tts.VoiceDesignModeAuto {
			synthesis.VoiceDescription = voiceTestDesignDescription
		}
		if instructionMode, ok := provider.(tts.VoiceInstructionModeProvider); ok &&
			instructionMode.VoiceInstructionMode() == tts.InstructionModeAuto {
			synthesis.Style = voiceTestStyleInstruction
		}
		result, synthErr := requestProvider.SynthesizeWithRequest(r.Context(), synthesis)
		if synthErr != nil {
			status, message := voiceTestHTTPError(synthErr)
			http.Error(w, message, status)
			return
		}
		audioBytes, synthErr = io.Copy(io.Discard, result.Stream)
		_ = result.Stream.Close()
		if synthErr != nil {
			http.Error(w, fmt.Sprintf("Failed to read synthesized audio: %v", synthErr), http.StatusBadGateway)
			return
		}
	} else {
		stream, synthErr := provider.Synthesize(r.Context(), voiceTestText)
		if synthErr != nil {
			status, message := voiceTestHTTPError(synthErr)
			http.Error(w, message, status)
			return
		}
		audioBytes, synthErr = io.Copy(io.Discard, stream)
		_ = stream.Close()
		if synthErr != nil {
			http.Error(w, fmt.Sprintf("Failed to read synthesized audio: %v", synthErr), http.StatusBadGateway)
			return
		}
	}
	if audioBytes == 0 {
		http.Error(w, "TTS provider returned empty audio", http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(voiceTestResponse{
		OK:         true,
		Provider:   providerID,
		LatencyMS:  time.Since(started).Milliseconds(),
		AudioBytes: audioBytes,
	})
}

func voiceTestHTTPError(err error) (int, string) {
	var httpErr *tts.TTSHTTPError
	if errors.As(err, &httpErr) {
		status := http.StatusBadGateway
		switch httpErr.Category {
		case tts.TTSHTTPCategoryAuth:
			if httpErr.StatusCode == http.StatusForbidden {
				status = http.StatusForbidden
			} else {
				status = http.StatusUnauthorized
			}
		case tts.TTSHTTPCategoryRateLimit:
			status = http.StatusTooManyRequests
		case tts.TTSHTTPCategoryTransient:
			status = http.StatusBadGateway
		case tts.TTSHTTPCategoryRequest:
			status = http.StatusBadRequest
		default:
			switch {
			case httpErr.StatusCode >= 500:
				status = http.StatusBadGateway
			case httpErr.StatusCode >= 400:
				status = http.StatusBadRequest
			}
		}
		return status, httpErr.Error()
	}
	return http.StatusBadGateway, err.Error()
}

func mergeVoiceProviderConfig(
	profile config.VoiceTTSProviderConfig,
	providerID string,
	requested voiceProviderConfigUpdate,
) (config.VoiceTTSProviderConfig, error) {
	if _, ok := tts.ProviderPresetByID(providerID); !ok {
		return profile, fmt.Errorf("unsupported voice provider %q", providerID)
	}
	profile.BaseURL = strings.TrimSpace(requested.BaseURL)
	profile.Model = strings.TrimSpace(requested.Model)
	profile.DesignModel = strings.TrimSpace(requested.DesignModel)
	profile.DefaultMode = strings.ToLower(strings.TrimSpace(requested.DefaultMode))
	profile.DefaultVoice = strings.TrimSpace(requested.DefaultVoice)
	profile.DefaultStyle = strings.TrimSpace(requested.DefaultStyle)
	profile.VoiceDesign = strings.TrimSpace(requested.VoiceDesign)
	profile.VoiceDesignMode = strings.ToLower(strings.TrimSpace(requested.VoiceDesignMode))
	profile.DefaultInstruction = strings.TrimSpace(requested.DefaultInstruction)
	profile.InstructionMode = strings.ToLower(strings.TrimSpace(requested.InstructionMode))
	profile.OptimizeTextPreview = requested.OptimizeTextPreview
	profile.SampleRate = requested.SampleRate
	if providerID == tts.ProviderQwenAudio || providerID == tts.ProviderVoiceStudio {
		profile.SampleRate = 24000
	} else {
		profile.SampleRate = 0
	}
	if providerID == tts.ProviderMimo &&
		strings.EqualFold(profile.DefaultMode, tts.ModeDesign) &&
		tts.EffectiveVoiceDesignMode(profile.VoiceDesignMode) == tts.VoiceDesignModeCustom &&
		profile.VoiceDesign == "" {
		return profile, fmt.Errorf("MiMo voice design description is required for custom-preset design mode")
	}
	if (providerID == tts.ProviderQwenAudio || providerID == tts.ProviderVoiceStudio) &&
		strings.EqualFold(profile.DefaultMode, tts.ModeStyle) &&
		tts.EffectiveInstructionMode(profile.InstructionMode) == tts.InstructionModeCustom &&
		profile.DefaultInstruction == "" {
		label := "Qwen"
		if providerID == tts.ProviderVoiceStudio {
			label = "Voice Studio"
		}
		return profile, fmt.Errorf("%s default instruction is required for custom-preset style mode", label)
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
			return profile, fmt.Errorf("%s: %w", providerID, err)
		}
	}
	return profile, nil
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
			VoiceDesignMode:     tts.EffectiveVoiceDesignMode(profile.VoiceDesignMode),
			DefaultInstruction:  profile.DefaultInstruction,
			InstructionMode:     tts.EffectiveInstructionMode(profile.InstructionMode),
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
