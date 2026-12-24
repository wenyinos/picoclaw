package integrationtools

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/audio/asr"
	"github.com/sipeed/picoclaw/pkg/media"
	"github.com/sipeed/picoclaw/pkg/utils"
)

const (
	transcribeMaxHotwords = 500
	transcribeMaxBytes    = 50 << 20 // 50 MiB for an explicit audio URL
)

// audioFileTranscriber is the subset of asr.TeleAIProvider used by the tool.
type audioFileTranscriber interface {
	TranscribeFile(
		ctx context.Context,
		audioFilePath string,
		opts asr.TranscribeOptions,
	) (*asr.TranscriptionResponse, error)
}

// TranscribeAudioTool transcribes a public audio URL or a workspace audio file
// through the configured short speech provider.
type TranscribeAudioTool struct {
	workspace   string
	provider    audioFileTranscriber
	channelGate func(channel string) error
	client      *http.Client
	maxBytes    int64
}

// NewTranscribeAudioTool creates the speech-to-text tool.
func NewTranscribeAudioTool(workspace string, provider audioFileTranscriber) *TranscribeAudioTool {
	client, err := utils.CreateSafeHTTPClient(utils.SafeHTTPClientOptions{
		Timeout:      120 * time.Second,
		MaxRedirects: 5,
	})
	if err != nil {
		client = &http.Client{Timeout: 120 * time.Second}
	}
	return &TranscribeAudioTool{
		workspace: workspace,
		provider:  provider,
		client:    client,
		maxBytes:  transcribeMaxBytes,
	}
}

func (t *TranscribeAudioTool) Name() string { return "transcribe_audio" }

func (t *TranscribeAudioTool) Description() string {
	return "Transcribe speech from an audio URL or a workspace audio file into text using TeleAI short speech recognition. " +
		"Provide either url (public http/https audio) or path (audio file inside the workspace). " +
		"Audio is decoded locally to PCM and submitted in 60-second chunks; optional hotwords and punctuation/ITN switches tune recognition."
}

func (t *TranscribeAudioTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"url": map[string]any{
				"type":        "string",
				"description": "Public http(s) audio URL. Provide url or path, not both.",
			},
			"path": map[string]any{
				"type":        "string",
				"description": "Audio file path inside the workspace. Provide url or path, not both.",
			},
			"hotwords": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Optional domain hotwords (max 500).",
			},
			"enable_punctuation": map[string]any{
				"type":        "boolean",
				"description": "Optional punctuation switch; provider default is enabled.",
			},
			"enable_itn": map[string]any{
				"type":        "boolean",
				"description": "Optional inverse text normalization switch; provider default is enabled.",
			},
			"enable_s2t": map[string]any{
				"type":        "boolean",
				"description": "Optional traditional Chinese output switch.",
			},
		},
		"additionalProperties": false,
	}
}

// SetChannelGate installs the trusted per-channel authorization check.
func (t *TranscribeAudioTool) SetChannelGate(gate func(channel string) error) {
	t.channelGate = gate
}

func (t *TranscribeAudioTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	if t.provider == nil {
		return ErrorResult("speech provider is not configured")
	}
	channel := ToolChannel(ctx)
	chatID := ToolChatID(ctx)
	if channel == "" || chatID == "" {
		return ErrorResult("speech transcription is unavailable without an active channel and chat")
	}
	if t.channelGate == nil {
		return ErrorResult("speech channel authorization is not configured")
	}
	if err := t.channelGate(channel); err != nil {
		return ErrorResult(err.Error()).WithError(err)
	}

	rawURL := strings.TrimSpace(stringArg(args, "url"))
	rawPath := strings.TrimSpace(stringArg(args, "path"))
	if rawURL == "" && rawPath == "" {
		return ErrorResult("url or path is required")
	}
	if rawURL != "" && rawPath != "" {
		return ErrorResult("provide either url or path, not both")
	}

	opts, err := transcribeOptionsFromArgs(args)
	if err != nil {
		return ErrorResult(err.Error())
	}

	var (
		audioPath string
		cleanup   func()
	)
	if rawURL != "" {
		path, tempCleanup, err := t.downloadAudio(ctx, rawURL)
		if err != nil {
			return ErrorResult(err.Error()).WithError(err)
		}
		audioPath = path
		cleanup = tempCleanup
	} else {
		path, err := t.resolveWorkspaceAudio(rawPath)
		if err != nil {
			return ErrorResult(err.Error()).WithError(err)
		}
		audioPath = path
	}
	if cleanup != nil {
		defer cleanup()
	}

	result, err := t.provider.TranscribeFile(ctx, audioPath, opts)
	if err != nil {
		return ErrorResult(err.Error()).WithError(err)
	}
	text := strings.TrimSpace(result.Text)
	if text == "" {
		return ErrorResult("speech transcription returned no text")
	}
	return &ToolResult{ForLLM: text}
}

func (t *TranscribeAudioTool) resolveWorkspaceAudio(rawPath string) (string, error) {
	workspace := strings.TrimSpace(t.workspace)
	if workspace == "" {
		return "", fmt.Errorf("workspace is not configured")
	}
	absWorkspace, err := filepath.Abs(workspace)
	if err != nil {
		return "", fmt.Errorf("resolve workspace: %w", err)
	}
	candidate := rawPath
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(absWorkspace, candidate)
	}
	absPath, err := filepath.Abs(candidate)
	if err != nil {
		return "", fmt.Errorf("resolve audio path: %w", err)
	}
	rel, err := filepath.Rel(absWorkspace, absPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("audio path must stay inside the workspace")
	}
	info, err := os.Lstat(absPath)
	if err != nil {
		return "", fmt.Errorf("audio file is not accessible: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("audio path must be a regular file")
	}
	if !utils.IsAudioFile(filepath.Base(absPath), "") {
		return "", fmt.Errorf("path is not a supported audio file")
	}
	return absPath, nil
}

func (t *TranscribeAudioTool) downloadAudio(ctx context.Context, rawURL string) (string, func(), error) {
	if err := utils.ValidateSafeHTTPURL(rawURL, nil, nil); err != nil {
		return "", nil, fmt.Errorf("rejected audio URL: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", nil, fmt.Errorf("create audio request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	utils.AllowConfiguredProxyFirstHop(req, t.client.Transport)
	resp, err := t.client.Do(req)
	if err != nil {
		return "", nil, fmt.Errorf("download audio: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("audio download returned status %d", resp.StatusCode)
	}
	limit := t.maxBytes
	if limit <= 0 {
		limit = transcribeMaxBytes
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return "", nil, fmt.Errorf("read audio: %w", err)
	}
	if int64(len(body)) > limit {
		return "", nil, fmt.Errorf("audio exceeds %d bytes", limit)
	}
	if len(body) == 0 {
		return "", nil, fmt.Errorf("downloaded audio is empty")
	}
	ext := strings.ToLower(filepath.Ext(req.URL.Path))
	if ext == "" {
		ext = ".audio"
	}
	file, err := os.CreateTemp(media.TempDir(), "asr-input-*"+ext)
	if err != nil {
		return "", nil, fmt.Errorf("create temporary audio file: %w", err)
	}
	path := file.Name()
	cleanup := func() { _ = os.Remove(path) }
	if _, err := file.Write(body); err != nil {
		_ = file.Close()
		cleanup()
		return "", nil, fmt.Errorf("write temporary audio file: %w", err)
	}
	if err := file.Close(); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("close temporary audio file: %w", err)
	}
	return path, cleanup, nil
}

func transcribeOptionsFromArgs(args map[string]any) (asr.TranscribeOptions, error) {
	opts := asr.TranscribeOptions{}
	if raw, exists := args["hotwords"]; exists {
		items, ok := raw.([]any)
		if !ok {
			return opts, fmt.Errorf("hotwords must be an array of strings")
		}
		if len(items) > transcribeMaxHotwords {
			return opts, fmt.Errorf("hotwords must not exceed %d entries", transcribeMaxHotwords)
		}
		hotwords := make([]string, 0, len(items))
		for _, item := range items {
			value, ok := item.(string)
			if !ok {
				return opts, fmt.Errorf("hotwords must be an array of strings")
			}
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				hotwords = append(hotwords, trimmed)
			}
		}
		opts.Hotwords = hotwords
	}
	for key, target := range map[string]**bool{
		"enable_punctuation": &opts.EnablePunctuation,
		"enable_itn":         &opts.EnableITN,
		"enable_s2t":         &opts.EnableS2T,
	} {
		if raw, exists := args[key]; exists {
			value, ok := raw.(bool)
			if !ok {
				return opts, fmt.Errorf("%s must be a boolean", key)
			}
			*target = &value
		}
	}
	return opts, nil
}
