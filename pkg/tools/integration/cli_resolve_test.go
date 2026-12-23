package integrationtools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveCLIBinaryUsesUserLocalBinWhenPathMinimal(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	binDir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(binDir, "bili")
	if err := os.WriteFile(target, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := ResolveCLIBinary("bili")
	if err != nil || got != target {
		t.Fatalf("ResolveCLIBinary = %q, %v; want %q", got, err, target)
	}
	if path := cliSearchPath(); !strings.Contains(path, binDir) || !strings.Contains(path, "/usr/bin") {
		t.Fatalf("cliSearchPath = %q", path)
	}
}

func TestResolveCLIBinaryPrefersPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	binDir := filepath.Join(home, "custombin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(binDir, "xhs")
	if err := os.WriteFile(target, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	got, err := ResolveCLIBinary("xhs")
	if err != nil || got != target {
		t.Fatalf("ResolveCLIBinary = %q, %v; want %q", got, err, target)
	}
}

func TestResolveCLIBinaryMissing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	if _, err := ResolveCLIBinary("bili"); err == nil {
		t.Fatal("missing CLI must error")
	}
}
