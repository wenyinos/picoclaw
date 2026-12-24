package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
)

// mediaProviderConfig is the redacted provider shape returned to the
// dashboard. API keys and app IDs are only reported as *_set booleans.
type mediaProviderConfig struct {
	BaseURL                string `json:"base_url,omitempty"`
	SubmitPath             string `json:"submit_path,omitempty"`
	QueryPath              string `json:"query_path,omitempty"`
	ShortPath              string `json:"short_path,omitempty"`
	FilePath               string `json:"file_path,omitempty"`
	StreamPath             string `json:"stream_path,omitempty"`
	FileBaseURL            string `json:"file_base_url,omitempty"`
	Model                  string `json:"model,omitempty"`
	Language               string `json:"language,omitempty"`
	TaskID                 int    `json:"task_id,omitempty"`
	Size                   string `json:"size,omitempty"`
	TimeoutSeconds         int    `json:"timeout_seconds,omitempty"`
	PollIntervalSeconds    int    `json:"poll_interval_seconds,omitempty"`
	DownloadTimeoutSeconds int    `json:"download_timeout_seconds,omitempty"`
	PublicBaseURL          string `json:"public_base_url,omitempty"`
	DeviceUUID             string `json:"device_uuid,omitempty"`
	APIKeySet              bool   `json:"api_key_set"`
	AppIDSet               bool   `json:"app_id_set"`
}

// mediaProviderUpdate is the dashboard write shape. APIKey/AppID are only
// applied when non-empty; ClearAPIKey/ClearAppID explicitly remove stored
// credentials.
type mediaProviderUpdate struct {
	BaseURL                string  `json:"base_url"`
	SubmitPath             string  `json:"submit_path"`
	QueryPath              string  `json:"query_path"`
	ShortPath              string  `json:"short_path"`
	FilePath               string  `json:"file_path"`
	StreamPath             string  `json:"stream_path"`
	FileBaseURL            string  `json:"file_base_url"`
	Model                  string  `json:"model"`
	Language               string  `json:"language"`
	TaskID                 int     `json:"task_id"`
	Size                   string  `json:"size"`
	TimeoutSeconds         int     `json:"timeout_seconds"`
	PollIntervalSeconds    int     `json:"poll_interval_seconds"`
	DownloadTimeoutSeconds int     `json:"download_timeout_seconds"`
	PublicBaseURL          string  `json:"public_base_url"`
	DeviceUUID             string  `json:"device_uuid"`
	APIKey                 *string `json:"api_key,omitempty"`
	AppID                  *string `json:"app_id,omitempty"`
	ClearAPIKey            bool    `json:"clear_api_key,omitempty"`
	ClearAppID             bool    `json:"clear_app_id,omitempty"`
}

type mediaImageConfig struct {
	ActiveProvider string                         `json:"active_provider"`
	Providers      map[string]mediaProviderConfig `json:"providers"`
}

type mediaASRConfig struct {
	AutoTranscribeInbound bool                           `json:"auto_transcribe_inbound"`
	ActiveProvider        string                         `json:"active_provider"`
	Providers             map[string]mediaProviderConfig `json:"providers"`
}

type mediaConfigResponse struct {
	GenerateImage   mediaImageConfig `json:"generate_image"`
	TranscribeAudio mediaASRConfig   `json:"transcribe_audio"`
}

type mediaImageUpdate struct {
	ActiveProvider string                         `json:"active_provider"`
	Providers      map[string]mediaProviderUpdate `json:"providers"`
}

type mediaASRUpdate struct {
	AutoTranscribeInbound bool                           `json:"auto_transcribe_inbound"`
	ActiveProvider        string                         `json:"active_provider"`
	Providers             map[string]mediaProviderUpdate `json:"providers"`
}

type mediaConfigUpdate struct {
	GenerateImage   *mediaImageUpdate `json:"generate_image,omitempty"`
	TranscribeAudio *mediaASRUpdate   `json:"transcribe_audio,omitempty"`
}

func (h *Handler) handleGetMediaConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to load config: %v", err), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(buildMediaConfigResponse(cfg)); err != nil {
		http.Error(w, "Failed to encode response", http.StatusInternalServerError)
	}
}

func (h *Handler) handleUpdateMediaConfig(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSONBody[mediaConfigUpdate](w, r, defaultMaxJSONBodyBytes)
	if err != nil {
		writeBodyDecodeError(w, err)
		return
	}
	var badRequestErr error
	err = h.updateConfigLocked(r.Context(), func(cfg *config.Config) error {
		if req.GenerateImage != nil {
			if err := applyGenerateImageConfig(cfg, req.GenerateImage); err != nil {
				badRequestErr = err
				return errConfigValidationFailed
			}
		}
		if req.TranscribeAudio != nil {
			if err := applyTranscribeAudioConfig(cfg, req.TranscribeAudio); err != nil {
				badRequestErr = err
				return errConfigValidationFailed
			}
		}
		return nil
	})
	if badRequestErr != nil {
		http.Error(w, badRequestErr.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to save config: %v", err), http.StatusInternalServerError)
		return
	}
	cfg, loadErr := config.LoadConfig(h.configPath)
	if loadErr != nil {
		http.Error(w, fmt.Sprintf("Failed to reload config: %v", loadErr), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(buildMediaConfigResponse(cfg)); err != nil {
		http.Error(w, "Failed to encode response", http.StatusInternalServerError)
	}
}

func buildMediaConfigResponse(cfg *config.Config) mediaConfigResponse {
	imageProviders := make(map[string]mediaProviderConfig, len(cfg.Tools.GenerateImage.Providers))
	for id, profile := range cfg.Tools.GenerateImage.Providers {
		imageProviders[id] = mediaProviderConfig{
			BaseURL:                profile.BaseURL,
			SubmitPath:             profile.SubmitPath,
			QueryPath:              profile.QueryPath,
			FileBaseURL:            profile.FileBaseURL,
			Model:                  profile.Model,
			TaskID:                 profile.TaskID,
			Size:                   profile.Size,
			TimeoutSeconds:         profile.TimeoutSeconds,
			PollIntervalSeconds:    profile.PollIntervalSeconds,
			DownloadTimeoutSeconds: profile.DownloadTimeoutSeconds,
			APIKeySet:              profile.APIKey.String() != "",
			AppIDSet:               profile.AppID.String() != "",
		}
	}
	asrProviders := make(map[string]mediaProviderConfig, len(cfg.Tools.TranscribeAudio.Providers))
	for id, profile := range cfg.Tools.TranscribeAudio.Providers {
		asrProviders[id] = mediaProviderConfig{
			BaseURL:             profile.BaseURL,
			ShortPath:           profile.ShortPath,
			FilePath:            profile.FilePath,
			QueryPath:           profile.QueryPath,
			StreamPath:          profile.StreamPath,
			Model:               profile.Model,
			Language:            profile.Language,
			TimeoutSeconds:      profile.TimeoutSeconds,
			PollIntervalSeconds: profile.PollIntervalSeconds,
			PublicBaseURL:       profile.PublicBaseURL,
			DeviceUUID:          profile.DeviceUUID,
			APIKeySet:           profile.APIKey.String() != "",
			AppIDSet:            profile.AppID.String() != "",
		}
	}
	return mediaConfigResponse{
		GenerateImage: mediaImageConfig{
			ActiveProvider: cfg.Tools.GenerateImage.ActiveProvider,
			Providers:      imageProviders,
		},
		TranscribeAudio: mediaASRConfig{
			AutoTranscribeInbound: cfg.Tools.TranscribeAudio.AutoTranscribeInbound,
			ActiveProvider:        cfg.Tools.TranscribeAudio.ActiveProvider,
			Providers:             asrProviders,
		},
	}
}

func applyGenerateImageConfig(cfg *config.Config, update *mediaImageUpdate) error {
	if update == nil {
		return nil
	}
	active := strings.TrimSpace(update.ActiveProvider)
	if active == "" {
		return fmt.Errorf("generate_image active_provider is required")
	}
	profile, ok := update.Providers[active]
	if !ok {
		return fmt.Errorf("generate_image provider %q is missing from providers", active)
	}
	if err := validateImageProviderUpdate(profile); err != nil {
		return err
	}
	cfg.Tools.GenerateImage.ActiveProvider = active
	if cfg.Tools.GenerateImage.Providers == nil {
		cfg.Tools.GenerateImage.Providers = make(map[string]config.GenerateImageProviderConfig)
	}
	for id, patch := range update.Providers {
		if err := validateImageProviderUpdate(patch); err != nil {
			return err
		}
		current, exists := cfg.Tools.GenerateImage.Providers[id]
		if !exists {
			current = config.GenerateImageProviderConfig{}
		}
		if strings.TrimSpace(patch.BaseURL) != "" {
			current.BaseURL = strings.TrimSpace(patch.BaseURL)
		}
		if patch.SubmitPath != "" {
			current.SubmitPath = strings.TrimSpace(patch.SubmitPath)
		}
		if patch.QueryPath != "" {
			current.QueryPath = strings.TrimSpace(patch.QueryPath)
		}
		if patch.FileBaseURL != "" {
			current.FileBaseURL = strings.TrimSpace(patch.FileBaseURL)
		}
		if patch.Model != "" {
			current.Model = strings.TrimSpace(patch.Model)
		}
		if patch.TaskID > 0 {
			current.TaskID = patch.TaskID
		}
		if size := strings.TrimSpace(patch.Size); size != "" {
			current.Size = size
		}
		if patch.TimeoutSeconds > 0 {
			current.TimeoutSeconds = patch.TimeoutSeconds
		}
		if patch.PollIntervalSeconds > 0 {
			current.PollIntervalSeconds = patch.PollIntervalSeconds
		}
		if patch.DownloadTimeoutSeconds > 0 {
			current.DownloadTimeoutSeconds = patch.DownloadTimeoutSeconds
		}
		current.APIKey = applySecret(current.APIKey, patch.APIKey, patch.ClearAPIKey)
		current.AppID = applySecret(current.AppID, patch.AppID, patch.ClearAppID)
		cfg.Tools.GenerateImage.Providers[id] = current
	}
	return nil
}

func applyTranscribeAudioConfig(cfg *config.Config, update *mediaASRUpdate) error {
	if update == nil {
		return nil
	}
	active := strings.TrimSpace(update.ActiveProvider)
	if active == "" {
		return fmt.Errorf("transcribe_audio active_provider is required")
	}
	if _, ok := update.Providers[active]; !ok {
		return fmt.Errorf("transcribe_audio provider %q is missing from providers", active)
	}
	cfg.Tools.TranscribeAudio.ActiveProvider = active
	cfg.Tools.TranscribeAudio.AutoTranscribeInbound = update.AutoTranscribeInbound
	if cfg.Tools.TranscribeAudio.Providers == nil {
		cfg.Tools.TranscribeAudio.Providers = make(map[string]config.TranscribeAudioProviderConfig)
	}
	for id, patch := range update.Providers {
		if err := validateASRProviderUpdate(patch); err != nil {
			return err
		}
		current, exists := cfg.Tools.TranscribeAudio.Providers[id]
		if !exists {
			current = config.TranscribeAudioProviderConfig{}
		}
		if strings.TrimSpace(patch.BaseURL) != "" {
			current.BaseURL = strings.TrimSpace(patch.BaseURL)
		}
		if patch.ShortPath != "" {
			current.ShortPath = strings.TrimSpace(patch.ShortPath)
		}
		if patch.FilePath != "" {
			current.FilePath = strings.TrimSpace(patch.FilePath)
		}
		if patch.QueryPath != "" {
			current.QueryPath = strings.TrimSpace(patch.QueryPath)
		}
		if patch.StreamPath != "" {
			current.StreamPath = strings.TrimSpace(patch.StreamPath)
		}
		if patch.Model != "" {
			current.Model = strings.TrimSpace(patch.Model)
		}
		if patch.Language != "" {
			current.Language = strings.ToLower(strings.TrimSpace(patch.Language))
		}
		current.PublicBaseURL = strings.TrimSpace(patch.PublicBaseURL)
		if patch.TimeoutSeconds > 0 {
			current.TimeoutSeconds = patch.TimeoutSeconds
		}
		if patch.PollIntervalSeconds > 0 {
			current.PollIntervalSeconds = patch.PollIntervalSeconds
		}
		current.DeviceUUID = strings.TrimSpace(patch.DeviceUUID)
		current.APIKey = applySecret(current.APIKey, patch.APIKey, patch.ClearAPIKey)
		current.AppID = applySecret(current.AppID, patch.AppID, patch.ClearAppID)
		cfg.Tools.TranscribeAudio.Providers[id] = current
	}
	return nil
}

func validateImageProviderUpdate(patch mediaProviderUpdate) error {
	if _, err := validateOptionalHTTPURL(patch.BaseURL, "generate_image base_url"); err != nil {
		return err
	}
	if _, err := validateOptionalHTTPURL(patch.FileBaseURL, "generate_image file_base_url"); err != nil {
		return err
	}
	for name, path := range map[string]string{
		"submit_path": patch.SubmitPath,
		"query_path":  patch.QueryPath,
	} {
		if path != "" && !strings.HasPrefix(strings.TrimSpace(path), "/") {
			return fmt.Errorf("generate_image %s must start with /", name)
		}
	}
	if patch.TaskID < 0 {
		return fmt.Errorf("generate_image task_id must be positive")
	}
	if patch.Size != "" {
		switch strings.ToUpper(strings.TrimSpace(patch.Size)) {
		case "1K", "2K", "3K", "4K":
		default:
			return fmt.Errorf("generate_image size must be one of 1K, 2K, 3K, 4K")
		}
	}
	return validateTimeout(patch.TimeoutSeconds, patch.PollIntervalSeconds, patch.DownloadTimeoutSeconds)
}

func validateASRProviderUpdate(patch mediaProviderUpdate) error {
	if _, err := validateOptionalHTTPURL(patch.BaseURL, "transcribe_audio base_url"); err != nil {
		return err
	}
	if patch.PublicBaseURL != "" {
		if _, err := validateOptionalHTTPURL(patch.PublicBaseURL, "transcribe_audio public_base_url"); err != nil {
			return err
		}
	}
	if patch.Language != "" {
		switch strings.ToLower(strings.TrimSpace(patch.Language)) {
		case "auto", "zh", "en":
		default:
			return fmt.Errorf("transcribe_audio language must be auto, zh, or en")
		}
	}
	for name, path := range map[string]string{
		"short_path":  patch.ShortPath,
		"file_path":   patch.FilePath,
		"query_path":  patch.QueryPath,
		"stream_path": patch.StreamPath,
	} {
		if path != "" && !strings.HasPrefix(strings.TrimSpace(path), "/") {
			return fmt.Errorf("transcribe_audio %s must start with /", name)
		}
	}
	return validateTimeout(patch.TimeoutSeconds, patch.PollIntervalSeconds, 0)
}

func validateTimeout(timeout, poll, download int) error {
	if timeout != 0 && (timeout < 60 || timeout > 1800) {
		return fmt.Errorf("timeout_seconds must be between 60 and 1800")
	}
	if poll != 0 && (poll < 1 || poll > 10) {
		return fmt.Errorf("poll_interval_seconds must be between 1 and 10")
	}
	if download != 0 && (download < 10 || download > 600) {
		return fmt.Errorf("download_timeout_seconds must be between 10 and 600")
	}
	return nil
}

func validateOptionalHTTPURL(raw, label string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("%s must be an http(s) URL", label)
	}
	return trimmed, nil
}

func applySecret(current config.SecureString, update *string, clearValue bool) config.SecureString {
	if clearValue {
		return config.SecureString{}
	}
	if update == nil {
		return current
	}
	value := strings.TrimSpace(*update)
	if value == "" {
		return current
	}
	return *config.NewSecureString(value)
}

func imageProviderConfigured(cfg *config.Config) bool {
	active := strings.TrimSpace(cfg.Tools.GenerateImage.ActiveProvider)
	if active == "" {
		return false
	}
	profile, ok := cfg.Tools.GenerateImage.Providers[active]
	if !ok {
		return false
	}
	return strings.TrimSpace(profile.BaseURL) != "" && profile.APIKey.String() != ""
}

func asrProviderConfigured(cfg *config.Config) bool {
	active := strings.TrimSpace(cfg.Tools.TranscribeAudio.ActiveProvider)
	if active == "" {
		return false
	}
	profile, ok := cfg.Tools.TranscribeAudio.Providers[active]
	if !ok {
		return false
	}
	return strings.TrimSpace(profile.BaseURL) != "" && profile.APIKey.String() != ""
}

func (h *Handler) handleCleanImageCache(w http.ResponseWriter, _ *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, "Failed to load config", http.StatusInternalServerError)
		return
	}
	result, err := media.CleanupGeneratedImageCache(
		media.WorkspaceMediaDir(cfg.WorkspacePath()),
		time.Minute,
	)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to clean image cache: %v", err), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]any{
		"removed_files": result.RemovedFiles,
		"freed_bytes":   result.FreedBytes,
	}); err != nil {
		http.Error(w, "Failed to encode response", http.StatusInternalServerError)
	}
}
