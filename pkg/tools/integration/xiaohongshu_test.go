package integrationtools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func installFakeXhsCLI(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, xiaohongshuCLIName)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatalf("write fake xhs: %v", err)
	}
	t.Setenv("PATH", dir)
}

func TestXiaohongshuReadActionsAllowedInGroup(t *testing.T) {
	installFakeXhsCLI(t)
	tool := NewXiaohongshuTool(t.TempDir())
	var gotArgs []string
	tool.run = func(_ context.Context, _ string, args []string, _ cliExecOptions) (cliCommandResult, error) {
		gotArgs = append([]string(nil), args...)
		return cliCommandResult{Stdout: `{"ok":true,"data":{"notes":[]}}`}, nil
	}
	ctx := WithToolChatKind(WithToolContext(context.Background(), "telegram", "group-1"), "group")
	res := tool.Execute(ctx, map[string]any{"action": "search", "query": "美食", "sort": "popular", "page": float64(2)})
	if res.IsError {
		t.Fatalf("group read rejected: %s", res.ForLLM)
	}
	want := "search 美食 --sort popular --page 2 --json"
	if strings.Join(gotArgs, " ") != want {
		t.Fatalf("args = %v, want %s", gotArgs, want)
	}
}

func TestXiaohongshuWriteActionsRejectedInGroup(t *testing.T) {
	tool := NewXiaohongshuTool(t.TempDir())
	called := false
	tool.run = func(context.Context, string, []string, cliExecOptions) (cliCommandResult, error) {
		called = true
		return cliCommandResult{}, nil
	}
	ctx := WithToolChatKind(WithToolContext(context.Background(), "telegram", "group-1"), "group")
	for _, args := range []map[string]any{
		{"action": "login", "method": "cookies", "cookies": "a1=x"},
		{"action": "like", "id": "note-1"},
		{"action": "post", "title": "t", "body": "b", "images": []any{"a.png"}},
		{"action": "logout"},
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

func TestXiaohongshuPostValidatesWorkspaceImages(t *testing.T) {
	installFakeXhsCLI(t)
	workspace := t.TempDir()
	img := filepath.Join(workspace, "pic.png")
	if err := os.WriteFile(img, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	tool := NewXiaohongshuTool(workspace)
	var gotArgs []string
	tool.run = func(_ context.Context, _ string, args []string, _ cliExecOptions) (cliCommandResult, error) {
		gotArgs = append([]string(nil), args...)
		return cliCommandResult{Stdout: `{"ok":true,"data":{"id":"n1"}}`}, nil
	}
	ctx := WithToolChatKind(WithToolContext(context.Background(), "telegram", "u1"), "private")
	res := tool.Execute(ctx, map[string]any{
		"action": "post", "title": "标题", "body": "正文", "images": []any{"pic.png"}, "private": true,
	})
	if res.IsError {
		t.Fatalf("post failed: %s", res.ForLLM)
	}
	if !strings.Contains(strings.Join(gotArgs, " "), "--images "+img) ||
		!strings.Contains(strings.Join(gotArgs, " "), "--private") {
		t.Fatalf("args = %v", gotArgs)
	}
	res = tool.Execute(ctx, map[string]any{
		"action": "post", "title": "t", "body": "b", "images": []any{"../outside.png"},
	})
	if !res.IsError || !strings.Contains(res.ForLLM, "rejected") {
		t.Fatalf("outside image must be rejected: %+v", res)
	}
	if res := tool.Execute(ctx, map[string]any{"action": "delete", "id": "n1"}); !res.IsError {
		t.Fatal("delete without confirm must fail")
	}
}

func TestXiaohongshuCookieLoginWritesAndVerifiesCookies(t *testing.T) {
	installFakeXhsCLI(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	tool := NewXiaohongshuTool(t.TempDir())
	var calls [][]string
	tool.run = func(_ context.Context, _ string, args []string, _ cliExecOptions) (cliCommandResult, error) {
		calls = append(calls, append([]string(nil), args...))
		return cliCommandResult{Stdout: `{"ok":true,"data":{"user":{"nickname":"alice"}}}`}, nil
	}
	ctx := WithToolChatKind(WithToolContext(context.Background(), "telegram", "u1"), "private")
	res := tool.Execute(ctx, map[string]any{
		"action": "login", "method": "cookies",
		"cookies": "a1=abc; web_session=def; webId=xyz",
	})
	if res.IsError {
		t.Fatalf("cookie login failed: %s", res.ForLLM)
	}
	if len(calls) != 1 || strings.Join(calls[0], " ") != "status --json" {
		t.Fatalf("calls = %v", calls)
	}
	cookiePath := filepath.Join(home, ".xiaohongshu-cli", "cookies.json")
	data, err := os.ReadFile(cookiePath)
	if err != nil {
		t.Fatalf("read cookies: %v", err)
	}
	if !strings.Contains(string(data), `"a1": "abc"`) || !strings.Contains(string(data), `"web_session": "def"`) {
		t.Fatalf("cookies = %s", data)
	}
	info, err := os.Stat(cookiePath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("cookies mode = %v, err=%v", info.Mode().Perm(), err)
	}
	if strings.Contains(res.ForLLM, "abc") {
		t.Fatal("cookie leaked")
	}
}
