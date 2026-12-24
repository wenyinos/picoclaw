package integrationtools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sipeed/picoclaw/pkg/audio/asr"
	"github.com/sipeed/picoclaw/pkg/utils"
)

const (
	transcribeMaxHotwords = 500
)

// TranscribeAudioTool transcribes a public audio URL or a workspace audio file
// through the configured speech provider.
type TranscribeAudioTool struct {
	workspace   string
	provider    *asr.TeleAIProvider
	resolver    asr.FileLinkResolver
	channelGate func(channel string) error
}

// NewTranscribeAudioTool creates the speech-to-text tool. resolver maps local
// workspace audio paths to public URLs; nil disables local-path transcription.
func NewTranscribeAudioTool(
	workspace string,
	provider *asr.TeleAIProvider,
	resolver asr.FileLinkResolver,
) *TranscribeAudioTool {
	return &TranscribeAudioTool{
		workspace: workspace,
		provider:  provider,
		resolver:  resolver,
	}
}

func (t *TranscribeAudioTool) Name() string { return "transcribe_audio" }

func (t *TranscribeAudioTool) Description() string {
	return "Transcribe speech from an audio URL or a workspace audio file into text. " +
		"Provide either url (public http/https audio) or path (audio file inside the workspace). " +
		"Optional hotwords, prompt, smart_level, speaker_diarization and dialect_translation tune recognition."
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
			"prompt": map[string]any{
				"type":        "string",
				"description": "Optional short scene description to help domain vocabulary.",
			},
			"smart_level": map[string]any{
				"type":        "integer",
				"minimum":     0,
				"maximum":     2,
				"description": "Optional smart polish level: 0 conservative, 1 light, 2 structured.",
			},
			"speaker_diarization": map[string]any{
				"type":        "boolean",
				"description": "Optional speaker separation (single-channel audio only).",
			},
			"dialect_translation": map[string]any{
				"type":        "boolean",
				"description": "Optional dialect-to-Mandarin translation.",
			},
		},
		"additionalProperties": false,
	}
}

// SetChannelGate installs the trusted per-channel authorization check.
func (t *TranscribeAudioTool) SetChannelGate(gate func(channel string) error) {
	t.channelGate = gate
}

// SetFileLinkResolver installs the resolver that maps local audio paths to
// public URLs. The gateway injects its signed media bridge before the tool is
// reachable.
func (t *TranscribeAudioTool) SetFileLinkResolver(resolver asr.FileLinkResolver) {
	t.resolver = resolver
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

	fileURL := rawURL
	if fileURL == "" {
		resolved, err := t.resolveLocalAudio(ctx, rawPath)
		if err != nil {
			return ErrorResult(err.Error()).WithError(err)
		}
		fileURL = resolved
	}

	result, err := t.provider.TranscribeURL(ctx, fileURL, opts)
	if err != nil {
		return ErrorResult(err.Error()).WithError(err)
	}
	text := strings.TrimSpace(result.Text)
	if text == "" {
		return ErrorResult("speech transcription returned no text")
	}
	return &ToolResult{ForLLM: text}
}

func (t *TranscribeAudioTool) resolveLocalAudio(ctx context.Context, rawPath string) (string, error) {
	if t.resolver == nil {
		return "", fmt.Errorf("local audio transcription requires a configured public_base_url bridge")
	}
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
	return t.resolver(ctx, absPath)
}

func transcribeOptionsFromArgs(args map[string]any) (asr.TranscribeOptions, error) {
	opts := asr.TranscribeOptions{
		Prompt: strings.TrimSpace(stringArg(args, "prompt")),
	}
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
	if _, exists := args["smart_level"]; exists {
		value, err := getInt64Arg(args, "smart_level", 1)
		if err != nil {
			return opts, fmt.Errorf("smart_level must be an integer")
		}
		if value < 0 || value > 2 {
			return opts, fmt.Errorf("smart_level must be 0, 1, or 2")
		}
		level := int(value)
		opts.SmartLevel = &level
	}
	if raw, exists := args["speaker_diarization"]; exists {
		value, ok := raw.(bool)
		if !ok {
			return opts, fmt.Errorf("speaker_diarization must be a boolean")
		}
		opts.SpeakerDiarization = &value
	}
	if raw, exists := args["dialect_translation"]; exists {
		value, ok := raw.(bool)
		if !ok {
			return opts, fmt.Errorf("dialect_translation must be a boolean")
		}
		opts.DialectTranslation = &value
	}
	return opts, nil
}
