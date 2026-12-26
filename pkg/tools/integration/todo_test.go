package integrationtools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestTodoTool_PersistenceAcrossRestart(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "state", "todos.json")
	tool := NewTodoToolWithStorePath(storePath)
	fixedNow := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	tool.now = func() time.Time { return fixedNow }

	ctx := WithToolSessionContext(context.Background(), "main", "session-alpha", nil)
	res := tool.Execute(ctx, map[string]any{
		"todos": []any{
			map[string]any{
				"content":  "Write tests",
				"status":   "in_progress",
				"priority": "high",
			},
			map[string]any{
				"content": "Review diff",
			},
		},
	})
	if res.IsError {
		t.Fatalf("Execute failed: %s", res.ForLLM)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(storePath)
		if err != nil {
			t.Fatalf("Stat failed: %v", err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("store permission = %04o, want 0600", perm)
		}
	}

	reloaded := NewTodoToolWithStorePath(storePath)
	items := reloaded.sessions["session-alpha"]
	if len(items) != 2 {
		t.Fatalf("reloaded items len = %d, want 2", len(items))
	}
	if items[0].Content != "Write tests" || items[0].Status != "in_progress" || items[0].Priority != "high" {
		t.Fatalf("items[0] = %+v", items[0])
	}
	if items[0].UpdatedAt != fixedNow.UnixMilli() {
		t.Fatalf("items[0].UpdatedAt = %d, want %d", items[0].UpdatedAt, fixedNow.UnixMilli())
	}
	if items[1].Status != "pending" || items[1].Priority != "medium" {
		t.Fatalf("items[1] defaults = %+v", items[1])
	}
}

func TestTodoTool_ItemAndSessionEvictionLimits(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "state", "todos.json")
	tool := NewTodoToolWithStorePath(storePath)

	// Exceeding todoMaxItems (100) must fail.
	tooMany := make([]any, todoMaxItems+1)
	for i := range tooMany {
		tooMany[i] = map[string]any{"content": fmt.Sprintf("task %d", i)}
	}
	ctx := WithToolSessionContext(context.Background(), "main", "big-session", nil)
	if res := tool.Execute(ctx, map[string]any{"todos": tooMany}); !res.IsError {
		t.Fatalf("expected %d items to be rejected", len(tooMany))
	}

	// Exceeding todoMaxSessions (200) evicts the oldest updated session.
	base := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	for i := range todoMaxSessions + 2 {
		ts := base.Add(time.Duration(i) * time.Minute)
		tool.now = func() time.Time { return ts }
		sCtx := WithToolSessionContext(context.Background(), "main", fmt.Sprintf("sess-%03d", i), nil)
		res := tool.Execute(sCtx, map[string]any{
			"todos": []any{map[string]any{"content": "item"}},
		})
		if res.IsError {
			t.Fatalf("session %d failed: %s", i, res.ForLLM)
		}
	}

	reloaded := NewTodoToolWithStorePath(storePath)
	if len(reloaded.sessions) != todoMaxSessions {
		t.Fatalf("sessions len = %d, want %d", len(reloaded.sessions), todoMaxSessions)
	}
	if _, exists := reloaded.sessions["sess-000"]; exists {
		t.Fatal("expected sess-000 to be evicted")
	}
	if _, exists := reloaded.sessions["sess-001"]; exists {
		t.Fatal("expected sess-001 to be evicted")
	}
	if _, exists := reloaded.sessions["sess-002"]; !exists {
		t.Fatal("expected sess-002 to be retained")
	}
	lastKey := fmt.Sprintf("sess-%03d", todoMaxSessions+1)
	if _, exists := reloaded.sessions[lastKey]; !exists {
		t.Fatalf("expected %s to be retained", lastKey)
	}
}

func TestTodoTool_ClearRemovesSession(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "state", "todos.json")
	tool := NewTodoToolWithStorePath(storePath)
	ctx := WithToolSessionContext(context.Background(), "main", "temp-session", nil)

	if res := tool.Execute(ctx, map[string]any{
		"todos": []any{map[string]any{"content": "temporary"}},
	}); res.IsError {
		t.Fatalf("add failed: %s", res.ForLLM)
	}
	if res := tool.Execute(ctx, map[string]any{"todos": []any{}}); res.IsError {
		t.Fatalf("clear failed: %s", res.ForLLM)
	}

	reloaded := NewTodoToolWithStorePath(storePath)
	if _, exists := reloaded.sessions["temp-session"]; exists {
		t.Fatal("expected cleared session to be absent after reload")
	}
}
