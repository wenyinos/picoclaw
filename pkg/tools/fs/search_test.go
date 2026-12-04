package fstools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSearchFilesGlobAndGrep(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mustWrite := func(path, content string) {
		t.Helper()
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
	mustWrite("main.go", "package main\n\nfunc main() {}\n")
	mustWrite("src/nested/helper.go", "package nested\n\nfunc Helper() {}\n")
	mustWrite("notes.txt", "package main is mentioned here\n")

	tool := NewSearchFilesTool(dir, false)

	glob := tool.Execute(context.Background(), map[string]any{
		"mode":    "glob",
		"pattern": "**/*.go",
	})
	if glob.IsError {
		t.Fatalf("glob error = %v", glob.Err)
	}
	if !strings.Contains(glob.ForLLM, "main.go") ||
		!strings.Contains(glob.ForLLM, "src/nested/helper.go") ||
		strings.Contains(glob.ForLLM, "notes.txt") {
		t.Fatalf("glob result = %q", glob.ForLLM)
	}

	grep := tool.Execute(context.Background(), map[string]any{
		"mode":    "grep",
		"pattern": "package main",
		"include": "*.go",
	})
	if grep.IsError {
		t.Fatalf("grep error = %v", grep.Err)
	}
	if !strings.Contains(grep.ForLLM, "main.go:1:package main") ||
		strings.Contains(grep.ForLLM, "notes.txt") {
		t.Fatalf("grep result = %q", grep.ForLLM)
	}
}

func TestSearchFilesSkipsBinaryAndRespectsMaxResults(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("needle one\nneedle two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "binary.dat"), []byte("needle\x00binary"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("needle three\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := NewSearchFilesTool(dir, false)
	result := tool.Execute(context.Background(), map[string]any{
		"mode":        "grep",
		"pattern":     "needle",
		"include":     "*.txt",
		"max_results": 1,
	})
	if result.IsError {
		t.Fatalf("grep error = %v", result.Err)
	}
	if strings.Contains(result.ForLLM, "binary.dat") {
		t.Fatalf("binary file should be skipped: %q", result.ForLLM)
	}
	if !strings.Contains(result.ForLLM, "truncated") {
		t.Fatalf("expected truncation marker: %q", result.ForLLM)
	}
}

func TestSearchFilesRejectsEscapingPath(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tool := NewSearchFilesTool(dir, true)
	result := tool.Execute(context.Background(), map[string]any{
		"mode":    "glob",
		"pattern": "*",
		"path":    "..",
	})
	if !result.IsError {
		t.Fatalf("expected escaping path error, got %q", result.ForLLM)
	}
}
