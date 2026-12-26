package asr

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
)

const (
	mimoASRDefaultBaseURL = "https://api.xiaomimimo.com/v1"
	mimoASRDefaultModel   = "mimo-v2.5-asr"
	mimoASRDefaultTimeout = 600
	mimoASRMaxBase64Bytes = 10 << 20
	mimoASRMaxResponse    = 4 << 20
)

// MimoProvider calls the MiMo speech recognition API (mimo-v2.5-asr). It uses
// the OpenAI-compatible chat/completions endpoint with an input_audio content
// part and accepts wav/mp3 files Base64-encoded (max 10 MB after encoding).
type MimoProvider struct {
	baseURL  string
	model    string
	language string
	timeout  time.Duration
	apiKey   string
	client   *http.Client
}

// NewMimoProvider builds a MiMo ASR provider from the dashboard profile.
func NewMimoProvider(profile config.TranscribeAudioProviderConfig) (*MimoProvider, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(profile.BaseURL), "/")
	if baseURL == "" {
		baseURL = mimoASRDefaultBaseURL
	}
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		return nil, fmt.Errorf("speech provider base_url must be http(s)")
	}
	apiKey := strings.TrimSpace(profile.APIKey.String())
	if apiKey == "" {
		return nil, fmt.Errorf("speech provider api_key is not configured")
	}
	model := strings.TrimSpace(profile.Model)
	if model == "" {
		model = mimoASRDefaultModel
	}
	language := strings.ToLower(strings.TrimSpace(profile.Language))
	switch language {
	case "auto", "zh", "en":
		if language == "" {
			language = "auto"
		}
	case "":
		language = "auto"
	default:
		return nil, fmt.Errorf("mimo asr language must be auto, zh, or en")
	}
	timeout := profile.TimeoutSeconds
	if timeout <= 0 {
		timeout = mimoASRDefaultTimeout
	}
	if timeout < 60 {
		timeout = 60
	}
	if timeout > 1800 {
		timeout = 1800
	}
	return &MimoProvider{
		baseURL:  baseURL,
		model:    model,
		language: language,
		timeout:  time.Duration(timeout) * time.Second,
		apiKey:   apiKey,
		client:   &http.Client{Timeout: 120 * time.Second},
	}, nil
}

func (p *MimoProvider) Name() string { return "mimo-asr" }

// TranscribeFile encodes a wav/mp3 audio file (converting other formats with
// ffmpeg when needed) and submits it to the MiMo ASR endpoint.
func (p *MimoProvider) TranscribeFile(
	ctx context.Context,
	audioFilePath string,
	_ TranscribeOptions,
) (*TranscriptionResponse, error) {
	if p == nil {
		return nil, fmt.Errorf("speech provider is not configured")
	}
	if strings.TrimSpace(audioFilePath) == "" {
		return nil, fmt.Errorf("audio file path is required")
	}
	audioBytes, mimeType, cleanup, err := prepareMiMoAudio(ctx, audioFilePath)
	if err != nil {
		return nil, err
	}
	if cleanup != nil {
		defer cleanup()
	}
	encoded := base64.StdEncoding.EncodeToString(audioBytes)
	if len(encoded) > mimoASRMaxBase64Bytes {
		return nil, fmt.Errorf("audio exceeds MiMo ASR limit of %d bytes after Base64 encoding", mimoASRMaxBase64Bytes)
	}
	return p.transcribeDataURL(ctx, "data:"+mimeType+";base64,"+encoded)
}

func (p *MimoProvider) transcribeDataURL(ctx context.Context, dataURL string) (*TranscriptionResponse, error) {
	body := map[string]any{
		"model": p.model,
		"messages": []any{
			map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{
						"type": "input_audio",
						"input_audio": map[string]any{
							"data": dataURL,
						},
					},
				},
			},
		},
		"asr_options": map[string]any{"language": p.language},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode speech request: %w", err)
	}
	endpoint := p.baseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create speech request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("speech provider request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, mimoASRMaxResponse))
	if err != nil {
		return nil, fmt.Errorf("read speech provider response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("speech provider returned HTTP %d: %s", resp.StatusCode, providerErrorMessage(raw))
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode speech provider response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return nil, fmt.Errorf("speech provider returned no choices")
	}
	text := strings.TrimSpace(parsed.Choices[0].Message.Content)
	if text == "" {
		return nil, fmt.Errorf("speech provider returned empty transcript")
	}
	return &TranscriptionResponse{Text: text}, nil
}

func providerErrorMessage(raw []byte) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &parsed); err == nil {
		if parsed.Error.Message != "" {
			return parsed.Error.Message
		}
		if parsed.Message != "" {
			return parsed.Message
		}
	}
	if len(raw) > 256 {
		return string(raw[:256])
	}
	return string(raw)
}

// prepareMiMoAudio returns audio bytes and MIME type acceptable to MiMo ASR.
// wav and mp3 are sent as-is; other formats are transcoded to wav via ffmpeg.
func prepareMiMoAudio(ctx context.Context, audioFilePath string) ([]byte, string, func(), error) {
	ext := strings.ToLower(filepath.Ext(audioFilePath))
	var mimeType string
	switch ext {
	case ".wav":
		mimeType = "audio/wav"
	case ".mp3":
		mimeType = "audio/mpeg"
	}
	if mimeType != "" {
		data, err := os.ReadFile(audioFilePath)
		if err != nil {
			return nil, "", nil, fmt.Errorf("read audio file: %w", err)
		}
		if len(data) == 0 {
			return nil, "", nil, fmt.Errorf("audio file is empty")
		}
		return data, mimeType, nil, nil
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, "", nil, fmt.Errorf(
			"MiMo ASR accepts wav/mp3; installing ffmpeg is required to convert %s audio",
			ext,
		)
	}
	outPath := filepath.Join(os.TempDir(), "picoclaw-mimo-asr-"+fmt.Sprintf("%d.wav", time.Now().UnixNano()))
	cmd := exec.CommandContext(
		ctx,
		ffmpeg,
		"-v", "error",
		"-y",
		"-i", audioFilePath,
		"-ar", "16000",
		"-ac", "1",
		"-acodec", "pcm_s16le",
		outPath,
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		_ = os.Remove(outPath)
		msg := strings.TrimSpace(string(output))
		if msg == "" {
			return nil, "", nil, fmt.Errorf("convert audio with ffmpeg: %w", err)
		}
		return nil, "", nil, fmt.Errorf("convert audio with ffmpeg: %w: %s", err, msg)
	}
	cleanup := func() { _ = os.Remove(outPath) }
	data, err := os.ReadFile(outPath)
	if err != nil {
		cleanup()
		return nil, "", nil, fmt.Errorf("read converted audio: %w", err)
	}
	return data, "audio/wav", cleanup, nil
}

// FileTranscriber is implemented by speech providers that transcribe a local
// audio file with optional ASR options.
type FileTranscriber interface {
	Name() string
	TranscribeFile(ctx context.Context, audioFilePath string, opts TranscribeOptions) (*TranscriptionResponse, error)
}

// ProviderTranscriber adapts any FileTranscriber to the Transcriber interface.
type ProviderTranscriber struct {
	provider FileTranscriber
}

func (t *ProviderTranscriber) Name() string {
	if t == nil || t.provider == nil {
		return "asr"
	}
	return t.provider.Name()
}

func (t *ProviderTranscriber) Transcribe(ctx context.Context, audioFilePath string) (*TranscriptionResponse, error) {
	if t == nil || t.provider == nil {
		return nil, fmt.Errorf("speech provider is not configured")
	}
	return t.provider.TranscribeFile(ctx, audioFilePath, TranscribeOptions{})
}

// NewProviderFromConfig builds the active transcribe_audio provider by ID.
// It returns the provider as the TranscribeFile-capable interface used by both
// the tool and the inbound transcriber.
func NewProviderFromConfig(
	providerID string,
	profile config.TranscribeAudioProviderConfig,
) (FileTranscriber, error) {
	switch providerID {
	case config.ASRProviderTeleAI:
		return NewTeleAIProvider(profile)
	case config.ASRProviderMimo:
		return NewMimoProvider(profile)
	case config.ASRProviderWhisper:
		return NewWhisperProviderFromConfig(profile)
	default:
		return nil, fmt.Errorf("unsupported speech provider %q", providerID)
	}
}

// NewProviderTranscriberFromConfig builds a Transcriber for the active provider.
func NewProviderTranscriberFromConfig(cfg *config.Config) Transcriber {
	if cfg == nil {
		return nil
	}
	active := strings.TrimSpace(cfg.Tools.TranscribeAudio.ActiveProvider)
	if active == "" {
		return nil
	}
	profile, ok := cfg.Tools.TranscribeAudio.Providers[active]
	if !ok {
		return nil
	}
	provider, err := NewProviderFromConfig(active, profile)
	if err != nil {
		return nil
	}
	return &ProviderTranscriber{provider: provider}
}
