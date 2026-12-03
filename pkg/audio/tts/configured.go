package tts

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/sipeed/picoclaw/pkg/config"
)

const (
	ProviderMimo      = "mimo"
	ProviderQwenAudio = "qwen-audio-tts"

	ModePreset = "preset"
	ModeStyle  = "style"
	ModeDesign = "design"
)

// ProviderPreset describes the editable defaults shown by the voice settings
// page. Runtime providers never use these values implicitly.
type ProviderPreset struct {
	ID             string   `json:"id"`
	BaseURL        string   `json:"base_url"`
	Model          string   `json:"model"`
	DesignModel    string   `json:"design_model,omitempty"`
	DefaultVoice   string   `json:"default_voice"`
	SampleRate     int      `json:"sample_rate,omitempty"`
	SupportedModes []string `json:"supported_modes"`
}

func ProviderPresets() []ProviderPreset {
	return []ProviderPreset{
		{
			ID:             ProviderMimo,
			BaseURL:        "https://api.xiaomimimo.com/v1",
			Model:          "mimo-v2.5-tts",
			DesignModel:    "mimo-v2.5-tts-voicedesign",
			DefaultVoice:   "mimo_default",
			SupportedModes: []string{ModePreset, ModeStyle, ModeDesign},
		},
		{
			ID:             ProviderQwenAudio,
			BaseURL:        "https://dashscope.aliyuncs.com/compatible-mode/v1",
			Model:          "qwen-audio-3.1-tts-flash",
			DefaultVoice:   "longanhuan_v3.1",
			SampleRate:     24000,
			SupportedModes: []string{ModePreset, ModeStyle},
		},
	}
}

func ProviderPresetByID(id string) (ProviderPreset, bool) {
	for _, preset := range ProviderPresets() {
		if preset.ID == id {
			return preset, true
		}
	}
	return ProviderPreset{}, false
}

func SupportedModes(providerID string) []string {
	preset, ok := ProviderPresetByID(providerID)
	if !ok {
		return nil
	}
	return append([]string(nil), preset.SupportedModes...)
}

func supportsMode(providerID, mode string) bool {
	for _, supported := range SupportedModes(providerID) {
		if supported == mode {
			return true
		}
	}
	return false
}

func validateAbsoluteBaseURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("base URL is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid base URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("base URL scheme must be http or https")
	}
	if u.Host == "" {
		return nil, fmt.Errorf("base URL host is required")
	}
	if u.User != nil {
		return nil, fmt.Errorf("base URL must not contain user information")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("base URL must not contain query or fragment")
	}
	return u, nil
}

func resolveMimoEndpoint(raw string) (string, error) {
	u, err := validateAbsoluteBaseURL(raw)
	if err != nil {
		return "", err
	}
	path := strings.TrimRight(u.Path, "/")
	if path == "" {
		return "", fmt.Errorf("MiMo base URL must include an API path such as /v1")
	}
	if strings.HasSuffix(path, "/chat/completions") {
		return "", fmt.Errorf("MiMo base URL must not include /chat/completions")
	}
	u.Path = path + "/chat/completions"
	u.RawPath = ""
	return u.String(), nil
}

func resolveQwenEndpoint(raw string) (string, error) {
	u, err := validateAbsoluteBaseURL(raw)
	if err != nil {
		return "", err
	}
	path := strings.TrimRight(u.Path, "/")
	if path != "/compatible-mode/v1" {
		return "", fmt.Errorf("Qwen-Audio-TTS base URL path must be /compatible-mode/v1")
	}
	u.Path = "/api/v1/services/audio/tts/SpeechSynthesizer"
	u.RawPath = ""
	return u.String(), nil
}

// ValidateProviderBaseURL validates the provider-specific base URL contract.
func ValidateProviderBaseURL(providerID, raw string) error {
	var err error
	switch providerID {
	case ProviderMimo:
		_, err = resolveMimoEndpoint(raw)
	case ProviderQwenAudio:
		_, err = resolveQwenEndpoint(raw)
	default:
		return fmt.Errorf("unsupported voice tts provider %q", providerID)
	}
	return err
}

func providerAPIKey(profile config.VoiceTTSProviderConfig) string {
	return strings.TrimSpace(profile.APIKey.String())
}

func effectiveMode(providerID, configured string) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(configured))
	if mode == "" {
		mode = ModePreset
	}
	if !supportsMode(providerID, mode) {
		return "", fmt.Errorf("mode %q is not supported by provider %q", mode, providerID)
	}
	return mode, nil
}

func validateProviderProfile(providerID string, profile config.VoiceTTSProviderConfig) error {
	if err := ValidateProviderBaseURL(providerID, profile.BaseURL); err != nil {
		return err
	}
	if strings.TrimSpace(profile.Model) == "" {
		return fmt.Errorf("voice tts model is required")
	}
	if strings.TrimSpace(profile.DefaultVoice) == "" {
		return fmt.Errorf("voice tts default voice is required")
	}
	mode, err := effectiveMode(providerID, profile.DefaultMode)
	if err != nil {
		return err
	}
	switch providerID {
	case ProviderMimo:
		if mode == ModeDesign && strings.TrimSpace(profile.DesignModel) == "" {
			return fmt.Errorf("MiMo design model is required for design mode")
		}
		if mode == ModeStyle && strings.TrimSpace(profile.DefaultStyle) == "" {
			return fmt.Errorf("MiMo default style is required for style mode")
		}
		if mode == ModeDesign && strings.TrimSpace(profile.VoiceDesign) == "" {
			return fmt.Errorf("MiMo voice design description is required for design mode")
		}
	case ProviderQwenAudio:
		if mode == ModeStyle && strings.TrimSpace(profile.DefaultInstruction) == "" {
			return fmt.Errorf("Qwen default instruction is required for style mode")
		}
	}
	return nil
}

// ValidateConfiguredProvider validates the active direct provider, including
// its API key, without making an external request.
func ValidateConfiguredProvider(cfg *config.Config) error {
	if cfg == nil {
		return fmt.Errorf("config is nil")
	}
	active := strings.TrimSpace(cfg.Voice.TTS.ActiveProvider)
	if active == "" {
		return fmt.Errorf("voice tts provider is not configured")
	}
	profile, ok := cfg.Voice.TTS.Providers[active]
	if !ok {
		return fmt.Errorf("voice tts provider %q is not configured", active)
	}
	if err := validateProviderProfile(active, profile); err != nil {
		return err
	}
	if providerAPIKey(profile) == "" {
		return fmt.Errorf("voice tts API key is not configured")
	}
	return nil
}
