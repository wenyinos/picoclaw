package fstools

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

type writeBackendCase struct {
	name   string
	makeFs func(t *testing.T) (fileSystem, string)
}

func writeBackendCases() []writeBackendCase {
	return []writeBackendCase{
		{
			name: "host",
			makeFs: func(t *testing.T) (fileSystem, string) {
				dir := t.TempDir()
				return &hostFs{}, filepath.Join(dir, "nested", "file.txt")
			},
		},
		{
			name: "sandbox",
			makeFs: func(t *testing.T) (fileSystem, string) {
				workspace := t.TempDir()
				return &sandboxFs{workspace: workspace}, filepath.Join(workspace, "nested", "file.txt")
			},
		},
		{
			name: "whitelist",
			makeFs: func(t *testing.T) (fileSystem, string) {
				workspace := t.TempDir()
				external := t.TempDir()
				pattern := regexp.MustCompile("^" + regexp.QuoteMeta(external) + `(?:/|$)`)
				return &whitelistFs{
					sandbox:  &sandboxFs{workspace: workspace},
					patterns: []*regexp.Regexp{pattern},
				}, filepath.Join(external, "nested", "file.txt")
			},
		},
	}
}

func TestWriteFileNoReplaceConcurrentExactlyOneSuccess(t *testing.T) {
	for _, tc := range writeBackendCases() {
		t.Run(tc.name, func(t *testing.T) {
			backend, target := tc.makeFs(t)
			tool := &WriteFileTool{fs: backend}
			const workers = 12
			var wg sync.WaitGroup
			results := make(chan *ToolResult, workers)
			for i := 0; i < workers; i++ {
				wg.Add(1)
				go func(n int) {
					defer wg.Done()
					results <- tool.Execute(context.Background(), map[string]any{
						"path":    target,
						"content": fmt.Sprintf("writer-%d", n),
					})
				}(i)
			}
			wg.Wait()
			close(results)

			successes := 0
			for res := range results {
				if !res.IsError {
					successes++
				}
			}
			if successes != 1 {
				t.Fatalf("successful writers = %d, want exactly 1", successes)
			}
			data, err := os.ReadFile(target)
			if err != nil {
				t.Fatalf("read target: %v", err)
			}
			if !strings.HasPrefix(string(data), "writer-") {
				t.Fatalf("unexpected content %q", data)
			}
			assertNoTmpFiles(t, filepath.Dir(target))
		})
	}
}

func TestWriteFileNoReplaceExistingFileUnchanged(t *testing.T) {
	for _, tc := range writeBackendCases() {
		t.Run(tc.name, func(t *testing.T) {
			backend, target := tc.makeFs(t)
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, []byte("original"), 0o644); err != nil {
				t.Fatal(err)
			}

			err := backend.WriteFileNoReplace(target, []byte("replacement"))
			if err == nil {
				t.Fatal("expected no-replace write to existing file to fail")
			}
			if !errors.Is(err, fs.ErrExist) {
				t.Fatalf("error = %v, want wrapping fs.ErrExist", err)
			}

			tool := &WriteFileTool{fs: backend}
			result := tool.Execute(context.Background(), map[string]any{
				"path":    target,
				"content": "replacement",
			})
			if !result.IsError || !strings.Contains(result.ForLLM, "already exists") {
				t.Fatalf("tool result = %+v, want already exists error", result)
			}
			data, readErr := os.ReadFile(target)
			if readErr != nil || string(data) != "original" {
				t.Fatalf("existing content changed: %q err=%v", data, readErr)
			}
			assertNoTmpFiles(t, filepath.Dir(target))
		})
	}
}

func TestWriteFileNoReplacePermissionErrorNotDowngraded(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("permission checks are not enforced for root")
	}
	for _, tc := range writeBackendCases() {
		t.Run(tc.name, func(t *testing.T) {
			backend, target := tc.makeFs(t)
			parent := filepath.Dir(target)
			if err := os.MkdirAll(parent, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(parent, 0o000); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(parent, 0o755) })

			err := backend.WriteFileNoReplace(target, []byte("data"))
			if err == nil {
				t.Fatal("expected permission error")
			}
			if errors.Is(err, fs.ErrExist) {
				t.Fatalf("permission error must not be reported as existing file: %v", err)
			}
			tool := &WriteFileTool{fs: backend}
			result := tool.Execute(context.Background(), map[string]any{
				"path":    target,
				"content": "data",
			})
			if !result.IsError {
				t.Fatal("expected tool write to fail on permission error")
			}
			if strings.Contains(result.ForLLM, "already exists") {
				t.Fatalf("permission error downgraded to already exists: %s", result.ForLLM)
			}
		})
	}
}

func TestWriteFileNoReplaceRepeatedBlockedWritesDoNotLeakFDs(t *testing.T) {
	if _, err := os.ReadDir("/proc/self/fd"); err != nil {
		t.Skip("fd counting requires /proc/self/fd")
	}
	backend, target := writeBackendCases()[0].makeFs(t)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	tool := &WriteFileTool{fs: backend}

	before := countOpenFDs(t)
	for i := 0; i < 100; i++ {
		result := tool.Execute(context.Background(), map[string]any{
			"path":    target,
			"content": "blocked",
		})
		if !result.IsError {
			t.Fatalf("iteration %d should fail", i)
		}
	}
	after := countOpenFDs(t)
	if after > before+1 {
		t.Fatalf("open fds grew from %d to %d after repeated blocked writes", before, after)
	}
	assertNoTmpFiles(t, filepath.Dir(target))
}

func TestWriteFileOverwriteStillReplaces(t *testing.T) {
	for _, tc := range writeBackendCases() {
		t.Run(tc.name, func(t *testing.T) {
			backend, target := tc.makeFs(t)
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, []byte("original"), 0o644); err != nil {
				t.Fatal(err)
			}
			tool := &WriteFileTool{fs: backend}
			result := tool.Execute(context.Background(), map[string]any{
				"path":      target,
				"content":   "replaced",
				"overwrite": true,
			})
			if result.IsError {
				t.Fatalf("overwrite failed: %s", result.ForLLM)
			}
			data, err := os.ReadFile(target)
			if err != nil || string(data) != "replaced" {
				t.Fatalf("content = %q err=%v, want replaced", data, err)
			}
			assertNoTmpFiles(t, filepath.Dir(target))
		})
	}
}

func countOpenFDs(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatalf("read /proc/self/fd: %v", err)
	}
	return len(entries)
}

func assertNoTmpFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		t.Fatalf("read dir %s: %v", dir, err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".tmp-") {
			t.Fatalf("unexpected temp file left behind: %s", filepath.Join(dir, entry.Name()))
		}
	}
}
