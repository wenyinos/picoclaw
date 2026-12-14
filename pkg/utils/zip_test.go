package utils

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type testZipEntry struct {
	name    string
	content string
	mode    os.FileMode
}

func writeTestZip(t *testing.T, entries ...testZipEntry) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, entry := range entries {
		header := &zip.FileHeader{Name: entry.name}
		if entry.mode != 0 {
			header.SetMode(entry.mode)
		} else {
			header.SetMode(0o644)
		}
		w, err := zw.CreateHeader(header)
		if err != nil {
			t.Fatalf("CreateHeader(%q): %v", entry.name, err)
		}
		if _, err := w.Write([]byte(entry.content)); err != nil {
			t.Fatalf("write %q: %v", entry.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	path := filepath.Join(t.TempDir(), "archive.zip")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write zip: %v", err)
	}
	return path
}

func assertNoExtractResidue(t *testing.T, targetDir string) {
	t.Helper()
	parent := filepath.Dir(filepath.Clean(targetDir))
	base := filepath.Base(filepath.Clean(targetDir))
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatalf("read parent dir: %v", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, "."+base+".staging-") || strings.HasPrefix(name, "."+base+".backup-") {
			t.Fatalf("unexpected extraction residue %s in %s", name, parent)
		}
	}
}

func TestExtractZipFileContextValidArchivePublishesAtomically(t *testing.T) {
	zipPath := writeTestZip(t,
		testZipEntry{name: "SKILL.md", content: "new skill"},
		testZipEntry{name: "scripts/run.sh", content: "echo ok", mode: 0o755},
	)
	parent := t.TempDir()
	target := filepath.Join(parent, "skill")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "old.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := ExtractZipFileContext(context.Background(), zipPath, target, DefaultZipExtractOptions()); err != nil {
		t.Fatalf("extract failed: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(target, "SKILL.md"))
	if err != nil || string(data) != "new skill" {
		t.Fatalf("SKILL.md = %q, err=%v", data, err)
	}
	if _, err := os.Stat(filepath.Join(target, "old.txt")); !os.IsNotExist(err) {
		t.Fatalf("old file should be removed after atomic replace, err=%v", err)
	}
	assertNoExtractResidue(t, target)
}

func TestExtractZipFileContextRejectsResourceBudgets(t *testing.T) {
	cases := []struct {
		name    string
		entries []testZipEntry
		opts    ZipExtractOptions
		want    string
	}{
		{
			name: "total bytes",
			entries: []testZipEntry{
				{name: "a.txt", content: strings.Repeat("a", 600)},
				{name: "b.txt", content: strings.Repeat("b", 600)},
			},
			opts: ZipExtractOptions{MaxTotalBytes: 1000},
			want: "total",
		},
		{
			name: "entry count",
			entries: []testZipEntry{
				{name: "a.txt", content: "a"},
				{name: "b.txt", content: "b"},
				{name: "c.txt", content: "c"},
			},
			opts: ZipExtractOptions{MaxEntries: 2},
			want: "too many entries",
		},
		{
			name:    "single entry",
			entries: []testZipEntry{{name: "big.txt", content: strings.Repeat("x", 600)}},
			opts:    ZipExtractOptions{MaxEntryBytes: 500},
			want:    "too large",
		},
		{
			name:    "path length",
			entries: []testZipEntry{{name: strings.Repeat("a", 20) + ".txt", content: "x"}},
			opts:    ZipExtractOptions{MaxPathLength: 10},
			want:    "too long",
		},
		{
			name:    "path depth",
			entries: []testZipEntry{{name: "a/b/c/d.txt", content: "x"}},
			opts:    ZipExtractOptions{MaxPathDepth: 2},
			want:    "too deep",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			zipPath := writeTestZip(t, tc.entries...)
			parent := t.TempDir()
			target := filepath.Join(parent, "target")
			if err := os.MkdirAll(target, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(target, "old.txt"), []byte("old"), 0o644); err != nil {
				t.Fatal(err)
			}
			err := ExtractZipFileContext(context.Background(), zipPath, target, tc.opts)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want containing %q", err, tc.want)
			}
			data, readErr := os.ReadFile(filepath.Join(target, "old.txt"))
			if readErr != nil || string(data) != "old" {
				t.Fatalf("old target changed after rejected archive: %q err=%v", data, readErr)
			}
			assertNoExtractResidue(t, target)
		})
	}
}

func TestExtractZipFileContextRejectsTraversalAndSymlink(t *testing.T) {
	t.Run("traversal", func(t *testing.T) {
		zipPath := writeTestZip(t, testZipEntry{name: "../../etc/passwd", content: "bad"})
		target := filepath.Join(t.TempDir(), "target")
		err := ExtractZipFileContext(context.Background(), zipPath, target, DefaultZipExtractOptions())
		if err == nil || !strings.Contains(err.Error(), "unsafe path") {
			t.Fatalf("error = %v, want unsafe path", err)
		}
		if _, statErr := os.Stat(target); !os.IsNotExist(statErr) {
			t.Fatalf("target should not be created, err=%v", statErr)
		}
		assertNoExtractResidue(t, target)
	})
	t.Run("nested traversal", func(t *testing.T) {
		zipPath := writeTestZip(t, testZipEntry{name: "a/../../evil.txt", content: "bad"})
		target := filepath.Join(t.TempDir(), "target")
		if err := ExtractZipFileContext(context.Background(), zipPath, target, DefaultZipExtractOptions()); err == nil ||
			!strings.Contains(err.Error(), "unsafe path") {
			t.Fatalf("error = %v, want unsafe path", err)
		}
		assertNoExtractResidue(t, target)
	})
	t.Run("symlink", func(t *testing.T) {
		zipPath := writeTestZip(t, testZipEntry{
			name:    "link",
			content: "/etc/passwd",
			mode:    os.ModeSymlink | 0o777,
		})
		target := filepath.Join(t.TempDir(), "target")
		if err := ExtractZipFileContext(context.Background(), zipPath, target, DefaultZipExtractOptions()); err == nil ||
			!strings.Contains(err.Error(), "symlink") {
			t.Fatalf("error = %v, want symlink rejection", err)
		}
		assertNoExtractResidue(t, target)
	})
}

func patchZipUncompressedSize(t *testing.T, zipBytes []byte, actual, reported uint64) []byte {
	t.Helper()
	out := append([]byte(nil), zipBytes...)
	patched := 0
	for i := 0; i+30 <= len(out); i++ {
		sig := binary.LittleEndian.Uint32(out[i : i+4])
		switch sig {
		case 0x04034b50: // local file header
			if i+26 <= len(out) && uint64(binary.LittleEndian.Uint32(out[i+22:i+26])) == actual {
				binary.LittleEndian.PutUint32(out[i+22:i+26], uint32(reported))
				patched++
			}
		case 0x02014b50: // central directory header
			if i+28 <= len(out) && uint64(binary.LittleEndian.Uint32(out[i+24:i+28])) == actual {
				binary.LittleEndian.PutUint32(out[i+24:i+28], uint32(reported))
				patched++
			}
		}
	}
	if patched == 0 {
		t.Fatal("failed to patch zip header size")
	}
	return out
}

func TestExtractZipFileContextRejectsUnderreportedEntrySize(t *testing.T) {
	const actualSize = 2 * 1024 * 1024
	zipPath := writeTestZip(t, testZipEntry{name: "bomb.bin", content: strings.Repeat("0", actualSize)})
	raw, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	patched := patchZipUncompressedSize(t, raw, actualSize, 32)
	if err := os.WriteFile(zipPath, patched, 0o600); err != nil {
		t.Fatal(err)
	}

	parent := t.TempDir()
	target := filepath.Join(parent, "target")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "old.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := ZipExtractOptions{
		MaxEntryBytes: 1024 * 1024,
		MaxTotalBytes: 1024 * 1024,
	}
	err = ExtractZipFileContext(context.Background(), zipPath, target, opts)
	if err == nil {
		t.Fatal("expected underreported large entry to be rejected")
	}
	if !strings.Contains(err.Error(), "exceeds") && !strings.Contains(err.Error(), "total") &&
		!strings.Contains(err.Error(), "extract") {
		t.Fatalf("unexpected error: %v", err)
	}
	data, readErr := os.ReadFile(filepath.Join(target, "old.txt"))
	if readErr != nil || string(data) != "old" {
		t.Fatalf("old target changed: %q err=%v", data, readErr)
	}
	assertNoExtractResidue(t, target)
}

func TestExtractZipFileContextCanceledCleansStaging(t *testing.T) {
	t.Run("pre-canceled", func(t *testing.T) {
		zipPath := writeTestZip(t, testZipEntry{name: "a.txt", content: "a"})
		parent := t.TempDir()
		target := filepath.Join(parent, "target")
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(target, "old.txt"), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := ExtractZipFileContext(ctx, zipPath, target, DefaultZipExtractOptions())
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		data, readErr := os.ReadFile(filepath.Join(target, "old.txt"))
		if readErr != nil || string(data) != "old" {
			t.Fatalf("old target changed: %q err=%v", data, readErr)
		}
		assertNoExtractResidue(t, target)
	})

	t.Run("mid-extraction", func(t *testing.T) {
		entries := make([]testZipEntry, 0, 800)
		for i := 0; i < 800; i++ {
			entries = append(entries, testZipEntry{
				name:    "files/" + strings.Repeat("a", 8) + string(rune('a'+i%26)) + ".txt",
				content: strings.Repeat("x", 4096),
			})
		}
		// Make entry names unique.
		for i := range entries {
			entries[i].name = filepath.Join("files", strings.Repeat("a", 4)+strings.Repeat("b", 4)+
				string(rune('a'+(i/26)%26))+string(rune('a'+i%26))+".txt")
		}
		zipPath := writeTestZip(t, entries...)
		parent := t.TempDir()
		target := filepath.Join(parent, "target")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		done := make(chan struct{})
		go func() {
			defer close(done)
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				matches, _ := filepath.Glob(filepath.Join(parent, ".target.staging-*"))
				if len(matches) > 0 {
					cancel()
					return
				}
				time.Sleep(100 * time.Microsecond)
			}
		}()

		err := ExtractZipFileContext(ctx, zipPath, target, DefaultZipExtractOptions())
		<-done
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want cancellation during extraction", err)
		}
		if _, statErr := os.Stat(target); !os.IsNotExist(statErr) {
			t.Fatalf("target should not exist after canceled extraction, err=%v", statErr)
		}
		assertNoExtractResidue(t, target)
	})
}

func TestExtractZipFileContextConcurrentPublishIsSafe(t *testing.T) {
	zipA := writeTestZip(t,
		testZipEntry{name: "SKILL.md", content: "A"},
		testZipEntry{name: "a.txt", content: "alpha"},
	)
	zipB := writeTestZip(t,
		testZipEntry{name: "SKILL.md", content: "B"},
		testZipEntry{name: "b.txt", content: "beta"},
	)
	parent := t.TempDir()
	target := filepath.Join(parent, "skill")

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, zipPath := range []string{zipA, zipB} {
		wg.Add(1)
		go func(path string) {
			defer wg.Done()
			errs <- ExtractZipFileContext(context.Background(), path, target, DefaultZipExtractOptions())
		}(zipPath)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent extract failed: %v", err)
		}
	}
	content, err := os.ReadFile(filepath.Join(target, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	switch string(content) {
	case "A":
		if _, err := os.Stat(filepath.Join(target, "a.txt")); err != nil {
			t.Fatalf("archive A incomplete: %v", err)
		}
		if _, err := os.Stat(filepath.Join(target, "b.txt")); !os.IsNotExist(err) {
			t.Fatalf("mixed archive contents after concurrent publish")
		}
	case "B":
		if _, err := os.Stat(filepath.Join(target, "b.txt")); err != nil {
			t.Fatalf("archive B incomplete: %v", err)
		}
		if _, err := os.Stat(filepath.Join(target, "a.txt")); !os.IsNotExist(err) {
			t.Fatalf("mixed archive contents after concurrent publish")
		}
	default:
		t.Fatalf("unexpected SKILL.md content %q", content)
	}
	assertNoExtractResidue(t, target)
}

func TestExtractZipFileContextInvalidArchiveKeepsOldInstall(t *testing.T) {
	zipPath := writeTestZip(t, testZipEntry{name: "../escape.txt", content: "bad"})
	parent := t.TempDir()
	target := filepath.Join(parent, "skill")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	oldContent := []byte("old SKILL.md")
	if err := os.WriteFile(filepath.Join(target, "SKILL.md"), oldContent, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ExtractZipFileContext(context.Background(), zipPath, target, DefaultZipExtractOptions()); err == nil {
		t.Fatal("expected invalid archive rejection")
	}
	data, err := os.ReadFile(filepath.Join(target, "SKILL.md"))
	if err != nil || !bytes.Equal(data, oldContent) {
		t.Fatalf("old install changed: %q err=%v", data, err)
	}
	assertNoExtractResidue(t, target)
}
