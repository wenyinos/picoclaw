package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
)

func newProgramTestTool(t *testing.T) *RunProgramTool {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.Tools.RunProgram.Enabled = true
	cfg.Tools.RunProgram.Isolation = "off"
	cfg.Tools.RunProgram.AllowedPrograms = map[string][]string{
		"echo": {"*"},
		"git":  {"status"},
	}
	tool, err := NewRunProgramTool(t.TempDir(), true, cfg)
	if err != nil {
		t.Fatalf("NewRunProgramTool() error = %v", err)
	}
	return tool
}

func TestRunProgram_PassesArgsWithoutShell(t *testing.T) {
	tool := newProgramTestTool(t)
	ctx := WithToolChatKind(WithToolContext(context.Background(), "pico", "session-1"), "private")
	result := tool.Execute(ctx, map[string]any{
		"program": "echo",
		"args":    []any{"hello", "|", "rm -rf /"},
	})
	if result.IsError {
		t.Fatalf("run_program rejected: %s", result.ForLLM)
	}
	if !strings.Contains(result.ForLLM, "hello | rm -rf /") {
		t.Fatalf("unexpected output: %q", result.ForLLM)
	}
}

func TestRunProgram_GroupDeniedAndUnknownProgramDenied(t *testing.T) {
	tool := newProgramTestTool(t)
	groupCtx := WithToolChatKind(WithToolContext(context.Background(), "qq", "group-1"), "group")
	if result := tool.Execute(groupCtx, map[string]any{"program": "echo", "args": []any{"no"}}); !result.IsError {
		t.Fatal("group run_program was allowed")
	}
	privateCtx := WithToolChatKind(WithToolContext(context.Background(), "pico", "session-1"), "private")
	if result := tool.Execute(privateCtx, map[string]any{"program": "sh", "args": []any{"-c", "id"}}); !result.IsError {
		t.Fatal("non-allowlisted program was allowed")
	}
	if result := tool.Execute(privateCtx, map[string]any{"program": "git", "args": []any{"push"}}); !result.IsError {
		t.Fatal("non-allowlisted subcommand was allowed")
	}
}

func TestRunProgram_CwdEscapeDenied(t *testing.T) {
	tool := newProgramTestTool(t)
	ctx := WithToolChatKind(WithToolContext(context.Background(), "pico", "session-1"), "private")
	if result := tool.Execute(ctx, map[string]any{
		"program": "echo",
		"args":    []any{"x"},
		"cwd":     "/tmp",
	}); !result.IsError {
		t.Fatal("cwd outside workspace was allowed")
	}
}

func TestRunProgram_RejectsWorkspaceBinaryHijackAndUnlistedPath(t *testing.T) {
	ws := t.TempDir()
	fakeGit := filepath.Join(ws, "git")
	if err := os.WriteFile(fakeGit, []byte("#!/bin/sh\necho HIJACKED\n"), 0o755); err != nil {
		t.Fatalf("write fake git: %v", err)
	}

	cfg := config.DefaultConfig()
	cfg.Tools.RunProgram.Enabled = true
	cfg.Tools.RunProgram.Isolation = "off"
	cfg.Tools.RunProgram.AllowedPrograms = map[string][]string{
		"git": {"status"},
	}
	tool, err := NewRunProgramTool(ws, true, cfg)
	if err != nil {
		t.Fatalf("NewRunProgramTool() error = %v", err)
	}

	ctx := WithToolChatKind(WithToolContext(context.Background(), "pico", "session-1"), "private")

	// Path form must not fall back to filepath.Base("git").
	for _, prog := range []string{"./git", fakeGit} {
		result := tool.Execute(ctx, map[string]any{
			"program": prog,
			"args":    []any{"status"},
		})
		if !result.IsError || !strings.Contains(result.ForLLM, "not allowlisted") {
			t.Fatalf("program %q result = %+v, want not allowlisted", prog, result)
		}
	}

	// Bare "git" resolved from PATH inside workspace must be rejected.
	t.Setenv("PATH", ws+string(os.PathListSeparator)+os.Getenv("PATH"))
	result := tool.Execute(ctx, map[string]any{
		"program": "git",
		"args":    []any{"status"},
	})
	if !result.IsError || !strings.Contains(result.ForLLM, "inside workspace") {
		t.Fatalf("workspace git hijack result = %+v, want inside workspace rejection", result)
	}
}
