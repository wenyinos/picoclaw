package integrationtools

import (
	"context"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/audio/tts"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/media"
)

type SendTTSTool struct {
	provider             tts.TTSProvider
	mediaStore           media.MediaStore
	channelGate          func(channel string) error
	descriptionGenerator func(ctx context.Context, request string) (string, error)
	styleGenerator       func(ctx context.Context, request string) (string, error)
}

func NewSendTTSTool(provider tts.TTSProvider, store media.MediaStore) *SendTTSTool {
	return &SendTTSTool{
		provider:   provider,
		mediaStore: store,
	}
}

func (t *SendTTSTool) Name() string { return "send_tts" }

func (t *SendTTSTool) Description() string {
	return "Synthesize speech and send MP3 audio as the reply. " +
		"Use this tool when the user asks you to speak, sing, tell a joke or story aloud, or explicitly requests a voice/audio reply. " +
		"The voice message is the entire reply; do not also send the same content as text. " +
		"Supported modes depend on the configured provider; voice is available only when enabled for the current channel. " +
		"For MiMo design mode with the auto-generate setting, provide a short voice_request describing the desired voice; " +
		"send_tts quickly asks the text model for one concise voice-design sentence and passes it to MiMo. " +
		"For Qwen style mode with the auto-generate setting, provide a short voice_request; send_tts asks the text model for one concise speaking-style instruction. " +
		"When the backend uses a custom preset, the preset is authoritative and voice_request is ignored. " +
		"Do not overthink or spend extra turns refining the description. The spoken content belongs in text."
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
				"description": "Optional style instruction for MiMo style mode or Qwen auto-generate style mode. Ignored by Qwen custom-preset style mode.",
			},
			"voice_request": map[string]any{
				"type":        "string",
				"description": "Short user voice or style request for auto-generate design/style modes, for example '温柔御姐音，语速稍慢' or '开心一点，语速快些'. Ignored when the backend uses a custom preset. No extra planning is needed.",
			},
			"voice_description": map[string]any{
				"type":        "string",
				"description": "Optional prewritten MiMo design-mode description for auto-generate mode. Custom-preset mode ignores it.",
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

// SetDescriptionGenerator injects a fast text-model call used only for MiMo
// design mode. The callback must return a short description or an error.
func (t *SendTTSTool) SetDescriptionGenerator(
	generator func(ctx context.Context, request string) (string, error),
) {
	t.descriptionGenerator = generator
}

// SetStyleGenerator injects a fast text-model call used only for Qwen style
// mode when the backend selects auto-generation.
func (t *SendTTSTool) SetStyleGenerator(
	generator func(ctx context.Context, request string) (string, error),
) {
	t.styleGenerator = generator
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

	voiceRequest := strings.TrimSpace(stringArg(args, "voice_request"))
	effectiveMode := request.Mode
	if effectiveMode == "" {
		if provider, ok := t.provider.(tts.VoiceModeProvider); ok {
			effectiveMode = provider.DefaultVoiceMode()
		}
	}
	if voiceRequest != "" {
		switch {
		case effectiveMode == tts.ModeDesign && request.VoiceDescription == "":
			if provider, ok := t.provider.(tts.VoiceDesignModeProvider); ok &&
				provider.VoiceDesignMode() == tts.VoiceDesignModeAuto {
				request.VoiceDescription = t.generateInstruction(ctx, t.descriptionGenerator, voiceRequest)
				if request.VoiceDescription == "" {
					request.VoiceDescription = normalizeGeneratedInstruction(voiceRequest)
				}
			}
		case effectiveMode == tts.ModeStyle && request.Style == "":
			if provider, ok := t.provider.(tts.VoiceInstructionModeProvider); ok &&
				provider.VoiceInstructionMode() == tts.InstructionModeAuto {
				request.Style = t.generateInstruction(ctx, t.styleGenerator, voiceRequest)
				if request.Style == "" {
					request.Style = normalizeGeneratedInstruction(voiceRequest)
				}
			}
		}
	}

	filename := strings.TrimSpace(stringArg(args, "filename"))
	var (
		ref string
		err error
	)
	if provider, ok := t.provider.(tts.RequestTTSProvider); ok {
		result, requestErr := provider.SynthesizeWithRequest(ctx, request)
		if requestErr != nil {
			return ErrorResult(requestErr.Error()).WithError(requestErr)
		}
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

	return &ToolResult{
		ForLLM:          "TTS audio sent",
		Media:           []string{ref},
		ResponseHandled: true,
	}
}

func stringArg(args map[string]any, key string) string {
	value, _ := args[key].(string)
	return value
}

func (t *SendTTSTool) generateInstruction(
	ctx context.Context,
	generator func(ctx context.Context, request string) (string, error),
	request string,
) string {
	if generator == nil {
		return ""
	}
	genCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	result, err := generator(genCtx, request)
	cancel()
	if err != nil {
		logger.WarnCF("voice-tts", "Voice instruction generation failed; using raw request", map[string]any{
			"error": err.Error(),
		})
	}
	return normalizeGeneratedInstruction(result)
}

func normalizeGeneratedInstruction(instruction string) string {
	instruction = strings.TrimSpace(instruction)
	if idx := strings.IndexByte(instruction, '\n'); idx >= 0 {
		instruction = strings.TrimSpace(instruction[:idx])
	}
	instruction = strings.Trim(instruction, "\"'`“”‘’ ")
	runes := []rune(instruction)
	if len(runes) > 240 {
		instruction = string(runes[:240])
	}
	return strings.TrimSpace(instruction)
}
