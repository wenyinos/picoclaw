package tts

import (
	"bytes"
	"context"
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
		return nil, fmt.Errorf("Qwen TTS API error (status %d): %s", resp.StatusCode, truncateDiagnostic(body))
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

	audioBytes, err := downloadTTSAudio(ctx, audioURL)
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

// downloadTTSAudio downloads and size-limits an audio URL returned by a
// provider. Both Qwen-Audio-TTS and Voice Studio return a signed URL instead
// of inline audio.
func downloadTTSAudio(ctx context.Context, rawURL string) ([]byte, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid TTS audio URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("TTS audio URL scheme must be http or https")
	}
	if parsed.Host == "" || parsed.User != nil {
		return nil, fmt.Errorf("invalid TTS audio URL")
	}

	client := &http.Client{
		Timeout: 60 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("too many TTS audio redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("TTS audio redirect scheme is not allowed")
			}
			if req.URL.Host == "" || req.URL.User != nil {
				return fmt.Errorf("invalid TTS audio redirect URL")
			}
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create TTS audio download request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to download TTS audio: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := readLimited(resp.Body, 2048)
		return nil, fmt.Errorf("TTS audio download failed (status %d): %s", resp.StatusCode, truncateDiagnostic(body))
	}
	audio, err := readLimited(resp.Body, maxAudioBytes)
	if err != nil {
		return nil, fmt.Errorf("failed to read TTS audio: %w", err)
	}
	return audio, nil
}
