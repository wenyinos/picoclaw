package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/providers"
)

func TestGenerateImagePromptUsesFastOneShotCall(t *testing.T) {
	t.Parallel()
	provider := &recordingVoiceDesignProvider{
		supportsThinking: true,
		response:         "  一只白色大鹈鹕，长喙带喉囊，翅膀展开，背上骑着身着黑色秦朝龙袍、头戴冕旒的秦始皇，咸阳宫背景，电影级写实，广角构图  ",
	}
	prompt, err := generateImagePrompt(
		context.Background(),
		provider,
		"",
		"画鹈鹕骑秦始皇",
	)
	if err != nil {
		t.Fatalf("generateImagePrompt: %v", err)
	}
	if !strings.Contains(prompt, "鹈鹕") || !strings.Contains(prompt, "秦始皇") {
		t.Fatalf("prompt = %q", prompt)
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
		!strings.Contains(provider.messages[0].Content, "鹈鹕") &&
			!strings.Contains(provider.messages[0].Content, "视觉") ||
		!strings.Contains(provider.messages[1].Content, "画鹈鹕骑秦始皇") {
		t.Fatalf("messages = %#v", provider.messages)
	}
	if provider.options["max_tokens"] != 600 || provider.options["temperature"] != 0.3 {
		t.Fatalf("options = %#v", provider.options)
	}
	if provider.options["thinking_level"] != "off" {
		t.Fatalf("thinking_level = %#v", provider.options["thinking_level"])
	}
}

func TestGenerateImagePromptValidationAndErrors(t *testing.T) {
	t.Parallel()
	provider := &recordingVoiceDesignProvider{response: "ok"}
	if _, err := generateImagePrompt(context.Background(), provider, "", "  "); err == nil {
		t.Fatal("empty request must fail")
	}
	if _, err := generateImagePrompt(context.Background(), nil, "", "画一只猫"); err == nil {
		t.Fatal("nil provider must fail")
	}
	provider = &recordingVoiceDesignProvider{err: errors.New("provider unavailable")}
	if _, err := generateImagePrompt(context.Background(), provider, "", "画一只猫"); err == nil {
		t.Fatal("provider error must propagate")
	}
	provider = &recordingVoiceDesignProvider{response: "   "}
	if _, err := generateImagePrompt(context.Background(), provider, "", "画一只猫"); err == nil {
		t.Fatal("empty response must fail")
	}
}

var _ providers.LLMProvider = (*recordingVoiceDesignProvider)(nil)
