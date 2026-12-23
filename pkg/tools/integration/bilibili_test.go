package integrationtools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func installFakeCLI(t *testing.T, name string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatalf("write fake %s: %v", name, err)
	}
	t.Setenv("PATH", dir)
}

func TestBilibiliReadActionsAllowedInGroup(t *testing.T) {
	installFakeCLI(t, bilibiliCLIName)
	tool := NewBilibiliTool(t.TempDir())
	var gotArgs []string
	tool.run = func(_ context.Context, _ string, args []string, _ cliExecOptions) (cliCommandResult, error) {
		gotArgs = append([]string(nil), args...)
		return cliCommandResult{Stdout: `{"ok":true,"data":{"items":[1]}}`}, nil
	}
	ctx := WithToolChatKind(WithToolContext(context.Background(), "telegram", "group-1"), "group")
	res := tool.Execute(
		ctx,
		map[string]any{"action": "search", "query": "猫", "search_type": "video", "page": float64(2), "max": float64(5)},
	)
	if res.IsError {
		t.Fatalf("group read rejected: %s", res.ForLLM)
	}
	want := []string{"search", "猫", "--type", "video", "--page", "2", "--max", "5", "--json"}
	if strings.Join(gotArgs, "|") != strings.Join(want, "|") {
		t.Fatalf("args = %v, want %v", gotArgs, want)
	}
}

func TestBilibiliWriteActionsRejectedInGroup(t *testing.T) {
	tool := NewBilibiliTool(t.TempDir())
	called := false
	tool.run = func(context.Context, string, []string, cliExecOptions) (cliCommandResult, error) {
		called = true
		return cliCommandResult{}, nil
	}
	ctx := WithToolChatKind(WithToolContext(context.Background(), "telegram", "group-1"), "group")
	for _, args := range []map[string]any{
		{"action": "login", "method": "cookies", "cookies": "SESSDATA=x"},
		{"action": "like", "id": "BV1"},
		{"action": "logout"},
		{"action": "audio", "id": "BV1"},
	} {
		res := tool.Execute(ctx, args)
		if !res.IsError || !strings.Contains(res.ForLLM, "private-chat only") {
			t.Fatalf("group write %v result = %+v", args, res)
		}
	}
	if called {
		t.Fatal("CLI must not be called for group writes")
	}
}

func TestBilibiliPrivateWriteAndConfirm(t *testing.T) {
	installFakeCLI(t, bilibiliCLIName)
	tool := NewBilibiliTool(t.TempDir())
	var gotArgs []string
	tool.run = func(_ context.Context, _ string, args []string, _ cliExecOptions) (cliCommandResult, error) {
		gotArgs = append([]string(nil), args...)
		return cliCommandResult{Stdout: `{"ok":true,"data":{"done":true}}`}, nil
	}
	ctx := WithToolChatKind(WithToolContext(context.Background(), "telegram", "u1"), "private")
	if res := tool.Execute(ctx, map[string]any{"action": "unfollow", "uid": "123"}); !res.IsError {
		t.Fatalf("unfollow without confirm must fail: %+v", res)
	}
	if res := tool.Execute(ctx, map[string]any{"action": "unfollow", "uid": "123", "confirm": true}); res.IsError {
		t.Fatalf("unfollow with confirm failed: %s", res.ForLLM)
	}
	if strings.Join(gotArgs, " ") != "unfollow 123 --yes --json" {
		t.Fatalf("args = %v", gotArgs)
	}
	if res := tool.Execute(ctx, map[string]any{"action": "dynamic-post", "text": "-bad"}); !res.IsError {
		t.Fatal("flag-like text must be rejected")
	}
}

func TestBilibiliAudioOutputStaysInWorkspace(t *testing.T) {
	installFakeCLI(t, bilibiliCLIName)
	workspace := t.TempDir()
	tool := NewBilibiliTool(workspace)
	var gotArgs []string
	tool.run = func(_ context.Context, _ string, args []string, _ cliExecOptions) (cliCommandResult, error) {
		gotArgs = append([]string(nil), args...)
		return cliCommandResult{Stdout: "done"}, nil
	}
	ctx := WithToolChatKind(WithToolContext(context.Background(), "telegram", "u1"), "private")
	res := tool.Execute(ctx, map[string]any{"action": "audio", "id": "BV1", "segment": float64(30)})
	if res.IsError {
		t.Fatalf("audio failed: %s", res.ForLLM)
	}
	var outDir string
	for i := range gotArgs {
		if gotArgs[i] == "-o" && i+1 < len(gotArgs) {
			outDir = gotArgs[i+1]
		}
	}
	if !strings.HasPrefix(outDir, workspace) || !strings.HasPrefix(outDir, filepath.Join(workspace, "media")) {
		t.Fatalf("audio output dir = %q, want under workspace media", outDir)
	}
	if info, err := os.Stat(outDir); err != nil || !info.IsDir() {
		t.Fatalf("audio output dir not created: %v", err)
	}
}

func TestBilibiliCookieLoginWritesAndVerifiesCredential(t *testing.T) {
	installFakeCLI(t, bilibiliCLIName)
	home := t.TempDir()
	t.Setenv("HOME", home)
	tool := NewBilibiliTool(t.TempDir())
	var calls [][]string
	tool.run = func(_ context.Context, _ string, args []string, _ cliExecOptions) (cliCommandResult, error) {
		calls = append(calls, append([]string(nil), args...))
		return cliCommandResult{Stdout: `{"ok":true,"data":{"user":{"name":"alice"}}}`}, nil
	}
	ctx := WithToolChatKind(WithToolContext(context.Background(), "telegram", "u1"), "private")
	res := tool.Execute(ctx, map[string]any{
		"action": "login", "method": "cookies",
		"cookies": "SESSDATA=abc; bili_jct=def; DedeUserID=100",
	})
	if res.IsError {
		t.Fatalf("cookie login failed: %s", res.ForLLM)
	}
	if len(calls) != 1 || strings.Join(calls[0], " ") != "status --json" {
		t.Fatalf("calls = %v, want status --json", calls)
	}
	credPath := filepath.Join(home, ".bilibili-cli", "credential.json")
	data, err := os.ReadFile(credPath)
	if err != nil {
		t.Fatalf("read credential: %v", err)
	}
	if !strings.Contains(string(data), `"sessdata": "abc"`) || !strings.Contains(string(data), `"bili_jct": "def"`) {
		t.Fatalf("credential = %s", data)
	}
	info, err := os.Stat(credPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("credential mode = %v, err=%v", info.Mode().Perm(), err)
	}
	if strings.Contains(res.ForLLM, "abc") || strings.Contains(res.ForLLM, "def") {
		t.Fatal("cookie leaked in result")
	}
}

func TestBilibiliCookieLoginRestoresOnValidationFailure(t *testing.T) {
	installFakeCLI(t, bilibiliCLIName)
	home := t.TempDir()
	t.Setenv("HOME", home)
	tool := NewBilibiliTool(t.TempDir())
	tool.run = func(_ context.Context, _ string, _ []string, _ cliExecOptions) (cliCommandResult, error) {
		return cliCommandResult{Stdout: `{"ok":false,"error":{"code":"not_authenticated","message":"未登录"}}`}, nil
	}
	credPath := filepath.Join(home, ".bilibili-cli", "credential.json")
	if err := writePrivateJSON(credPath, map[string]any{"sessdata": "old"}); err != nil {
		t.Fatal(err)
	}
	ctx := WithToolChatKind(WithToolContext(context.Background(), "telegram", "u1"), "private")
	res := tool.Execute(ctx, map[string]any{"action": "login", "method": "cookies", "cookies": "SESSDATA=new"})
	if !res.IsError {
		t.Fatalf("validation failure must error: %+v", res)
	}
	data, _ := os.ReadFile(credPath)
	if !strings.Contains(string(data), "old") {
		t.Fatalf("old credential not restored: %s", data)
	}
}
