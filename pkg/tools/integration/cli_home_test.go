package integrationtools

import (
	"os"
	"os/user"
	"path/filepath"
	"testing"
)

func TestCLIUserHomeDirFallsBackWhenHomeUnset(t *testing.T) {
	t.Setenv("HOME", "")
	home := cliUserHomeDir()
	if home == "" {
		t.Fatal("cliUserHomeDir() empty when HOME is unset; expected passwd fallback")
	}
	current, err := user.Current()
	if err == nil && current.HomeDir != "" && home != current.HomeDir {
		t.Fatalf("cliUserHomeDir() = %q, want %q", home, current.HomeDir)
	}
	dirs := cliCandidateDirs()
	want := filepath.Join(home, ".local", "bin")
	found := false
	for _, dir := range dirs {
		if dir == want {
			found = true
		}
	}
	if !found {
		t.Fatalf("cliCandidateDirs() = %v, want contains %q", dirs, want)
	}
}

func TestCLIUserHomeDirPrefersEnvHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got := cliUserHomeDir(); got != home {
		t.Fatalf("cliUserHomeDir() = %q, want %q", got, home)
	}
}

func TestCLIResolveWorksWithUnsetHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	binDir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(binDir, "bili")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got, err := ResolveCLIBinary("bili"); err != nil || got != bin {
		t.Fatalf("ResolveCLIBinary = %q, %v; want %q", got, err, bin)
	}
}
