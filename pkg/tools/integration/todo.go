package integrationtools

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

const (
	todoMaxItems = 50
)

type TodoItem struct {
	Content  string
	Status   string
	Priority string
}

type TodoTool struct {
	mu       sync.Mutex
	sessions map[string][]TodoItem
}

func NewTodoTool() *TodoTool {
	return &TodoTool{sessions: make(map[string][]TodoItem)}
}

func (t *TodoTool) Name() string { return "todo" }

func (t *TodoTool) Description() string {
	return "Create or replace the current session's structured task list. " +
		"Use it for multi-step work (3+ distinct steps) to track pending, in_progress, completed, and cancelled items. " +
		"At most one item may be in_progress. The list is session-scoped, visible to the model, and is not long-term memory."
}

func (t *TodoTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"todos": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"content": map[string]any{
							"type":        "string",
							"description": "Specific, actionable task description.",
						},
						"status": map[string]any{
							"type":        "string",
							"enum":        []string{"pending", "in_progress", "completed", "cancelled"},
							"description": "Task status. Defaults to pending.",
						},
						"priority": map[string]any{
							"type":        "string",
							"enum":        []string{"high", "medium", "low"},
							"description": "Task priority. Defaults to medium.",
						},
					},
					"required":             []string{"content"},
					"additionalProperties": false,
				},
				"description": "Complete replacement list for the current session. Use an empty array to clear it.",
			},
		},
		"required": []string{"todos"},
	}
}

func (t *TodoTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	sessionKey := strings.TrimSpace(ToolSessionKey(ctx))
	if sessionKey == "" {
		return ErrorResult("todo requires an active session")
	}
	raw, ok := args["todos"].([]any)
	if !ok {
		if items, ok := args["todos"].([]map[string]any); ok {
			raw = make([]any, len(items))
			for i, item := range items {
				raw[i] = item
			}
		} else {
			return ErrorResult("todos must be an array")
		}
	}
	if len(raw) > todoMaxItems {
		return ErrorResult(fmt.Sprintf("todo list is limited to %d items", todoMaxItems))
	}

	items := make([]TodoItem, 0, len(raw))
	inProgress := 0
	for i, value := range raw {
		obj, ok := value.(map[string]any)
		if !ok {
			return ErrorResult(fmt.Sprintf("todos[%d] must be an object", i))
		}
		content := strings.TrimSpace(stringArg(obj, "content"))
		if content == "" {
			return ErrorResult(fmt.Sprintf("todos[%d].content is required", i))
		}
		if runes := []rune(content); len(runes) > 300 {
			content = string(runes[:300])
		}
		status := strings.ToLower(strings.TrimSpace(stringArg(obj, "status")))
		if status == "" {
			status = "pending"
		}
		switch status {
		case "pending", "in_progress", "completed", "cancelled":
		default:
			return ErrorResult(fmt.Sprintf("todos[%d].status must be pending, in_progress, completed, or cancelled", i))
		}
		if status == "in_progress" {
			inProgress++
		}
		priority := strings.ToLower(strings.TrimSpace(stringArg(obj, "priority")))
		if priority == "" {
			priority = "medium"
		}
		switch priority {
		case "high", "medium", "low":
		default:
			return ErrorResult(fmt.Sprintf("todos[%d].priority must be high, medium, or low", i))
		}
		items = append(items, TodoItem{
			Content:  content,
			Status:   status,
			Priority: priority,
		})
	}
	if inProgress > 1 {
		return ErrorResult("at most one todo item may be in_progress")
	}

	t.mu.Lock()
	if len(items) == 0 {
		delete(t.sessions, sessionKey)
	} else {
		t.sessions[sessionKey] = append([]TodoItem(nil), items...)
	}
	t.mu.Unlock()

	if len(items) == 0 {
		return NewToolResult("Todo list cleared.")
	}
	return NewToolResult(renderTodoList(items))
}

func renderTodoList(items []TodoItem) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("Todo list (%d item(s)):\n", len(items)))
	for i, item := range items {
		marker := "[ ]"
		switch item.Status {
		case "in_progress":
			marker = "[~]"
		case "completed":
			marker = "[x]"
		case "cancelled":
			marker = "[-]"
		}
		fmt.Fprintf(&b, "%s %d. %s [%s, %s]\n", marker, i+1, item.Content, item.Status, item.Priority)
	}
	return strings.TrimSpace(b.String())
}
