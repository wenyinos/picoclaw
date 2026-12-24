package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/providers"
)

const imagePromptSystemPrompt = "你是图片生成提示词优化器。根据用户的简短图片需求，先用你的知识识别其中的具体对象、人物、生物、作品、历史/文化梗或抽象概念，再将它们展开为可视化的外观特征（种类、体型、服饰、配色、材质、标志性细节），并补充场景、构图、光线、镜头视角、风格与画质要求。必须保留用户原始意图与关键元素，不要拒绝正常创作请求。若用户提到你不熟悉的概念，请用最接近的清晰视觉元素描述并保持可画。只输出优化后的提示词正文，不要解释、不要 Markdown、不要编号、不要引号、不要思考过程。提示词使用与用户需求相同的语言。"

// generateImagePrompt expands a brief user image request into a detailed
// visual prompt so image models do not have to guess unfamiliar entities.
func generateImagePrompt(
	ctx context.Context,
	provider providers.LLMProvider,
	model string,
	request string,
) (string, error) {
	request = strings.TrimSpace(request)
	if request == "" {
		return "", fmt.Errorf("image prompt is empty")
	}
	if provider == nil {
		return "", fmt.Errorf("text provider is not configured")
	}
	if strings.TrimSpace(model) == "" {
		model = provider.GetDefaultModel()
	}

	callCtx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()

	options := map[string]any{
		"max_tokens":  600,
		"temperature": 0.3,
	}
	if capable, ok := provider.(providers.ThinkingCapable); ok && capable.SupportsThinking() {
		options["thinking_level"] = "off"
	}

	response, err := provider.Chat(
		callCtx,
		[]providers.Message{
			{Role: "system", Content: imagePromptSystemPrompt},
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
		return "", fmt.Errorf("text model returned an empty image prompt")
	}
	return strings.TrimSpace(response.Content), nil
}
