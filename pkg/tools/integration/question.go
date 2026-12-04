package integrationtools

import (
	"context"
	"fmt"
	"strings"
)

const (
	questionMinOptions = 2
	questionMaxOptions = 6
)

// QuestionRequest is the trusted host request created by the question tool.
type QuestionRequest struct {
	SessionKey string
	Channel    string
	ChatID     string
	Question   string
	Options    []string
}

// QuestionTool asks the user a numbered multiple-choice question. The host
// stores the pending question and consumes the next matching chat reply.
type QuestionTool struct {
	ask func(ctx context.Context, req QuestionRequest) error
}

func NewQuestionTool() *QuestionTool {
	return &QuestionTool{}
}

func (t *QuestionTool) Name() string { return "question" }

func (t *QuestionTool) Description() string {
	return "Ask the user a multiple-choice question and wait for their next reply. " +
		"Use this when progress depends on a decision, preference, or clarification. " +
		"Provide a concise question and 2-6 options. Every channel receives numbered plain text; " +
		"the user answers with the option number (free text is also accepted). " +
		"Do not use this tool for approval of destructive actions; those require the host's approval flow."
}

func (t *QuestionTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"question": map[string]any{
				"type":        "string",
				"description": "Clear question for the user.",
			},
			"options": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"minItems":    questionMinOptions,
				"maxItems":    questionMaxOptions,
				"description": "2-6 answer options. The user replies with the option number.",
			},
		},
		"required": []string{"question", "options"},
	}
}

func (t *QuestionTool) SetAskCallback(ask func(context.Context, QuestionRequest) error) {
	t.ask = ask
}

func (t *QuestionTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	if t.ask == nil {
		return ErrorResult("question delivery is not configured")
	}

	sessionKey := strings.TrimSpace(ToolSessionKey(ctx))
	channel := strings.TrimSpace(ToolChannel(ctx))
	chatID := strings.TrimSpace(ToolChatID(ctx))
	if sessionKey == "" || channel == "" || chatID == "" {
		return ErrorResult("question is unavailable without an active session, channel, and chat")
	}

	question := strings.TrimSpace(stringArg(args, "question"))
	if question == "" {
		return ErrorResult("question is required")
	}
	options, err := questionOptions(args)
	if err != nil {
		return ErrorResult(err.Error())
	}

	req := QuestionRequest{
		SessionKey: sessionKey,
		Channel:    channel,
		ChatID:     chatID,
		Question:   question,
		Options:    options,
	}
	if err := t.ask(ctx, req); err != nil {
		return ErrorResult(err.Error()).WithError(err)
	}

	text := renderQuestion(req)
	return &ToolResult{
		ForLLM:          text,
		ForUser:         text,
		ResponseHandled: true,
	}
}

func questionOptions(args map[string]any) ([]string, error) {
	raw, ok := args["options"].([]any)
	if !ok {
		if values, ok := args["options"].([]string); ok {
			raw = make([]any, len(values))
			for i, value := range values {
				raw[i] = value
			}
		} else {
			return nil, fmt.Errorf("options must be an array of strings")
		}
	}
	if len(raw) < questionMinOptions || len(raw) > questionMaxOptions {
		return nil, fmt.Errorf("options must contain %d-%d items", questionMinOptions, questionMaxOptions)
	}

	options := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for i, item := range raw {
		value, ok := item.(string)
		if !ok || strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("options[%d] must be a non-empty string", i)
		}
		value = strings.TrimSpace(value)
		if _, exists := seen[value]; exists {
			return nil, fmt.Errorf("options[%d] duplicates another option", i)
		}
		seen[value] = struct{}{}
		options = append(options, value)
	}
	return options, nil
}

func renderQuestion(req QuestionRequest) string {
	var b strings.Builder
	b.WriteString(req.Question)
	b.WriteString("\n\n")
	for i, option := range req.Options {
		fmt.Fprintf(&b, "%d. %s\n", i+1, option)
	}
	b.WriteString("\n请回复编号 / Reply with the option number.")
	return b.String()
}
