package integrationtools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/fileutil"
	"github.com/sipeed/picoclaw/pkg/resourcelock"
)

const (
	todoMaxItems    = 100
	todoMaxSessions = 200
	todoLockTimeout = 5 * time.Second
)

type TodoItem struct {
	Content   string `json:"content"`
	Status    string `json:"status"`
	Priority  string `json:"priority"`
	UpdatedAt int64  `json:"updated_at"`
}

type todoStoreData struct {
	Sessions map[string][]TodoItem `json:"sessions"`
}

type TodoTool struct {
	mu        sync.Mutex
	storePath string
	sessions  map[string][]TodoItem
	now       func() time.Time
}

func NewTodoTool() *TodoTool {
	return &TodoTool{
		sessions: make(map[string][]TodoItem),
		now:      time.Now,
	}
}

func NewTodoToolWithStorePath(storePath string) *TodoTool {
	t := &TodoTool{
		storePath: strings.TrimSpace(storePath),
		sessions:  make(map[string][]TodoItem),
		now:       time.Now,
	}
	if t.storePath != "" {
		_ = t.loadLocked()
	}
	return t
}

func (t *TodoTool) currentTime() time.Time {
	if t.now != nil {
		return t.now()
	}
	return time.Now()
}

func (t *TodoTool) lockStore(ctx context.Context) (*resourcelock.Handle, error) {
	if t.storePath == "" {
		return nil, nil
	}
	lockDir := filepath.Join(filepath.Dir(t.storePath), ".locks")
	handle, err := resourcelock.Acquire(
		ctx,
		lockDir,
		todoLockTimeout,
		resourcelock.PathSpec(t.storePath, resourcelock.Exclusive),
	)
	if err != nil {
		return nil, fmt.Errorf("lock todo store: %w", err)
	}
	return handle, nil
}

func (t *TodoTool) loadLocked() error {
	if t.storePath == "" {
		return nil
	}
	data, err := os.ReadFile(t.storePath)
	if err != nil {
		if os.IsNotExist(err) {
			t.sessions = make(map[string][]TodoItem)
			return nil
		}
		return fmt.Errorf("read todo store: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		t.sessions = make(map[string][]TodoItem)
		return nil
	}
	var store todoStoreData
	if err := json.Unmarshal(data, &store); err != nil {
		return fmt.Errorf("decode todo store: %w", err)
	}
	if store.Sessions == nil {
		store.Sessions = make(map[string][]TodoItem)
	}
	t.sessions = store.Sessions
	return nil
}

func (t *TodoTool) saveLocked() error {
	if t.storePath == "" {
		return nil
	}
	store := todoStoreData{
		Sessions: t.sessions,
	}
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return fmt.Errorf("encode todo store: %w", err)
	}
	if err := fileutil.WriteFileAtomic(t.storePath, data, 0o600); err != nil {
		return fmt.Errorf("write todo store: %w", err)
	}
	return nil
}

func sessionLastUpdated(items []TodoItem) int64 {
	var maxTS int64
	for _, item := range items {
		if item.UpdatedAt > maxTS {
			maxTS = item.UpdatedAt
		}
	}
	return maxTS
}

func evictOldestSessionsLocked(sessions map[string][]TodoItem, maxSessions int) {
	if maxSessions <= 0 || len(sessions) <= maxSessions {
		return
	}
	type entry struct {
		key       string
		updatedAt int64
	}
	entries := make([]entry, 0, len(sessions))
	for k, items := range sessions {
		entries = append(entries, entry{
			key:       k,
			updatedAt: sessionLastUpdated(items),
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].updatedAt != entries[j].updatedAt {
			return entries[i].updatedAt < entries[j].updatedAt
		}
		return entries[i].key < entries[j].key
	})
	toRemove := len(sessions) - maxSessions
	for i := range toRemove {
		delete(sessions, entries[i].key)
	}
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

	nowMS := t.currentTime().UnixMilli()
	for i := range items {
		items[i].UpdatedAt = nowMS
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if t.storePath != "" {
		lock, err := t.lockStore(ctx)
		if err != nil {
			return ErrorResult(fmt.Sprintf("failed to lock todo store: %v", err))
		}
		defer lock.Release()
		if err := t.loadLocked(); err != nil {
			return ErrorResult(fmt.Sprintf("failed to load todo store: %v", err))
		}
	}

	if len(items) == 0 {
		delete(t.sessions, sessionKey)
	} else {
		t.sessions[sessionKey] = append([]TodoItem(nil), items...)
		evictOldestSessionsLocked(t.sessions, todoMaxSessions)
	}

	if t.storePath != "" {
		if err := t.saveLocked(); err != nil {
			return ErrorResult(fmt.Sprintf("failed to save todo store: %v", err))
		}
	}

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
