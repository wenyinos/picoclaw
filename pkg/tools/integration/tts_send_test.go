package integrationtools

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/audio/tts"
	"github.com/sipeed/picoclaw/pkg/media"
)

type recordingTTSProvider struct {
	calls   int
	request tts.SynthesisRequest
}

func (p *recordingTTSProvider) Name() string { return "recording-tts" }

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
	if result.ForUser != "spoken preview" {
		t.Fatalf("ForUser = %q", result.ForUser)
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
