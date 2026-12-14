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

type QwenTTSProvider struct {
	apiKey          string
	apiBase         string
	model           string
	voice           string
	instruction     string
	instructionMode string
	defaultMode     string
	sampleRate      int
	httpClient      *http.Client
	downloadOpts    ttsDownloadOptions
}

type qwenAudioStream struct {
	*bytes.Reader
}

func (s *qwenAudioStream) Close() error { return nil }

func (s *qwenAudioStream) AudioFileMeta() (string, string) {
	return ".mp3", "audio/mpeg"
}

func NewQwenTTSProviderFromConfig(
	profile config.VoiceTTSProviderConfig,
) (*QwenTTSProvider, error) {
	if err := validateProviderProfile(ProviderQwenAudio, profile); err != nil {
		return nil, err
	}
	apiKey := providerAPIKey(profile)
	if apiKey == "" {
		return nil, fmt.Errorf("voice tts API key is not configured")
	}
	endpoint, err := resolveQwenEndpoint(profile.BaseURL)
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
	sampleRate := 24000
	return &QwenTTSProvider{
		apiKey:          apiKey,
		apiBase:         endpoint,
		model:           strings.TrimSpace(profile.Model),
		voice:           strings.TrimSpace(profile.DefaultVoice),
		instruction:     strings.TrimSpace(profile.DefaultInstruction),
		instructionMode: effectiveInstructionMode(profile.InstructionMode),
		defaultMode:     profile.DefaultMode,
		sampleRate:      sampleRate,
		httpClient:      &http.Client{Timeout: providerTimeout},
		downloadOpts:    downloadOpts,
	}, nil
}

func (t *QwenTTSProvider) Name() string {
	return ProviderQwenAudio
}

func (t *QwenTTSProvider) VoiceInstructionMode() string {
	return effectiveInstructionMode(t.instructionMode)
}

func (t *QwenTTSProvider) DefaultVoiceMode() string {
	mode, err := effectiveMode(ProviderQwenAudio, t.defaultMode)
	if err != nil {
		return ModePreset
	}
	return mode
}

func (t *QwenTTSProvider) Synthesize(ctx context.Context, text string) (io.ReadCloser, error) {
	result, err := t.SynthesizeWithRequest(ctx, SynthesisRequest{Text: text})
	if err != nil {
		return nil, err
	}
	return result.Stream, nil
}

func (t *QwenTTSProvider) SynthesizeWithRequest(
	ctx context.Context,
	req SynthesisRequest,
) (*SynthesisResult, error) {
	mode, err := effectiveMode(ProviderQwenAudio, firstNonEmpty(req.Mode, t.defaultMode))
	if err != nil {
		return nil, err
	}
	if mode != ModePreset && mode != ModeStyle {
		return nil, fmt.Errorf("mode %q is not supported by provider %q", mode, ProviderQwenAudio)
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
		"sample_rate": t.sampleRate,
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
		return nil, fmt.Errorf("failed to marshal Qwen TTS request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, t.apiBase, bytes.NewReader(jsonData))
	if err != nil {
		return nil, fmt.Errorf("failed to create Qwen TTS request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+t.apiKey)

	logger.DebugCF("voice-tts", "Starting Qwen-Audio-TTS synthesis", map[string]any{
		"text_len": len(text),
		"mode":     mode,
	})

	resp, err := t.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("failed to send Qwen TTS request: %w", err)
	}
	defer resp.Body.Close()

	body, err := readLimited(resp.Body, maxProviderJSONBytes)
	if err != nil {
		return nil, fmt.Errorf("failed to read Qwen TTS response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, newTTSHTTPErrorFromResponse("Qwen TTS", resp, body)
	}

	var payload struct {
		Output struct {
			Audio struct {
				URL string `json:"url"`
			} `json:"audio"`
		} `json:"output"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("failed to decode Qwen TTS response: %w", err)
	}
	audioURL := strings.TrimSpace(payload.Output.Audio.URL)
	if audioURL == "" {
		return nil, fmt.Errorf("Qwen TTS response is missing output.audio.url")
	}

	audioBytes, err := downloadTTSAudio(ctx, audioURL, t.downloadOpts)
	if err != nil {
		return nil, err
	}
	if err := validateMP3Audio(audioBytes); err != nil {
		return nil, err
	}

	stream := &qwenAudioStream{Reader: bytes.NewReader(audioBytes)}
	return &SynthesisResult{
		Stream:      stream,
		FileExt:     ".mp3",
		ContentType: "audio/mpeg",
	}, nil
}
