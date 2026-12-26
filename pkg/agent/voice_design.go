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
	text, _, err := generateVoiceDesignDescriptionWithUsage(ctx, provider, model, request)
	return text, err
}

func generateVoiceDesignDescriptionWithUsage(
	ctx context.Context,
	provider providers.LLMProvider,
	model string,
	request string,
) (string, *providers.UsageInfo, error) {
	return generateVoiceInstructionWithUsage(ctx, provider, model, voiceDesignSystemPrompt, request)
}

func generateVoiceStyleInstruction(
	ctx context.Context,
	provider providers.LLMProvider,
	model string,
	request string,
) (string, error) {
	text, _, err := generateVoiceStyleInstructionWithUsage(ctx, provider, model, request)
	return text, err
}

func generateVoiceStyleInstructionWithUsage(
	ctx context.Context,
	provider providers.LLMProvider,
	model string,
	request string,
) (string, *providers.UsageInfo, error) {
	return generateVoiceInstructionWithUsage(ctx, provider, model, voiceStyleSystemPrompt, request)
}

func generateVoiceInstructionWithUsage(
	ctx context.Context,
	provider providers.LLMProvider,
	model string,
	systemPrompt string,
	request string,
) (string, *providers.UsageInfo, error) {
	return generateOneShotInstructionWithUsage(
		ctx,
		provider,
		model,
		systemPrompt,
		request,
		5*time.Second,
		96,
		0.2,
		"voice request is empty",
		"text model returned an empty voice instruction",
	)
}

// generateOneShotInstruction performs a single fast text-model call with no
// tools, used for short helper generations such as voice and image prompts.
func generateOneShotInstruction(
	ctx context.Context,
	provider providers.LLMProvider,
	model string,
	systemPrompt string,
	request string,
	timeout time.Duration,
	maxTokens int,
	temperature float64,
	emptyRequestErr string,
	emptyResponseErr string,
) (string, error) {
	text, _, err := generateOneShotInstructionWithUsage(
		ctx, provider, model, systemPrompt, request, timeout, maxTokens, temperature, emptyRequestErr, emptyResponseErr,
	)
	return text, err
}

func generateOneShotInstructionWithUsage(
	ctx context.Context,
	provider providers.LLMProvider,
	model string,
	systemPrompt string,
	request string,
	timeout time.Duration,
	maxTokens int,
	temperature float64,
	emptyRequestErr string,
	emptyResponseErr string,
) (string, *providers.UsageInfo, error) {
	request = strings.TrimSpace(request)
	if request == "" {
		return "", nil, fmt.Errorf("%s", emptyRequestErr)
	}
	if provider == nil {
		return "", nil, fmt.Errorf("text provider is not configured")
	}
	if strings.TrimSpace(model) == "" {
		model = provider.GetDefaultModel()
	}

	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	options := map[string]any{
		"max_tokens":  maxTokens,
		"temperature": temperature,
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
		return "", nil, err
	}
	if response == nil || strings.TrimSpace(response.Content) == "" {
		var usageInfo *providers.UsageInfo
		if response != nil {
			usageInfo = response.Usage
		}
		return "", usageInfo, fmt.Errorf("%s", emptyResponseErr)
	}
	return strings.TrimSpace(response.Content), response.Usage, nil
}
