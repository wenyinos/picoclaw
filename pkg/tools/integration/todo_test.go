package integrationtools

import (
	"context"
	"strings"
	"testing"
)

func TestTodoToolStoresSessionList(t *testing.T) {
	t.Parallel()
	tool := NewTodoTool()
	ctx := WithToolSessionContext(
		WithToolContext(context.Background(), "pico", "chat-1"),
		"agent-1",
		"session-1",
		nil,
	)
	result := tool.Execute(ctx, map[string]any{
		"todos": []any{
			map[string]any{"content": "inspect files", "status": "completed", "priority": "high"},
			map[string]any{"content": "write patch", "status": "in_progress", "priority": "high"},
			map[string]any{"content": "run tests", "status": "pending", "priority": "medium"},
		},
	})
	if result.IsError {
		t.Fatalf("Execute() error = %v", result.Err)
	}
	for _, want := range []string{"[x] 1. inspect files", "[~] 2. write patch", "[ ] 3. run tests"} {
		if !strings.Contains(result.ForLLM, want) {
			t.Fatalf("todo output missing %q: %q", want, result.ForLLM)
		}
	}
}

func TestTodoToolRejectsMultipleInProgress(t *testing.T) {
	t.Parallel()
	tool := NewTodoTool()
	ctx := WithToolSessionContext(
		WithToolContext(context.Background(), "pico", "chat-1"),
		"agent-1",
		"session-1",
		nil,
	)
	result := tool.Execute(ctx, map[string]any{
		"todos": []any{
			map[string]any{"content": "one", "status": "in_progress"},
			map[string]any{"content": "two", "status": "in_progress"},
		},
	})
	if !result.IsError || !strings.Contains(result.ForLLM, "at most one") {
		t.Fatalf("result = %#v, want in_progress error", result)
	}
}

func TestTodoToolRequiresSession(t *testing.T) {
	t.Parallel()
	tool := NewTodoTool()
	result := tool.Execute(context.Background(), map[string]any{
		"todos": []any{},
	})
	if !result.IsError || !strings.Contains(result.ForLLM, "session") {
		t.Fatalf("result = %#v, want session error", result)
	}
}
