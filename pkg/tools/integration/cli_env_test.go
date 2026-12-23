package integrationtools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunCLIInjectsUserLocalBinIntoPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	scriptDir := t.TempDir()
	script := filepath.Join(scriptDir, "fake")
	body := "#!/bin/sh\nprintf '%s' \"$PATH\"\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	res, err := runCLI(context.Background(), script, nil, cliExecOptions{})
	if err != nil {
		t.Fatalf("runCLI: %v", err)
	}
	want := filepath.Join(home, ".local", "bin")
	if !strings.Contains(res.Stdout, want) {
		t.Fatalf("child PATH = %q, want contains %q", res.Stdout, want)
	}
}
