package integrationtools

import (
	"context"
	"strings"
	"testing"
)

func TestQuestionToolSendsNumberedText(t *testing.T) {
	t.Parallel()
	var got QuestionRequest
	tool := NewQuestionTool()
	tool.SetAskCallback(func(_ context.Context, req QuestionRequest) error {
		got = req
		return nil
	})

	ctx := WithToolSessionContext(
		WithToolContext(context.Background(), "telegram", "chat-1"),
		"agent-1",
		"session-1",
		nil,
	)
	result := tool.Execute(ctx, map[string]any{
		"question": "Which style?",
		"options":  []any{"温暖", "简洁", "活泼"},
	})
	if result.IsError {
		t.Fatalf("Execute() error = %v", result.Err)
	}
	if !result.ResponseHandled {
		t.Fatal("expected ResponseHandled")
	}
	if got.SessionKey != "session-1" || got.Channel != "telegram" || got.ChatID != "chat-1" {
		t.Fatalf("request = %#v", got)
	}
	if len(got.Options) != 3 {
		t.Fatalf("options = %#v", got.Options)
	}
	for _, want := range []string{"1. 温暖", "2. 简洁", "3. 活泼", "请回复编号"} {
		if !strings.Contains(result.ForUser, want) {
			t.Fatalf("question text missing %q: %q", want, result.ForUser)
		}
	}
}

func TestQuestionToolRejectsInvalidOptions(t *testing.T) {
	t.Parallel()
	tool := NewQuestionTool()
	tool.SetAskCallback(func(context.Context, QuestionRequest) error { return nil })
	ctx := WithToolSessionContext(
		WithToolContext(context.Background(), "pico", "chat-1"),
		"agent-1",
		"session-1",
		nil,
	)

	result := tool.Execute(ctx, map[string]any{
		"question": "Pick",
		"options":  []any{"only one"},
	})
	if !result.IsError || !strings.Contains(result.ForLLM, "2-6") {
		t.Fatalf("result = %#v, want option count error", result)
	}
}

func TestQuestionToolRequiresDeliveryCallback(t *testing.T) {
	t.Parallel()
	tool := NewQuestionTool()
	result := tool.Execute(context.Background(), map[string]any{
		"question": "Pick",
		"options":  []any{"a", "b"},
	})
	if !result.IsError || !strings.Contains(result.ForLLM, "not configured") {
		t.Fatalf("result = %#v", result)
	}
}
