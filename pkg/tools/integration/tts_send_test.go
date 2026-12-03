package integrationtools

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/audio/tts"
	"github.com/sipeed/picoclaw/pkg/media"
)

type recordingTTSProvider struct {
	calls           int
	name            string
	designMode      string
	instructionMode string
	defaultMode     string
	request         tts.SynthesisRequest
}

func (p *recordingTTSProvider) Name() string {
	if p.name != "" {
		return p.name
	}
	return "recording-tts"
}

func (p *recordingTTSProvider) VoiceDesignMode() string {
	if p.designMode != "" {
		return p.designMode
	}
	return tts.VoiceDesignModeCustom
}

func (p *recordingTTSProvider) VoiceInstructionMode() string {
	if p.instructionMode != "" {
		return p.instructionMode
	}
	return tts.InstructionModeCustom
}

func (p *recordingTTSProvider) DefaultVoiceMode() string {
	if p.defaultMode != "" {
		return p.defaultMode
	}
	return tts.ModePreset
}

func (p *recordingTTSProvider) Synthesize(context.Context, string) (io.ReadCloser, error) {
	p.calls++
	return io.NopCloser(strings.NewReader("audio")), nil
}

func (p *recordingTTSProvider) SynthesizeWithRequest(
	_ context.Context,
	req tts.SynthesisRequest,
) (*tts.SynthesisResult, error) {
	p.calls++
	p.request = req
	return &tts.SynthesisResult{
		Stream:           io.NopCloser(strings.NewReader("ID3audio")),
		FileExt:          ".mp3",
		ContentType:      "audio/mpeg",
		FinalTextPreview: "spoken preview",
	}, nil
}

func TestSendTTSToolRequiresChannelGate(t *testing.T) {
	t.Parallel()
	provider := &recordingTTSProvider{}
	tool := NewSendTTSTool(provider, media.NewFileMediaStore())
	result := tool.Execute(
		WithToolContext(context.Background(), "qq", "chat-1"),
		map[string]any{"text": "hello"},
	)
	if !result.IsError {
		t.Fatal("expected gate configuration error")
	}
	if provider.calls != 0 {
		t.Fatalf("provider calls = %d", provider.calls)
	}
}

func TestSendTTSToolDeniesBeforeSynthesis(t *testing.T) {
	t.Parallel()
	provider := &recordingTTSProvider{}
	tool := NewSendTTSTool(provider, media.NewFileMediaStore())
	tool.SetChannelGate(func(string) error { return context.Canceled })
	result := tool.Execute(
		WithToolContext(context.Background(), "qq", "chat-1"),
		map[string]any{"text": "hello"},
	)
	if !result.IsError {
		t.Fatal("expected channel denial")
	}
	if provider.calls != 0 {
		t.Fatalf("provider calls = %d", provider.calls)
	}
}

func TestSendTTSToolUsesRequestModeAndStoresAudio(t *testing.T) {
	t.Parallel()
	provider := &recordingTTSProvider{}
	store := media.NewFileMediaStore()
	tool := NewSendTTSTool(provider, store)
	tool.SetChannelGate(func(channel string) error {
		if channel != "qq" {
			t.Fatalf("channel = %q", channel)
		}
		return nil
	})

	optimize := false
	result := tool.Execute(
		WithToolContext(context.Background(), "qq", "chat-1"),
		map[string]any{
			"mode":                  tts.ModeDesign,
			"voice_description":     "soft narrator",
			"optimize_text_preview": optimize,
			"filename":              "reply.wav",
		},
	)
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.ForLLM)
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls = %d", provider.calls)
	}
	if provider.request.Mode != tts.ModeDesign || provider.request.VoiceDescription != "soft narrator" {
		t.Fatalf("request = %#v", provider.request)
	}
	if provider.request.OptimizeTextPreview == nil || *provider.request.OptimizeTextPreview {
		t.Fatal("explicit false optimize override was not preserved")
	}
	if result.ForUser != "" {
		t.Fatalf("voice reply must not include a text caption: %q", result.ForUser)
	}
	if !result.ResponseHandled || len(result.Media) != 1 {
		t.Fatalf("result = %#v", result)
	}
	path, meta, err := store.ResolveWithMeta(result.Media[0])
	if err != nil {
		t.Fatalf("ResolveWithMeta: %v", err)
	}
	if !strings.HasSuffix(path, ".mp3") || meta.ContentType != "audio/mpeg" || meta.Filename != "reply.mp3" {
		t.Fatalf("stored media = %q %#v", path, meta)
	}
}

func TestSendTTSToolGeneratesDesignDescriptionFromVoiceRequest(t *testing.T) {
	t.Parallel()
	provider := &recordingTTSProvider{name: "mimo-tts", designMode: tts.VoiceDesignModeAuto}
	tool := NewSendTTSTool(provider, media.NewFileMediaStore())
	tool.SetChannelGate(func(string) error { return nil })

	var generatedFrom string
	tool.SetDescriptionGenerator(func(_ context.Context, request string) (string, error) {
		generatedFrom = request
		return "\"温柔清亮的女声\"\n多余的说明", nil
	})

	result := tool.Execute(
		WithToolContext(context.Background(), "qq", "chat-1"),
		map[string]any{
			"mode":          tts.ModeDesign,
			"voice_request": "御姐音，语速稍慢",
			"text":          "你好",
		},
	)
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.ForLLM)
	}
	if generatedFrom != "御姐音，语速稍慢" {
		t.Fatalf("generator request = %q", generatedFrom)
	}
	if provider.request.Mode != tts.ModeDesign {
		t.Fatalf("mode = %q", provider.request.Mode)
	}
	if provider.request.VoiceDescription != "温柔清亮的女声" {
		t.Fatalf("voice description = %q", provider.request.VoiceDescription)
	}
}

func TestSendTTSToolFallsBackToRawVoiceRequest(t *testing.T) {
	t.Parallel()
	provider := &recordingTTSProvider{name: "mimo-tts", designMode: tts.VoiceDesignModeAuto}
	tool := NewSendTTSTool(provider, media.NewFileMediaStore())
	tool.SetChannelGate(func(string) error { return nil })
	tool.SetDescriptionGenerator(func(context.Context, string) (string, error) {
		return "", errors.New("text model unavailable")
	})

	result := tool.Execute(
		WithToolContext(context.Background(), "qq", "chat-1"),
		map[string]any{
			"mode":          tts.ModeDesign,
			"voice_request": "低沉男声",
			"text":          "你好",
		},
	)
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.ForLLM)
	}
	if provider.request.VoiceDescription != "低沉男声" {
		t.Fatalf("voice description = %q", provider.request.VoiceDescription)
	}
}

func TestSendTTSToolSkipsGeneratorForPrewrittenDescription(t *testing.T) {
	t.Parallel()
	provider := &recordingTTSProvider{name: "mimo-tts"}
	tool := NewSendTTSTool(provider, media.NewFileMediaStore())
	tool.SetChannelGate(func(string) error { return nil })

	generatorCalls := 0
	tool.SetDescriptionGenerator(func(context.Context, string) (string, error) {
		generatorCalls++
		return "generated", nil
	})

	result := tool.Execute(
		WithToolContext(context.Background(), "qq", "chat-1"),
		map[string]any{
			"mode":              tts.ModeDesign,
			"voice_request":     "御姐音",
			"voice_description": "低沉男声，语速平稳",
			"text":              "你好",
		},
	)
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.ForLLM)
	}
	if generatorCalls != 0 {
		t.Fatalf("generator calls = %d", generatorCalls)
	}
	if provider.request.VoiceDescription != "低沉男声，语速平稳" {
		t.Fatalf("voice description = %q", provider.request.VoiceDescription)
	}
}

func TestSendTTSToolSkipsGeneratorForCustomPreset(t *testing.T) {
	t.Parallel()
	provider := &recordingTTSProvider{name: "mimo-tts", designMode: tts.VoiceDesignModeCustom}
	tool := NewSendTTSTool(provider, media.NewFileMediaStore())
	tool.SetChannelGate(func(string) error { return nil })

	generatorCalls := 0
	tool.SetDescriptionGenerator(func(context.Context, string) (string, error) {
		generatorCalls++
		return "generated", nil
	})

	result := tool.Execute(
		WithToolContext(context.Background(), "qq", "chat-1"),
		map[string]any{
			"mode":          tts.ModeDesign,
			"voice_request": "御姐音",
			"text":          "你好",
		},
	)
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.ForLLM)
	}
	if generatorCalls != 0 {
		t.Fatalf("generator calls = %d", generatorCalls)
	}
	if provider.request.VoiceDescription != "" {
		t.Fatalf("tool must not inject a custom-preset description: %q", provider.request.VoiceDescription)
	}
}

func TestSendTTSToolGeneratesQwenStyleInstruction(t *testing.T) {
	t.Parallel()
	provider := &recordingTTSProvider{
		name:            "qwen-audio-tts",
		instructionMode: tts.InstructionModeAuto,
		defaultMode:     tts.ModeStyle,
	}
	tool := NewSendTTSTool(provider, media.NewFileMediaStore())
	tool.SetChannelGate(func(string) error { return nil })

	var generatedFrom string
	tool.SetStyleGenerator(func(_ context.Context, request string) (string, error) {
		generatedFrom = request
		return "\"开心一点，语速稍快\"\n多余说明", nil
	})

	result := tool.Execute(
		WithToolContext(context.Background(), "qq", "chat-1"),
		map[string]any{
			"voice_request": "开心一点，语速快些",
			"text":          "你好",
		},
	)
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.ForLLM)
	}
	if generatedFrom != "开心一点，语速快些" {
		t.Fatalf("generator request = %q", generatedFrom)
	}
	if provider.request.Mode != "" {
		t.Fatalf("mode = %q", provider.request.Mode)
	}
	if provider.request.Style != "开心一点，语速稍快" {
		t.Fatalf("style = %q", provider.request.Style)
	}
}

func TestSendTTSToolSkipsQwenStyleGeneratorForCustomPreset(t *testing.T) {
	t.Parallel()
	provider := &recordingTTSProvider{
		name:            "qwen-audio-tts",
		instructionMode: tts.InstructionModeCustom,
		defaultMode:     tts.ModeStyle,
	}
	tool := NewSendTTSTool(provider, media.NewFileMediaStore())
	tool.SetChannelGate(func(string) error { return nil })

	generatorCalls := 0
	tool.SetStyleGenerator(func(context.Context, string) (string, error) {
		generatorCalls++
		return "generated", nil
	})

	result := tool.Execute(
		WithToolContext(context.Background(), "qq", "chat-1"),
		map[string]any{
			"voice_request": "开心一点",
			"text":          "你好",
		},
	)
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.ForLLM)
	}
	if generatorCalls != 0 {
		t.Fatalf("generator calls = %d", generatorCalls)
	}
	if provider.request.Style != "" {
		t.Fatalf("tool must not inject a custom-preset style: %q", provider.request.Style)
	}
}
