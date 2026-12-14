package tts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const voiceStudioSampleRate = 24000

// VoiceStudioTTSProvider talks to the native Aliyun Voice Studio (LingQue)
// TTS endpoint. It only synthesizes with voice IDs that already exist in the
// platform: preset system voices or voices cloned in the Voice Studio
// console. No reference audio is uploaded from PicoClaw.
type VoiceStudioTTSProvider struct {
	apiKey          string
	apiBase         string
	model           string
	voice           string
	instruction     string
	instructionMode string
	defaultMode     string
	httpClient      *http.Client
	downloadOpts    ttsDownloadOptions
}

type voiceStudioAudioStream struct {
	*bytes.Reader
}

func (s *voiceStudioAudioStream) Close() error { return nil }

func (s *voiceStudioAudioStream) AudioFileMeta() (string, string) {
	return ".mp3", "audio/mpeg"
}

func NewVoiceStudioTTSProviderFromConfig(
	profile config.VoiceTTSProviderConfig,
) (*VoiceStudioTTSProvider, error) {
	if err := validateProviderProfile(ProviderVoiceStudio, profile); err != nil {
		return nil, err
	}
	apiKey := providerAPIKey(profile)
	if apiKey == "" {
		return nil, fmt.Errorf("voice tts API key is not configured")
	}
	endpoint, err := resolveVoiceStudioEndpoint(profile.BaseURL)
	if err != nil {
		return nil, err
	}
	downloadOpts := ttsDownloadOptions{
		PrivateHostWhitelist: []string(profile.PrivateHostWhitelist),
		AllowPrivateHosts:    profile.AllowPrivateHosts,
	}
	if err := validateTTSDownloadOptions(downloadOpts); err != nil {
		return nil, err
	}
	return &VoiceStudioTTSProvider{
		apiKey:          apiKey,
		apiBase:         endpoint,
		model:           strings.TrimSpace(profile.Model),
		voice:           strings.TrimSpace(profile.DefaultVoice),
		instruction:     strings.TrimSpace(profile.DefaultInstruction),
		instructionMode: effectiveInstructionMode(profile.InstructionMode),
		defaultMode:     profile.DefaultMode,
		httpClient:      &http.Client{Timeout: providerTimeout},
		downloadOpts:    downloadOpts,
	}, nil
}

func (t *VoiceStudioTTSProvider) Name() string {
	return ProviderVoiceStudio
}

func (t *VoiceStudioTTSProvider) VoiceInstructionMode() string {
	return effectiveInstructionMode(t.instructionMode)
}

func (t *VoiceStudioTTSProvider) DefaultVoiceMode() string {
	mode, err := effectiveMode(ProviderVoiceStudio, t.defaultMode)
	if err != nil {
		return ModePreset
	}
	return mode
}

func (t *VoiceStudioTTSProvider) Synthesize(
	ctx context.Context,
	text string,
) (io.ReadCloser, error) {
	result, err := t.SynthesizeWithRequest(ctx, SynthesisRequest{Text: text})
	if err != nil {
		return nil, err
	}
	return result.Stream, nil
}

func (t *VoiceStudioTTSProvider) SynthesizeWithRequest(
	ctx context.Context,
	req SynthesisRequest,
) (*SynthesisResult, error) {
	mode, err := effectiveMode(ProviderVoiceStudio, firstNonEmpty(req.Mode, t.defaultMode))
	if err != nil {
		return nil, err
	}
	if mode != ModePreset && mode != ModeStyle {
		return nil, fmt.Errorf("mode %q is not supported by provider %q", mode, ProviderVoiceStudio)
	}

	text := strings.TrimSpace(req.Text)
	if text == "" {
		return nil, fmt.Errorf("text is required")
	}
	voice := strings.TrimSpace(firstNonEmpty(req.Voice, t.voice))
	if voice == "" {
		return nil, fmt.Errorf("voice is required")
	}

	input := map[string]any{
		"text":        text,
		"voice":       voice,
		"format":      "mp3",
		"sample_rate": voiceStudioSampleRate,
		"volume":      50,
		"rate":        1.0,
		"pitch":       1.0,
	}
	instruction := strings.TrimSpace(firstNonEmpty(req.Style, t.instruction))
	if mode == ModeStyle {
		if t.VoiceInstructionMode() == InstructionModeCustom {
			instruction = strings.TrimSpace(t.instruction)
		} else {
			instruction = strings.TrimSpace(req.Style)
		}
		if instruction == "" {
			return nil, fmt.Errorf("style instruction is required for style mode")
		}
	}
	if instruction != "" {
		input["instruction"] = instruction
	}

	reqBody := map[string]any{
		"model": t.model,
		"input": input,
	}
	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal Voice Studio request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, t.apiBase, bytes.NewReader(jsonData))
	if err != nil {
		return nil, fmt.Errorf("failed to create Voice Studio request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+t.apiKey)

	logger.DebugCF("voice-tts", "Starting Voice Studio synthesis", map[string]any{
		"text_len": len(text),
		"mode":     mode,
	})

	resp, err := t.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("failed to send Voice Studio request: %w", err)
	}
	defer resp.Body.Close()

	body, err := readLimited(resp.Body, maxProviderJSONBytes)
	if err != nil {
		return nil, fmt.Errorf("failed to read Voice Studio response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, newTTSHTTPErrorFromResponse("Voice Studio", resp, body)
	}

	var payload struct {
		Output struct {
			Audio struct {
				URL string `json:"url"`
			} `json:"audio"`
		} `json:"output"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("failed to decode Voice Studio response: %w", err)
	}
	audioURL := strings.TrimSpace(payload.Output.Audio.URL)
	if audioURL == "" {
		return nil, fmt.Errorf("Voice Studio response is missing output.audio.url")
	}

	audioBytes, err := downloadTTSAudio(ctx, audioURL, t.downloadOpts)
	if err != nil {
		return nil, err
	}
	if err := validateMP3Audio(audioBytes); err != nil {
		return nil, err
	}

	stream := &voiceStudioAudioStream{Reader: bytes.NewReader(audioBytes)}
	return &SynthesisResult{
		Stream:      stream,
		FileExt:     ".mp3",
		ContentType: "audio/mpeg",
	}, nil
}
