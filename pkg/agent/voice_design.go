package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/providers"
)

const (
	voiceDesignSystemPrompt = "你是语音音色描述生成器。根据用户需求，用一句中文描述声音，只包含与目标音色相关的年龄、性别、音色质感、情绪、语速或场景特征。只输出这一句话，不要解释，不要 Markdown，不要引号，不要思考过程。"
	voiceStyleSystemPrompt  = "你是语音风格指令生成器。根据用户需求，用一句中文描述说话风格，只包含情绪、语气、语速、重音或场景特征。不要描述年龄、性别或音色身份。只输出这一句话，不要解释，不要 Markdown，不要引号，不要思考过程。"
)

func generateVoiceDesignDescription(
	ctx context.Context,
	provider providers.LLMProvider,
	model string,
	request string,
) (string, error) {
	return generateVoiceInstruction(ctx, provider, model, voiceDesignSystemPrompt, request)
}

func generateVoiceStyleInstruction(
	ctx context.Context,
	provider providers.LLMProvider,
	model string,
	request string,
) (string, error) {
	return generateVoiceInstruction(ctx, provider, model, voiceStyleSystemPrompt, request)
}

func generateVoiceInstruction(
	ctx context.Context,
	provider providers.LLMProvider,
	model string,
	systemPrompt string,
	request string,
) (string, error) {
	request = strings.TrimSpace(request)
	if request == "" {
		return "", fmt.Errorf("voice request is empty")
	}
	if provider == nil {
		return "", fmt.Errorf("text provider is not configured")
	}
	if strings.TrimSpace(model) == "" {
		model = provider.GetDefaultModel()
	}

	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	options := map[string]any{
		"max_tokens":  96,
		"temperature": 0.2,
	}
	if capable, ok := provider.(providers.ThinkingCapable); ok && capable.SupportsThinking() {
		options["thinking_level"] = "off"
	}

	response, err := provider.Chat(
		callCtx,
		[]providers.Message{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: "用户需求：" + request},
		},
		nil,
		model,
		options,
	)
	if err != nil {
		return "", err
	}
	if response == nil || strings.TrimSpace(response.Content) == "" {
		return "", fmt.Errorf("text model returned an empty voice instruction")
	}
	return strings.TrimSpace(response.Content), nil
}
