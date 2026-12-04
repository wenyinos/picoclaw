package agent

import "testing"

func TestCompilePathPatternLiteralRoot(t *testing.T) {
	re, err := compilePathPattern("/outside/allowed")
	if err != nil {
		t.Fatal(err)
	}
	if !re.MatchString("/outside/allowed") || !re.MatchString("/outside/allowed/file.txt") {
		t.Fatalf("literal root did not match itself or child: %s", re)
	}
	if re.MatchString("/outside/allowed-other/secret.txt") {
		t.Fatal("literal path matched a sibling directory")
	}
}

func TestCompilePathPatternExplicitRegex(t *testing.T) {
	re, err := compilePathPattern(`re:^/outside/allowed-(foo|bar)/`)
	if err != nil {
		t.Fatal(err)
	}
	if !re.MatchString("/outside/allowed-foo/x") {
		t.Fatal("explicit regex did not match")
	}
}
