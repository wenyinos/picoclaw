package integrationtools

import (
	"context"
	"strings"

	"github.com/sipeed/picoclaw/pkg/audio/tts"
	"github.com/sipeed/picoclaw/pkg/media"
)

type SendTTSTool struct {
	provider    tts.TTSProvider
	mediaStore  media.MediaStore
	channelGate func(channel string) error
}

func NewSendTTSTool(provider tts.TTSProvider, store media.MediaStore) *SendTTSTool {
	return &SendTTSTool{
		provider:   provider,
		mediaStore: store,
	}
}

func (t *SendTTSTool) Name() string { return "send_tts" }

func (t *SendTTSTool) Description() string {
	return "Synthesize speech from text and send MP3 audio to the current user. " +
		"Supported modes depend on the configured provider; voice is available only when enabled for the current channel."
}

func (t *SendTTSTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"text": map[string]any{
				"type":        "string",
				"description": "The text to synthesize. Use a concise spoken style without markdown, emojis, or code. May be omitted only for MiMo design mode with text preview optimization.",
			},
			"mode": map[string]any{
				"type":        "string",
				"enum":        []string{tts.ModePreset, tts.ModeStyle, tts.ModeDesign},
				"description": "Synthesis mode. Missing uses the configured provider default.",
			},
			"voice": map[string]any{
				"type":        "string",
				"description": "Optional voice ID overriding the configured provider default.",
			},
			"style": map[string]any{
				"type":        "string",
				"description": "Optional natural-language style instruction for preset/style modes.",
			},
			"voice_description": map[string]any{
				"type":        "string",
				"description": "Voice description for MiMo design mode.",
			},
			"optimize_text_preview": map[string]any{
				"type":        "boolean",
				"description": "For MiMo design mode, override whether the provider optimizes target text.",
			},
			"filename": map[string]any{
				"type":        "string",
				"description": "Optional MP3 filename for the generated audio.",
			},
		},
		"additionalProperties": false,
	}
}

func (t *SendTTSTool) SetMediaStore(store media.MediaStore) {
	t.mediaStore = store
}

// SetChannelGate installs the trusted per-channel authorization check. The
// agent host must set this for the tool to be usable.
func (t *SendTTSTool) SetChannelGate(gate func(channel string) error) {
	t.channelGate = gate
}

func (t *SendTTSTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	if t.provider == nil {
		return ErrorResult("TTS provider is not configured")
	}
	if t.channelGate == nil {
		return ErrorResult("voice channel authorization is not configured")
	}

	channel := ToolChannel(ctx)
	chatID := ToolChatID(ctx)
	if channel == "" || chatID == "" {
		return ErrorResult("voice is unavailable without an active channel and chat")
	}
	if err := t.channelGate(channel); err != nil {
		return ErrorResult(err.Error()).WithError(err)
	}

	text := strings.TrimSpace(stringArg(args, "text"))
	request := tts.SynthesisRequest{
		Mode:             strings.TrimSpace(stringArg(args, "mode")),
		Text:             text,
		Voice:            strings.TrimSpace(stringArg(args, "voice")),
		Style:            strings.TrimSpace(stringArg(args, "style")),
		VoiceDescription: strings.TrimSpace(stringArg(args, "voice_description")),
	}
	if raw, exists := args["optimize_text_preview"]; exists {
		value, ok := raw.(bool)
		if !ok {
			return ErrorResult("optimize_text_preview must be a boolean")
		}
		request.OptimizeTextPreview = &value
	}

	filename := strings.TrimSpace(stringArg(args, "filename"))
	var (
		ref     string
		preview string
		err     error
	)
	if provider, ok := t.provider.(tts.RequestTTSProvider); ok {
		result, requestErr := provider.SynthesizeWithRequest(ctx, request)
		if requestErr != nil {
			return ErrorResult(requestErr.Error()).WithError(requestErr)
		}
		preview = strings.TrimSpace(result.FinalTextPreview)
		ref, err = tts.StoreSynthesisResult(result, t.mediaStore, filename, channel, chatID)
	} else {
		if request.Mode != "" && request.Mode != tts.ModePreset {
			return ErrorResult("the configured TTS provider does not support voice modes")
		}
		if request.Voice != "" || request.Style != "" || request.VoiceDescription != "" ||
			request.OptimizeTextPreview != nil {
			return ErrorResult("the configured TTS provider does not support voice mode options")
		}
		ref, err = tts.SynthesizeAndStore(
			ctx,
			t.provider,
			t.mediaStore,
			text,
			filename,
			channel,
			chatID,
		)
	}
	if err != nil {
		return ErrorResult(err.Error()).WithError(err)
	}

	forUser := text
	if preview != "" {
		forUser = preview
	}

	return &ToolResult{
		ForLLM:          "TTS audio sent",
		ForUser:         forUser,
		Media:           []string{ref},
		ResponseHandled: true,
	}
}

func stringArg(args map[string]any, key string) string {
	value, _ := args[key].(string)
	return value
}
