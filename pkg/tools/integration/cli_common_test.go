package integrationtools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseCookieInput(t *testing.T) {
	cookies, err := parseCookieInput("SESSDATA=abc; bili_jct=def; DedeUserID=100")
	if err != nil {
		t.Fatalf("parseCookieInput: %v", err)
	}
	if cookies["SESSDATA"] != "abc" || cookies["bili_jct"] != "def" || cookies["DedeUserID"] != "100" {
		t.Fatalf("cookies = %#v", cookies)
	}

	raw, _ := json.Marshal(map[string]string{"a1": "x", "web_session": "y", "saved_at": "ignored"})
	cookies, err = parseCookieInput(string(raw))
	if err != nil {
		t.Fatalf("parse JSON cookies: %v", err)
	}
	if cookies["a1"] != "x" || cookies["web_session"] != "y" {
		t.Fatalf("JSON cookies = %#v", cookies)
	}
	if _, ok := cookies["saved_at"]; ok {
		t.Fatal("saved_at must be ignored")
	}

	if _, err := parseCookieInput(""); err == nil {
		t.Fatal("empty cookies must fail")
	}
	if _, err := parseCookieInput("not-a-cookie"); err == nil {
		t.Fatal("malformed cookies must fail")
	}
}

func TestDecodeCLIEnvelopeAndResult(t *testing.T) {
	ok := decodeCLIEnvelope(`{"ok":true,"schema_version":"1","data":{"x":1}}`)
	if ok == nil || !ok.OK {
		t.Fatalf("ok envelope = %#v", ok)
	}
	failed := decodeCLIEnvelope(
		`{"ok":false,"schema_version":"1","error":{"code":"not_authenticated","message":"未登录"}}`,
	)
	if failed == nil || failed.OK || failed.Error == nil || failed.Error.Code != "not_authenticated" {
		t.Fatalf("failed envelope = %#v", failed)
	}
	if decodeCLIEnvelope("plain text output") != nil {
		t.Fatal("plain text must not parse as envelope")
	}

	res := cliResultToTool("bili status", cliCommandResult{
		Stdout: `{"ok":false,"error":{"code":"not_authenticated","message":"未登录"}}`,
	}, nil)
	if !res.IsError || res.ForLLM == "" || !containsString(res.ForLLM, "not_authenticated") {
		t.Fatalf("error result = %+v", res)
	}

	res = cliResultToTool("bili status", cliCommandResult{
		Stdout: `{"ok":true,"data":{"user":{"name":"alice"}}}`,
	}, nil)
	if res.IsError || !containsString(res.ForLLM, "alice") {
		t.Fatalf("success result = %+v", res)
	}

	res = cliResultToTool("bili logout", cliCommandResult{Stdout: "已注销"}, nil)
	if res.IsError || !containsString(res.ForLLM, "已注销") {
		t.Fatalf("plain result = %+v", res)
	}
}

func TestCLILoginLockIsGlobal(t *testing.T) {
	sharedCLILoginLock.release()
	if !sharedCLILoginLock.tryAcquire() {
		t.Fatal("first acquire must succeed")
	}
	if sharedCLILoginLock.tryAcquire() {
		t.Fatal("second acquire must fail while held")
	}
	sharedCLILoginLock.release()
	if !sharedCLILoginLock.tryAcquire() {
		t.Fatal("acquire after release must succeed")
	}
	sharedCLILoginLock.release()
}

func TestRunCLIUsesNoShellAndCapturesOutput(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "fake-cli")
	body := "#!/bin/sh\nprintf '%s\\n' \"$1\"\nprintf 'err' >&2\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	res, err := runCLI(context.Background(), script, []string{"$(whoami); rm -rf /"}, cliExecOptions{
		Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("runCLI: %v", err)
	}
	if got := res.Stdout; got != "$(whoami); rm -rf /\n" {
		t.Fatalf("stdout = %q, argument was interpreted", got)
	}
	if res.Stderr != "err" {
		t.Fatalf("stderr = %q", res.Stderr)
	}
}

func TestResolveCLIWorkspacePathRejectsEscapes(t *testing.T) {
	workspace := t.TempDir()
	inside := filepath.Join(workspace, "a.txt")
	if err := os.WriteFile(inside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveCLIWorkspacePath(workspace, "a.txt", 1024); err != nil || got != inside {
		t.Fatalf("inside path = %q, %v", got, err)
	}
	for _, raw := range []string{"../outside", "/etc/passwd", "~/x", ""} {
		if _, err := resolveCLIWorkspacePath(workspace, raw, 1024); err == nil {
			t.Fatalf("path %q must be rejected", raw)
		}
	}
	if err := rejectFlagLike("-rf"); err == nil {
		t.Fatal("flag-like value must be rejected")
	}
	if err := rejectFlagLike("ok"); err != nil {
		t.Fatalf("normal value rejected: %v", err)
	}
}

func containsString(haystack, needle string) bool {
	return len(haystack) >= len(needle) && (haystack == needle ||
		len(needle) == 0 ||
		len(haystack) > 0 && indexOf(haystack, needle) >= 0)
}

func indexOf(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}
