package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/providers"
)

type recordingVoiceDesignProvider struct {
	supportsThinking bool
	response         string
	err              error
	calls            int
	messages         []providers.Message
	tools            []providers.ToolDefinition
	model            string
	options          map[string]any
}

func (p *recordingVoiceDesignProvider) Chat(
	_ context.Context,
	messages []providers.Message,
	tools []providers.ToolDefinition,
	model string,
	options map[string]any,
) (*providers.LLMResponse, error) {
	p.calls++
	p.messages = messages
	p.tools = tools
	p.model = model
	p.options = options
	if p.err != nil {
		return nil, p.err
	}
	return &providers.LLMResponse{Content: p.response}, nil
}

func (p *recordingVoiceDesignProvider) GetDefaultModel() string { return "default-model" }

func (p *recordingVoiceDesignProvider) SupportsThinking() bool { return p.supportsThinking }

func TestGenerateVoiceDesignDescriptionUsesFastOneShotCall(t *testing.T) {
	t.Parallel()
	provider := &recordingVoiceDesignProvider{
		supportsThinking: true,
		response:         "  温柔清亮的女声，语速稍慢  ",
	}
	description, err := generateVoiceDesignDescription(
		context.Background(),
		provider,
		"",
		"御姐音",
	)
	if err != nil {
		t.Fatalf("generateVoiceDesignDescription: %v", err)
	}
	if description != "温柔清亮的女声，语速稍慢" {
		t.Fatalf("description = %q", description)
	}
	if provider.calls != 1 {
		t.Fatalf("calls = %d", provider.calls)
	}
	if provider.model != "default-model" {
		t.Fatalf("model = %q", provider.model)
	}
	if len(provider.tools) != 0 {
		t.Fatalf("tools = %#v", provider.tools)
	}
	if len(provider.messages) != 2 ||
		provider.messages[0].Role != "system" ||
		!strings.Contains(provider.messages[1].Content, "御姐音") {
		t.Fatalf("messages = %#v", provider.messages)
	}
	if provider.options["max_tokens"] != 96 || provider.options["temperature"] != 0.2 {
		t.Fatalf("options = %#v", provider.options)
	}
	if provider.options["thinking_level"] != "off" {
		t.Fatalf("thinking_level = %#v", provider.options["thinking_level"])
	}
}

func TestGenerateVoiceDesignDescriptionSkipsThinkingWhenUnsupported(t *testing.T) {
	t.Parallel()
	provider := &recordingVoiceDesignProvider{
		response: "低沉男声",
	}
	if _, err := generateVoiceDesignDescription(context.Background(), provider, "custom-model", "低沉男声"); err != nil {
		t.Fatalf("generateVoiceDesignDescription: %v", err)
	}
	if provider.model != "custom-model" {
		t.Fatalf("model = %q", provider.model)
	}
	if _, ok := provider.options["thinking_level"]; ok {
		t.Fatalf("unexpected thinking_level: %#v", provider.options)
	}
}

func TestGenerateVoiceDesignDescriptionRejectsInvalidInput(t *testing.T) {
	t.Parallel()
	provider := &recordingVoiceDesignProvider{response: "温柔女声"}
	if _, err := generateVoiceDesignDescription(context.Background(), provider, "", "  "); err == nil {
		t.Fatal("expected empty request error")
	}
	if _, err := generateVoiceDesignDescription(context.Background(), nil, "", "御姐音"); err == nil {
		t.Fatal("expected nil provider error")
	}
	provider.response = "   "
	if _, err := generateVoiceDesignDescription(context.Background(), provider, "", "御姐音"); err == nil {
		t.Fatal("expected empty response error")
	}
	provider.err = errors.New("provider failed")
	if _, err := generateVoiceDesignDescription(context.Background(), provider, "", "御姐音"); err == nil {
		t.Fatal("expected provider error")
	}
}
