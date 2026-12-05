package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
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

func TestExecPolicy_WorkspaceDeleteAllowedAndMemoryProtected(t *testing.T) {
	workspace := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workspace, "memory"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "memory", "memory.db"), []byte("db"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workspace, "build"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(workspace, "memory"), filepath.Join(workspace, "build", "link")); err != nil {
		t.Fatal(err)
	}
	tool := newExecPolicyTestTool(t, workspace, nil)

	for _, command := range []string{
		"rm -rf build",
		"rm -f build/out.bin",
		"chmod 755 build/run.sh",
		`sqlite3 memory/memory.db "DELETE FROM memories WHERE id = 1"`,
		`sqlite3 memory/memory.db "UPDATE memories SET content = 'rm -rf memory' WHERE id = 1"`,
		"rm -rf memory.bak",
		"cp memory/memory.db build/memory.db.bak",
		"git commit -m 'rm -rf memory'",
	} {
		if guard := tool.guardCommand(command, workspace); guard != "" {
			t.Errorf("workspace command %q was blocked: %s", command, guard)
		}
	}

	blocked := []struct {
		command string
		want    string
	}{
		{"rm -rf memory", "protected"},
		{"rm -rf memory/memory.db", "protected"},
		{"rm -rf ./memory/*", "protected"},
		{"rm -rf memory*", "protected"},
		{"rm -rf build/link/*", "protected"},
		{"rm -rf *", "protected"},
		{"rm -rf ./*", "protected"},
		{"rm -rf .", "protected"},
		{"rm -rf ..", "blocked"},
		{"mv memory/memory.db /tmp/out.db", "protected"},
		{"mv build/memory.db memory/memory.db", "protected"},
		{"cp build/empty memory/memory.db", "protected"},
		{"sed -i 's/x/y/' memory/memory.db", "protected"},
		{"ln -sf /tmp/other.db memory/memory.db", "protected"},
		{"truncate -s 0 memory/memory.db", "protected"},
		{"echo x > memory/memory.db", "protected"},
		{"find memory -delete", "protected"},
		{"find . -name '*.db' -delete", "protected"},
		{"rsync -a --delete empty/ memory/", "protected"},
		{"rsync -a build/ memory/", "protected"},
		{"sh -c 'rm -rf memory'", "protected"},
		{"bash -lc 'rm -rf memory'", "protected"},
		{"env -u FOO rm -rf memory", "protected"},
		{"nice -n 10 rm -rf memory", "protected"},
		{"command rm -rf memory", "protected"},
		{"python3 -c \"import shutil; shutil.rmtree('memory')\"", "protected"},
		{"cd memory && rm -rf *", "protected"},
		{"rm -rf ../outside", "path traversal"},
		{"rm -rf /tmp/outside", "path outside working dir"},
		{"rm -rf ~", "path outside working dir"},
		{"rm -rf $HOME", "path outside working dir"},
		{"cd /tmp && ls", "workspace"},
		{"cd ~ && ls", "workspace"},
		{"cd && ls", "workspace"},
		{"cd - && ls", "workspace"},
		{"popd", "workspace"},
		{"git -C /tmp status", "workspace"},
	}
	for _, tc := range blocked {
		guard := tool.guardCommand(tc.command, workspace)
		if guard == "" {
			t.Errorf("command %q was not blocked", tc.command)
			continue
		}
		if !strings.Contains(guard, tc.want) {
			t.Errorf("command %q blocked with %q, want substring %q", tc.command, guard, tc.want)
		}
	}

	unrestricted, err := NewExecTool(workspace, false)
	if err != nil {
		t.Fatalf("NewExecTool() error = %v", err)
	}
	if guard := unrestricted.guardCommand("rm -rf memory", workspace); !strings.Contains(guard, "protected") {
		t.Fatalf("memory protection must apply even without workspace restriction, got %q", guard)
	}
}

func TestExecPolicy_WorkspaceRmExecutesButMemoryDoesNot(t *testing.T) {
	workspace := t.TempDir()
	buildDir := filepath.Join(workspace, "build")
	if err := os.MkdirAll(filepath.Join(buildDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	memoryDir := filepath.Join(workspace, "memory")
	if err := os.MkdirAll(memoryDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(memoryDir, "memory.db")
	if err := os.WriteFile(dbPath, []byte("db"), 0o600); err != nil {
		t.Fatal(err)
	}

	tool := newExecPolicyTestTool(t, workspace, nil)
	ctx := WithToolChatKind(WithToolContext(context.Background(), "pico", "session-1"), "private")

	if result := tool.Execute(ctx, map[string]any{"action": "run", "command": "rm -rf build"}); result.IsError {
		t.Fatalf("workspace rm was blocked: %s", result.ForLLM)
	}
	if _, err := os.Stat(buildDir); !os.IsNotExist(err) {
		t.Fatalf("build directory was not removed: %v", err)
	}

	if result := tool.Execute(ctx, map[string]any{"action": "run", "command": "rm -rf memory"}); !result.IsError {
		t.Fatal("memory deletion was allowed")
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("memory.db was removed: %v", err)
	}
}
