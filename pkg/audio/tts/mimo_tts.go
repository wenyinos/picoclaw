package tts

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	maxProviderJSONBytes = 10 << 20
	maxAudioBytes        = 20 << 20
	providerTimeout      = 120 * time.Second
)

type MimoTTSProvider struct {
	apiKey       string
	apiBase      string
	voice        string
	format       string
	model        string
	designModel  string
	defaultMode  string
	defaultStyle string
	voiceDesign  string
	designMode   string
	optimizeText bool
	httpClient   *http.Client
}

type mimoAudioStream struct {
	*bytes.Reader
	fileExt     string
	contentType string
}

func (s *mimoAudioStream) Close() error { return nil }

func (s *mimoAudioStream) AudioFileMeta() (string, string) {
	return s.fileExt, s.contentType
}

// NewMimoTTSProvider preserves the legacy model_list constructor.
func NewMimoTTSProvider(apiKey string, apiBase string, model string, proxyURL string) *MimoTTSProvider {
	if strings.TrimSpace(apiBase) == "" {
		apiBase = "https://api.xiaomimimo.com/v1"
	}
	if strings.TrimSpace(model) == "" {
		model = "mimo-v2-tts"
	}
	endpoint, err := legacyMimoEndpoint(apiBase)
	if err != nil {
		endpoint = strings.TrimRight(apiBase, "/")
	}
	return newMimoTTSProvider(MimoTTSOptions{
		APIKey:      apiKey,
		BaseURL:     endpoint,
		Model:       model,
		DefaultMode: ModePreset,
		Voice:       "default_zh",
		ProxyURL:    proxyURL,
	})
}

// NewMimoTTSProviderFromConfig builds the strict direct-provider profile.
func NewMimoTTSProviderFromConfig(profile config.VoiceTTSProviderConfig) (*MimoTTSProvider, error) {
	if err := validateProviderProfile(ProviderMimo, profile); err != nil {
		return nil, err
	}
	apiKey := providerAPIKey(profile)
	if apiKey == "" {
		return nil, fmt.Errorf("voice tts API key is not configured")
	}
	endpoint, err := resolveMimoEndpoint(profile.BaseURL)
	if err != nil {
		return nil, err
	}
	return newMimoTTSProvider(MimoTTSOptions{
		APIKey:              apiKey,
		BaseURL:             endpoint,
		Model:               profile.Model,
		DesignModel:         profile.DesignModel,
		DefaultMode:         profile.DefaultMode,
		Voice:               profile.DefaultVoice,
		DefaultStyle:        profile.DefaultStyle,
		VoiceDesign:         profile.VoiceDesign,
		VoiceDesignMode:     effectiveVoiceDesignMode(profile.VoiceDesignMode),
		OptimizeTextPreview: profile.OptimizeTextPreview,
	}), nil
}

type MimoTTSOptions struct {
	APIKey              string
	BaseURL             string
	Model               string
	DesignModel         string
	DefaultMode         string
	Voice               string
	DefaultStyle        string
	VoiceDesign         string
	VoiceDesignMode     string
	OptimizeTextPreview bool
	ProxyURL            string
}

func newMimoTTSProvider(options MimoTTSOptions) *MimoTTSProvider {
	client := &http.Client{Timeout: providerTimeout}
	if strings.TrimSpace(options.ProxyURL) != "" {
		if proxyURL, err := url.Parse(options.ProxyURL); err == nil {
			client = &http.Client{
				Timeout: providerTimeout,
				Transport: &http.Transport{
					Proxy: http.ProxyURL(proxyURL),
				},
			}
		} else {
			logger.WarnCF("voice-tts", "Invalid MiMo proxy URL; using default transport", map[string]any{
				"error": err.Error(),
			})
		}
	}
	return &MimoTTSProvider{
		apiKey:       options.APIKey,
		apiBase:      options.BaseURL,
		voice:        options.Voice,
		format:       "mp3",
		model:        options.Model,
		designModel:  options.DesignModel,
		defaultMode:  options.DefaultMode,
		defaultStyle: options.DefaultStyle,
		voiceDesign:  options.VoiceDesign,
		designMode:   effectiveVoiceDesignMode(options.VoiceDesignMode),
		optimizeText: options.OptimizeTextPreview,
		httpClient:   client,
	}
}

func legacyMimoEndpoint(apiBase string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if strings.HasSuffix(trimmed, "/chat/completions") {
		return trimmed, nil
	}
	return resolveMimoEndpoint(apiBase)
}

func (t *MimoTTSProvider) Name() string {
	return "mimo-tts"
}

func (t *MimoTTSProvider) VoiceDesignMode() string {
	return effectiveVoiceDesignMode(t.designMode)
}

func (t *MimoTTSProvider) DefaultVoiceMode() string {
	mode, err := effectiveMode(ProviderMimo, t.defaultMode)
	if err != nil {
		return ModePreset
	}
	return mode
}

func (t *MimoTTSProvider) Synthesize(ctx context.Context, text string) (io.ReadCloser, error) {
	result, err := t.SynthesizeWithRequest(ctx, SynthesisRequest{Text: text})
	if err != nil {
		return nil, err
	}
	return result.Stream, nil
}

func (t *MimoTTSProvider) SynthesizeWithRequest(
	ctx context.Context,
	req SynthesisRequest,
) (*SynthesisResult, error) {
	mode, err := effectiveMode(ProviderMimo, firstNonEmpty(req.Mode, t.defaultMode))
	if err != nil {
		return nil, err
	}

	optimize := t.optimizeText
	if req.OptimizeTextPreview != nil {
		optimize = *req.OptimizeTextPreview
	}

	text := strings.TrimSpace(req.Text)
	if text == "" && !(mode == ModeDesign && optimize) {
		return nil, fmt.Errorf("text is required")
	}

	voice := strings.TrimSpace(firstNonEmpty(req.Voice, t.voice))
	style := strings.TrimSpace(firstNonEmpty(req.Style, t.defaultStyle))
	voiceDescription := strings.TrimSpace(req.VoiceDescription)
	if t.VoiceDesignMode() == VoiceDesignModeCustom {
		voiceDescription = strings.TrimSpace(t.voiceDesign)
	}
	if mode == ModeDesign && voiceDescription == "" {
		return nil, fmt.Errorf("voice description is required for design mode")
	}
	if mode != ModeDesign && voice == "" {
		return nil, fmt.Errorf("voice is required for %s mode", mode)
	}
	if mode == ModeStyle && style == "" {
		return nil, fmt.Errorf("style is required for style mode")
	}

	model := strings.TrimSpace(t.model)
	if mode == ModeDesign {
		model = strings.TrimSpace(t.designModel)
		if model == "" {
			return nil, fmt.Errorf("MiMo design model is not configured")
		}
	}
	if model == "" {
		return nil, fmt.Errorf("MiMo TTS model is not configured")
	}

	messages := make([]map[string]string, 0, 2)
	switch mode {
	case ModeStyle:
		messages = append(messages, map[string]string{"role": "user", "content": style})
	case ModeDesign:
		messages = append(messages, map[string]string{"role": "user", "content": voiceDescription})
	}
	if text != "" {
		messages = append(messages, map[string]string{"role": "assistant", "content": text})
	}

	audio := map[string]any{"format": "mp3"}
	if mode == ModeDesign {
		audio["optimize_text_preview"] = optimize
	} else {
		audio["voice"] = voice
	}

	reqBody := map[string]any{
		"model":    model,
		"messages": messages,
		"audio":    audio,
		"stream":   false,
	}
	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, t.apiBase, bytes.NewReader(jsonData))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("api-key", t.apiKey)

	logger.DebugCF("voice-tts", "Starting MiMo TTS synthesis", map[string]any{
		"text_len": len(text),
		"mode":     mode,
	})

	resp, err := t.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("failed to send MiMo TTS request: %w", err)
	}
	defer resp.Body.Close()

	body, err := readLimited(resp.Body, maxProviderJSONBytes)
	if err != nil {
		return nil, fmt.Errorf("failed to read MiMo TTS response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("MiMo TTS API error (status %d): %s", resp.StatusCode, truncateDiagnostic(body))
	}

	var payload struct {
		Choices []struct {
			Message struct {
				Audio struct {
					Data string `json:"data"`
				} `json:"audio"`
				FinalTextPreview string `json:"final_text_preview"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("failed to decode MiMo TTS response: %w", err)
	}
	if len(payload.Choices) == 0 || payload.Choices[0].Message.Audio.Data == "" {
		return nil, fmt.Errorf("invalid MiMo TTS response: missing audio data")
	}

	encoded := payload.Choices[0].Message.Audio.Data
	if len(encoded) > base64.StdEncoding.EncodedLen(maxAudioBytes) {
		return nil, fmt.Errorf("MiMo TTS audio exceeds size limit")
	}
	audioBytes, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("failed to decode MiMo TTS audio: %w", err)
	}
	if len(audioBytes) > maxAudioBytes {
		return nil, fmt.Errorf("MiMo TTS audio exceeds size limit")
	}
	if err := validateMP3Audio(audioBytes); err != nil {
		return nil, err
	}

	stream := &mimoAudioStream{
		Reader:      bytes.NewReader(audioBytes),
		fileExt:     ".mp3",
		contentType: "audio/mpeg",
	}
	return &SynthesisResult{
		Stream:           stream,
		FileExt:          ".mp3",
		ContentType:      "audio/mpeg",
		FinalTextPreview: strings.TrimSpace(payload.Choices[0].Message.FinalTextPreview),
	}, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("response exceeds %d byte limit", limit)
	}
	return data, nil
}

func truncateDiagnostic(body []byte) string {
	const maxDiagnostic = 2048
	text := strings.TrimSpace(string(body))
	if len(text) > maxDiagnostic {
		text = text[:maxDiagnostic] + "..."
	}
	return text
}

func validateMP3Audio(data []byte) error {
	if len(data) < 4 {
		return fmt.Errorf("TTS audio is not a valid MP3")
	}
	if bytes.HasPrefix(data, []byte("ID3")) {
		return nil
	}
	if data[0] == 0xFF && data[1]&0xE0 == 0xE0 {
		return nil
	}
	return fmt.Errorf("TTS audio is not a valid MP3")
}
