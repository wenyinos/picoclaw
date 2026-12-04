package tools

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
)

func newExecPolicyTestTool(t *testing.T, workspace string, configure func(*config.Config)) *ExecTool {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.Tools.Exec.Isolation = "off"
	if configure != nil {
		configure(cfg)
	}
	tool, err := NewExecToolWithConfig(workspace, true, cfg)
	if err != nil {
		t.Fatalf("NewExecToolWithConfig() error = %v", err)
	}
	return tool
}

func TestExecPolicy_PrivateAllowedGroupAndPublicDenied(t *testing.T) {
	workspace := t.TempDir()
	tool := newExecPolicyTestTool(t, workspace, nil)

	privateCtx := WithToolContext(context.Background(), "pico", "session-1")
	privateCtx = WithToolChatKind(privateCtx, "private")
	if result := tool.Execute(privateCtx, map[string]any{"action": "run", "command": "printf private-ok"}); result.IsError {
		t.Fatalf("private exec rejected: %s", result.ForLLM)
	}

	for _, tc := range []struct {
		name string
		ctx  context.Context
	}{
		{name: "group", ctx: WithToolChatKind(WithToolContext(context.Background(), "qq", "group-1"), "group")},
		{name: "public", ctx: WithToolChatKind(WithToolContext(context.Background(), "discord", "channel-1"), "public")},
		{name: "missing external kind", ctx: WithToolContext(context.Background(), "telegram", "chat-1")},
	} {
		if result := tool.Execute(tc.ctx, map[string]any{"action": "run", "command": "printf should-not-run"}); !result.IsError {
			t.Fatalf("%s exec was not rejected", tc.name)
		}
	}
}

func TestExecPolicy_RejectsGroupInConfig(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Tools.Exec.AllowedChatKinds = config.FlexibleStringSlice{"group"}
	if _, err := NewExecToolWithConfig(t.TempDir(), true, cfg); err == nil {
		t.Fatal("group allowed_chat_kinds was accepted")
	}
}

func TestExecPolicy_DirectSQLiteInsideWorkspace(t *testing.T) {
	workspace := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workspace, "memory"), 0o755); err != nil {
		t.Fatal(err)
	}
	tool := newExecPolicyTestTool(t, workspace, nil)
	ctx := WithToolChatKind(WithToolContext(context.Background(), "pico", "session-1"), "private")

	result := tool.Execute(ctx, map[string]any{
		"action":  "run",
		"command": `sqlite3 memory/memory.db "CREATE TABLE t(x INTEGER);"`,
	})
	if result.IsError {
		t.Fatalf("direct sqlite exec rejected: %s", result.ForLLM)
	}
	if _, err := os.Stat(filepath.Join(workspace, "memory", "memory.db")); err != nil {
		t.Fatalf("memory.db was not created: %v", err)
	}
}

func TestExecPolicy_OutsideSQLiteBlockedUnlessMaintenancePath(t *testing.T) {
	workspace := t.TempDir()
	outside := t.TempDir()
	target := filepath.Join(outside, "memory.db")
	tool := newExecPolicyTestTool(t, workspace, nil)
	ctx := WithToolChatKind(WithToolContext(context.Background(), "pico", "session-1"), "private")
	command := `sqlite3 "` + target + `" "CREATE TABLE t(x INTEGER);"`

	if result := tool.Execute(ctx, map[string]any{"action": "run", "command": command}); !result.IsError {
		t.Fatal("sqlite outside workspace was allowed")
	}

	tool = newExecPolicyTestTool(t, workspace, func(cfg *config.Config) {
		cfg.Tools.Exec.MaintenancePaths = []string{outside}
	})
	if result := tool.Execute(ctx, map[string]any{"action": "run", "command": command}); result.IsError {
		t.Fatalf("sqlite in maintenance path rejected: %s", result.ForLLM)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("maintenance memory.db was not created: %v", err)
	}
}

func TestExecPolicy_SymlinkNewFileBlocked(t *testing.T) {
	workspace := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(workspace, "link")); err != nil {
		t.Fatal(err)
	}
	tool := newExecPolicyTestTool(t, workspace, nil)
	ctx := WithToolChatKind(WithToolContext(context.Background(), "pico", "session-1"), "private")
	result := tool.Execute(ctx, map[string]any{
		"action":  "run",
		"command": `printf x > link/new.txt`,
	})
	if !result.IsError {
		t.Fatal("symlinked directory escape was allowed")
	}
	if _, err := os.Stat(filepath.Join(outside, "new.txt")); err == nil {
		t.Fatal("outside file was created")
	}
}

func TestExecPolicy_ApprovedCWDMatchesExecution(t *testing.T) {
	workspace := t.TempDir()
	tool := newExecPolicyTestTool(t, workspace, nil)
	base := WithToolChatKind(WithToolContext(context.Background(), "pico", "session-1"), "private")

	approved := WithApprovedCWD(base, workspace)
	if result := tool.Execute(approved, map[string]any{"action": "run", "command": "printf ok"}); result.IsError {
		t.Fatalf("approved cwd was rejected: %s", result.ForLLM)
	}

	changed := WithApprovedCWD(base, filepath.Join(workspace, "other"))
	if result := tool.Execute(changed, map[string]any{"action": "run", "command": "printf ok"}); !result.IsError {
		t.Fatal("changed cwd after approval was allowed")
	}
}
