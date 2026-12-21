//go:build linux

package isolation

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildStrictLinuxMountPlan(t *testing.T) {
	root := filepath.Join(t.TempDir(), "instance")
	workspace := filepath.Join(root, "workspace")
	if err := os.MkdirAll(filepath.Join(workspace, "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "runtime-user-env"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	securityPath := filepath.Join(root, ".security.yml")
	configPath := filepath.Join(root, "config.json")
	if err := os.WriteFile(securityPath, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	plan, err := BuildStrictLinuxMountPlan(root, workspace)
	if err != nil {
		t.Fatalf("BuildStrictLinuxMountPlan() error = %v", err)
	}
	var rootRule, workspaceRule, runtimeEnvRule, skillsRule, sessionsRule *MountRule
	workspaceIdx, sessionsIdx := -1, -1
	for i := range plan {
		rule := &plan[i]
		switch rule.Target {
		case root:
			rootRule = rule
		case workspace:
			workspaceRule = rule
			workspaceIdx = i
		case filepath.Join(root, "runtime-user-env"):
			runtimeEnvRule = rule
		case filepath.Join(root, "skills"):
			skillsRule = rule
		case filepath.Join(workspace, "sessions"):
			sessionsRule = rule
			sessionsIdx = i
		}
	}
	if rootRule != nil {
		t.Fatalf("root must not be mounted in strict plan, got %+v", rootRule)
	}
	if mountPlanCovers(plan, securityPath) {
		t.Fatalf("strict plan must not expose %s", securityPath)
	}
	if mountPlanCovers(plan, configPath) {
		t.Fatalf("strict plan must not expose %s", configPath)
	}
	if workspaceRule == nil || workspaceRule.Mode != "rw" {
		t.Fatalf("workspace rule = %+v, want rw", workspaceRule)
	}
	if runtimeEnvRule == nil || runtimeEnvRule.Mode != "rw" {
		t.Fatalf("runtime-user-env rule = %+v, want rw", runtimeEnvRule)
	}
	if skillsRule == nil || skillsRule.Mode != "ro" {
		t.Fatalf("skills rule = %+v, want ro", skillsRule)
	}
	if sessionsRule == nil || sessionsRule.Mode != "ro" {
		t.Fatalf("sessions rule = %+v, want ro", sessionsRule)
	}
	if sessionsIdx <= workspaceIdx {
		t.Fatalf("sessions rule (idx %d) must come after workspace rule (idx %d)", sessionsIdx, workspaceIdx)
	}
}

func TestStrictLinuxBwrapArgs(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	plan, err := BuildStrictLinuxMountPlan(root, workspace)
	if err != nil {
		t.Fatal(err)
	}
	args, err := buildStrictLinuxBwrapArgs(
		root, "/bin/sh", "/bin/sh", []string{"sh", "-c", "true"}, workspace, plan, false,
	)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"--unshare-pid",
		"--unshare-net",
		"--cap-drop ALL",
		"--new-session",
		"--die-with-parent",
		"--tmpfs " + root,
		"--remount-ro " + root,
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("bwrap args missing %q: %s", want, joined)
		}
	}
	tmpfsIdx := strings.Index(joined, "--tmpfs "+root)
	wsBindIdx := strings.Index(joined, "--bind "+workspace+" "+workspace)
	remountIdx := strings.Index(joined, "--remount-ro "+root)
	if tmpfsIdx < 0 || wsBindIdx <= tmpfsIdx || remountIdx <= wsBindIdx {
		t.Fatalf(
			"unexpected mount order (tmpfs=%d, workspace=%d, remount=%d): %s",
			tmpfsIdx, wsBindIdx, remountIdx, joined,
		)
	}
	args, err = buildStrictLinuxBwrapArgs(
		root, "/bin/sh", "/bin/sh", []string{"sh", "-c", "true"}, workspace, plan, true,
	)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(args, " "), "--unshare-net") {
		t.Fatalf("network-enabled args still contain --unshare-net: %v", args)
	}
	coveredPlan, err := BuildStrictLinuxMountPlan(root, root)
	if err != nil {
		t.Fatal(err)
	}
	coveredArgs, err := buildStrictLinuxBwrapArgs(
		root, "/bin/sh", "/bin/sh", []string{"sh", "-c", "true"}, root, coveredPlan, true,
	)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(coveredArgs, " "), "--remount-ro "+root) {
		t.Fatalf("covered root must not be remounted read-only: %v", coveredArgs)
	}
}

func TestStrictExecOptionsRejectUnknownMode(t *testing.T) {
	cmd := execCommandForTest(t)
	if err := StartExec(cmd, ExecStartOptions{Workspace: t.TempDir(), Mode: "bogus"}); err == nil {
		t.Fatal("unknown isolation mode was accepted")
	}
}

func execCommandForTest(t *testing.T) *exec.Cmd {
	t.Helper()
	return exec.Command("sh", "-c", "true")
}

func TestStartExec_StrictWorkspaceWrite(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap not installed")
	}
	root := filepath.Join(t.TempDir(), "home")
	t.Setenv("PICOCLAW_HOME", root)
	workspace := filepath.Join(root, "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", "printf ok > out.txt")
	cmd.Dir = workspace
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf
	if err := StartExec(cmd, ExecStartOptions{Workspace: workspace, Mode: "required"}); err != nil {
		t.Fatalf("StartExec() error = %v", err)
	}
	if err := cmd.Wait(); err != nil {
		stderr := stderrBuf.String()
		if strings.Contains(stderr, "bwrap: Creating new namespace failed") {
			t.Skipf("user namespace unavailable for bwrap: %s", strings.TrimSpace(stderr))
		}
		t.Fatalf("cmd.Wait() error = %v (stderr=%s)", err, strings.TrimSpace(stderr))
	}
	if data, err := os.ReadFile(filepath.Join(workspace, "out.txt")); err != nil || string(data) != "ok" {
		t.Fatalf("out.txt = %q, err=%v", data, err)
	}
	if _, err := os.Stat(filepath.Join(root, "config.json")); err == nil {
		t.Fatal("unexpected config")
	}
}

func TestStartExec_RootConfigReadOnly(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap not installed")
	}
	root := filepath.Join(t.TempDir(), "home")
	t.Setenv("PICOCLAW_HOME", root)
	workspace := filepath.Join(root, "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(root, "config.json")
	if err := os.WriteFile(configPath, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	securityPath := filepath.Join(root, ".security.yml")
	if err := os.WriteFile(securityPath, []byte("token"), 0o600); err != nil {
		t.Fatal(err)
	}

	readCmd := exec.Command("sh", "-c", "cat ../config.json ../.security.yml")
	readCmd.Dir = workspace
	var readStderr bytes.Buffer
	readCmd.Stderr = &readStderr
	if err := StartExec(readCmd, ExecStartOptions{Workspace: workspace, Mode: "required"}); err != nil {
		t.Fatalf("StartExec(read) error = %v", err)
	}
	readErr := readCmd.Wait()
	readErrText := strings.TrimSpace(readStderr.String())
	if readErr != nil && strings.Contains(readErrText, "bwrap: Creating new namespace failed") {
		t.Skipf("user namespace unavailable for bwrap: %s", readErrText)
	}
	if readErr == nil {
		t.Fatal("reading root config unexpectedly succeeded")
	}
	if strings.Contains(readErrText, "bwrap:") {
		t.Fatalf("read failed due to bwrap error: %s", readErrText)
	}

	cmd := exec.Command("sh", "-c", "printf modified > ../config.json")
	cmd.Dir = workspace
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf
	if err := StartExec(cmd, ExecStartOptions{Workspace: workspace, Mode: "required"}); err != nil {
		t.Fatalf("StartExec() error = %v", err)
	}
	err := cmd.Wait()
	stderr := stderrBuf.String()
	if err != nil && strings.Contains(stderr, "bwrap: Creating new namespace failed") {
		t.Skipf("user namespace unavailable for bwrap: %s", strings.TrimSpace(stderr))
	}
	if err == nil {
		t.Fatal("writing root config unexpectedly succeeded")
	}
	if strings.Contains(stderr, "bwrap:") {
		t.Fatalf("command failed due to bwrap error instead of read-only config: %s", strings.TrimSpace(stderr))
	}
	if data, readCfgErr := os.ReadFile(configPath); readCfgErr != nil || string(data) != "secret" {
		t.Fatalf("config was modified: %q (err=%v)", data, readCfgErr)
	}
	if data, readSecErr := os.ReadFile(securityPath); readSecErr != nil || string(data) != "token" {
		t.Fatalf("security file was modified: %q (err=%v)", data, readSecErr)
	}
}
