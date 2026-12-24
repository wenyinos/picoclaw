package asr

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
)

const (
	teleaiASRDefaultBaseURL = "https://api-maas.teleai.com.cn"
	teleaiASRDefaultShort   = "/aipaas/voice/v1/asr/short"
	teleaiASRDefaultTimeout = 600
	teleaiASRMaxResponse    = 4 << 20
	teleaiASRSampleRate     = 16000
	teleaiASRChunkSeconds   = 60
	teleaiASRMaxPCMBytes    = 20 * 60 * teleaiASRSampleRate * 2 // 20 minutes of s16le mono
)

// TranscribeOptions controls optional features of the short speech API.
type TranscribeOptions struct {
	Hotwords          []string
	EnablePunctuation *bool
	EnableITN         *bool
	EnableS2T         *bool
}

// TeleAIProvider calls the TeleAI short speech recognition API (2202011). The
// API accepts Base64 PCM directly, so local audio must be decoded to
// 16 kHz/16-bit/mono PCM before submission.
type TeleAIProvider struct {
	baseURL    string
	shortPath  string
	model      string
	timeout    time.Duration
	appID      string
	deviceUUID string
	apiKey     string
	client     *http.Client
	decodePCM  func(ctx context.Context, audioFilePath string) ([]byte, error)
}

// NewTeleAIProvider builds a provider from the dashboard profile.
func NewTeleAIProvider(profile config.TranscribeAudioProviderConfig) (*TeleAIProvider, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(profile.BaseURL), "/")
	if baseURL == "" {
		baseURL = teleaiASRDefaultBaseURL
	}
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		return nil, fmt.Errorf("speech provider base_url must be http(s)")
	}
	apiKey := strings.TrimSpace(profile.APIKey.String())
	if apiKey == "" {
		return nil, fmt.Errorf("speech provider api_key is not configured")
	}
	shortPath := strings.TrimSpace(profile.ShortPath)
	if shortPath == "" {
		shortPath = teleaiASRDefaultShort
	}
	if !strings.HasPrefix(shortPath, "/") {
		shortPath = "/" + shortPath
	}
	timeout := profile.TimeoutSeconds
	if timeout <= 0 {
		timeout = teleaiASRDefaultTimeout
	}
	if timeout < 60 {
		timeout = 60
	}
	if timeout > 1800 {
		timeout = 1800
	}
	p := &TeleAIProvider{
		baseURL:    baseURL,
		shortPath:  shortPath,
		model:      strings.TrimSpace(profile.Model),
		timeout:    time.Duration(timeout) * time.Second,
		appID:      strings.TrimSpace(profile.AppID.String()),
		deviceUUID: strings.TrimSpace(profile.DeviceUUID),
		apiKey:     apiKey,
		client:     &http.Client{Timeout: 120 * time.Second},
	}
	p.decodePCM = p.decodeAudioToPCM
	return p, nil
}

func (p *TeleAIProvider) Name() string { return "teleai-asr" }

// TranscribeFile decodes a local audio file to PCM and submits it to the short
// speech API in 60-second chunks.
func (p *TeleAIProvider) TranscribeFile(
	ctx context.Context,
	audioFilePath string,
	opts TranscribeOptions,
) (*TranscriptionResponse, error) {
	if p == nil {
		return nil, fmt.Errorf("speech provider is not configured")
	}
	if strings.TrimSpace(audioFilePath) == "" {
		return nil, fmt.Errorf("audio file path is required")
	}
	decode := p.decodePCM
	if decode == nil {
		decode = p.decodeAudioToPCM
	}
	pcm, err := decode(ctx, audioFilePath)
	if err != nil {
		return nil, err
	}
	return p.transcribePCM(ctx, pcm, opts)
}

// TranscribeData submits already-decoded PCM data. It is exposed for tests and
// for callers that already decoded audio.
func (p *TeleAIProvider) TranscribeData(
	ctx context.Context,
	pcm []byte,
	opts TranscribeOptions,
) (*TranscriptionResponse, error) {
	if p == nil {
		return nil, fmt.Errorf("speech provider is not configured")
	}
	return p.transcribePCM(ctx, pcm, opts)
}

func (p *TeleAIProvider) transcribePCM(
	ctx context.Context,
	pcm []byte,
	opts TranscribeOptions,
) (*TranscriptionResponse, error) {
	if len(pcm) == 0 {
		return nil, fmt.Errorf("audio contains no PCM data")
	}
	if len(pcm) > teleaiASRMaxPCMBytes {
		return nil, fmt.Errorf("audio is too long for short speech recognition")
	}
	if len(pcm)%2 != 0 {
		pcm = pcm[:len(pcm)-1]
	}
	chunkSize := teleaiASRSampleRate * 2 * teleaiASRChunkSeconds
	var texts []string
	for offset := 0; offset < len(pcm); offset += chunkSize {
		end := offset + chunkSize
		if end > len(pcm) {
			end = len(pcm)
		}
		chunk := pcm[offset:end]
		if len(chunk) == 0 {
			continue
		}
		text, err := p.transcribeChunk(ctx, chunk, opts)
		if err != nil {
			return nil, err
		}
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			texts = append(texts, trimmed)
		}
	}
	return &TranscriptionResponse{
		Text:     strings.Join(texts, "\n"),
		Duration: float64(len(pcm)) / float64(teleaiASRSampleRate*2),
	}, nil
}

func (p *TeleAIProvider) transcribeChunk(ctx context.Context, chunk []byte, opts TranscribeOptions) (string, error) {
	reqID, err := newASRReqID()
	if err != nil {
		return "", fmt.Errorf("create speech request id: %w", err)
	}
	body := map[string]any{
		"req_id":      reqID,
		"audio_data":  base64.StdEncoding.EncodeToString(chunk),
		"sample_rate": teleaiASRSampleRate,
	}
	if opts.EnablePunctuation != nil {
		body["enable_punc"] = *opts.EnablePunctuation
	}
	if opts.EnableITN != nil {
		body["enable_itn"] = *opts.EnableITN
	}
	if opts.EnableS2T != nil {
		body["enable_s2t"] = *opts.EnableS2T
	}
	if len(opts.Hotwords) > 0 {
		body["hotwords"] = opts.Hotwords
	}
	resp, err := p.postJSON(ctx, p.baseURL+p.shortPath, body)
	if err != nil {
		return "", err
	}
	code := codeText(resp)
	if code != "10000" {
		return "", fmt.Errorf("speech transcription failed: code=%s msg=%s req_id=%s",
			code, providerMessage(resp), reqID)
	}
	result, _ := resp["result"].(map[string]any)
	sentences, _ := result["sentences"].([]any)
	parts := make([]string, 0, len(sentences))
	for _, item := range sentences {
		sentence, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if text, ok := sentence["texts"].(string); ok && strings.TrimSpace(text) != "" {
			parts = append(parts, strings.TrimSpace(text))
		}
	}
	return strings.Join(parts, " "), nil
}

func (p *TeleAIProvider) decodeAudioToPCM(ctx context.Context, audioFilePath string) ([]byte, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, fmt.Errorf("short speech recognition requires ffmpeg to decode audio to PCM: %w", err)
	}
	timeoutCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	cmd := exec.CommandContext(
		timeoutCtx,
		ffmpeg,
		"-v", "error",
		"-i", audioFilePath,
		"-f", "s16le",
		"-acodec", "pcm_s16le",
		"-ac", "1",
		"-ar", fmt.Sprintf("%d", teleaiASRSampleRate),
		"pipe:1",
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("prepare audio decode: %w", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start audio decode: %w", err)
	}
	pcm, readErr := io.ReadAll(io.LimitReader(stdout, teleaiASRMaxPCMBytes+1))
	waitErr := cmd.Wait()
	if readErr != nil {
		return nil, fmt.Errorf("read decoded audio: %w", readErr)
	}
	if waitErr != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			return nil, fmt.Errorf("decode audio with ffmpeg: %w", waitErr)
		}
		return nil, fmt.Errorf("decode audio with ffmpeg: %w: %s", waitErr, msg)
	}
	if len(pcm) > teleaiASRMaxPCMBytes {
		return nil, fmt.Errorf("audio exceeds %d bytes of decoded PCM", teleaiASRMaxPCMBytes)
	}
	return pcm, nil
}

func (p *TeleAIProvider) postJSON(ctx context.Context, endpoint string, body map[string]any) (map[string]any, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode speech request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create speech request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	if p.appID != "" {
		req.Header.Set("X-APP-ID", p.appID)
	}
	if p.deviceUUID != "" {
		req.Header.Set("Device-Uuid", p.deviceUUID)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("speech provider request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, teleaiASRMaxResponse))
	if err != nil {
		return nil, fmt.Errorf("read speech provider response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("speech provider returned HTTP %d", resp.StatusCode)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode speech provider response: %w", err)
	}
	return parsed, nil
}

func codeText(resp map[string]any) string {
	value, ok := resp["code"]
	if !ok {
		return ""
	}
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return fmt.Sprintf("%.0f", v)
	default:
		return ""
	}
}

func providerMessage(resp map[string]any) string {
	for _, key := range []string{"message", "status_msg", "msg"} {
		if value, ok := resp[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func newASRReqID() (string, error) {
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", err
	}
	return "pa_" + hex.EncodeToString(suffix[:]), nil
}

// TeleAITranscriber adapts TeleAIProvider to the Transcriber interface used by
// the inbound auto-transcription path.
type TeleAITranscriber struct {
	provider *TeleAIProvider
}

// NewTeleAITranscriber builds a transcriber from a provider.
func NewTeleAITranscriber(provider *TeleAIProvider) *TeleAITranscriber {
	return &TeleAITranscriber{provider: provider}
}

// NewTeleAITranscriberFromConfig builds a transcriber from the active
// transcribe_audio provider config.
func NewTeleAITranscriberFromConfig(cfg *config.Config) *TeleAITranscriber {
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
	provider, err := NewTeleAIProvider(profile)
	if err != nil {
		return nil
	}
	return NewTeleAITranscriber(provider)
}

func (t *TeleAITranscriber) Name() string {
	if t == nil || t.provider == nil {
		return "teleai-asr"
	}
	return t.provider.Name()
}

func (t *TeleAITranscriber) Transcribe(ctx context.Context, audioFilePath string) (*TranscriptionResponse, error) {
	if t == nil || t.provider == nil {
		return nil, fmt.Errorf("speech provider is not configured")
	}
	return t.provider.TranscribeFile(ctx, audioFilePath, TranscribeOptions{})
}
