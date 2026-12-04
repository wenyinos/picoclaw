package fstools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newDownloadTestTool(t *testing.T, workspace string, maxSize int, restrict bool) *DownloadFileTool {
	t.Helper()
	tool, err := NewDownloadFileTool(workspace, restrict, maxSize, "")
	if err != nil {
		t.Fatalf("NewDownloadFileTool: %v", err)
	}
	tool.allowPrivate = true
	return tool
}

func TestDownloadFileSavesToWorkspace(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="server.txt"`)
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("hello download"))
	}))
	defer server.Close()

	tool := newDownloadTestTool(t, workspace, 1024, false)
	tool.client = server.Client()

	result := tool.Execute(context.Background(), map[string]any{"url": server.URL + "/file.txt"})
	if result.IsError {
		t.Fatalf("Execute() error = %v", result.Err)
	}
	path := filepath.Join(workspace, "downloads", "server.txt")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != "hello download" {
		t.Fatalf("content = %q", data)
	}
	if !strings.Contains(result.ForLLM, "downloads/server.txt") {
		t.Fatalf("result = %q", result.ForLLM)
	}
}

func TestDownloadFileOverwriteAndSizeLimit(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", 64)))
	}))
	defer server.Close()

	tool := newDownloadTestTool(t, workspace, 1024, false)
	tool.client = server.Client()
	args := map[string]any{"url": server.URL + "/file.bin", "path": "data/file.bin"}

	result := tool.Execute(context.Background(), args)
	if result.IsError {
		t.Fatalf("first Execute() error = %v", result.Err)
	}
	result = tool.Execute(context.Background(), args)
	if !result.IsError || !strings.Contains(result.ForLLM, "already exists") {
		t.Fatalf("second Execute() = %#v, want exists error", result)
	}
	args["overwrite"] = true
	result = tool.Execute(context.Background(), args)
	if result.IsError {
		t.Fatalf("overwrite Execute() error = %v", result.Err)
	}

	small := newDownloadTestTool(t, workspace, 8, false)
	small.client = server.Client()
	result = small.Execute(context.Background(), map[string]any{
		"url":  server.URL + "/other.bin",
		"path": "data/other.bin",
	})
	if !result.IsError || !strings.Contains(result.ForLLM, "exceeds") {
		t.Fatalf("size limit result = %#v", result)
	}
}

func TestDownloadFileRejectsEscapingPath(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("data"))
	}))
	defer server.Close()

	tool := newDownloadTestTool(t, workspace, 1024, true)
	tool.client = server.Client()
	result := tool.Execute(context.Background(), map[string]any{
		"url":  server.URL + "/file.bin",
		"path": "../escape.bin",
	})
	if !result.IsError {
		t.Fatalf("expected escaping path error, got %q", result.ForLLM)
	}
}
