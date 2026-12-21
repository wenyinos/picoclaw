//go:build linux

package isolation

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/sipeed/picoclaw/pkg/config"
)

// BuildStrictLinuxMountPlan builds the exec-tool filesystem view using a
// least-privilege allowlist:
//   - the instance root itself is never mounted, so config.json and
//     .security.yml are not exposed to the sandboxed process;
//   - workspace is writable, with sessions/ overlaid read-only after it;
//   - runtime-user-env is writable and skills/ is read-only when present.
func BuildStrictLinuxMountPlan(root, workspace string) ([]MountRule, error) {
	root = filepath.Clean(root)
	workspace = filepath.Clean(workspace)
	if root == "" || root == "." || workspace == "" || workspace == "." {
		return nil, fmt.Errorf("invalid isolation roots")
	}
	if _, err := os.Stat(workspace); err != nil {
		return nil, fmt.Errorf("stat workspace %s: %w", workspace, err)
	}
	overrides := []config.ExposePath{
		{Source: workspace, Target: workspace, Mode: "rw"},
	}
	runtimeEnv := filepath.Join(root, "runtime-user-env")
	if info, err := os.Stat(runtimeEnv); err == nil && info.IsDir() {
		overrides = append(overrides, config.ExposePath{
			Source: runtimeEnv,
			Target: runtimeEnv,
			Mode:   "rw",
		})
	}
	skillsDir := filepath.Join(root, "skills")
	if info, err := os.Stat(skillsDir); err == nil && info.IsDir() {
		overrides = append(overrides, config.ExposePath{
			Source: skillsDir,
			Target: skillsDir,
			Mode:   "ro",
		})
	}
	sessions := filepath.Join(workspace, "sessions")
	if info, err := os.Stat(sessions); err == nil && info.IsDir() {
		// Bind sessions after the workspace so the nested read-only mount wins.
		overrides = append(overrides, config.ExposePath{
			Source: sessions,
			Target: sessions,
			Mode:   "ro",
		})
	}
	merged := MergeExposePaths(defaultLinuxSystemExposePaths(), overrides)
	plan := make([]MountRule, 0, len(merged))
	for _, item := range merged {
		plan = append(plan, MountRule{Source: item.Source, Target: item.Target, Mode: item.Mode})
	}
	return plan, nil
}

func prepareExecPlatform(cmd *exec.Cmd, opts ExecStartOptions) error {
	if cmd == nil || cmd.Path == "" || len(cmd.Args) == 0 {
		return fmt.Errorf("invalid exec command")
	}
	bwrapPath, err := exec.LookPath("bwrap")
	if err != nil {
		return fmt.Errorf("%w: %v; install bubblewrap with: %s",
			ErrExecIsolationUnavailable, err, bwrapInstallHint())
	}
	root, err := ResolveInstanceRoot()
	if err != nil {
		return err
	}
	workspace := filepath.Clean(opts.Workspace)
	if workspace == "" || workspace == "." {
		if cmd.Dir != "" {
			workspace = filepath.Clean(cmd.Dir)
		} else {
			workspace, err = os.Getwd()
			if err != nil {
				return fmt.Errorf("resolve exec workspace: %w", err)
			}
		}
	}
	workspace, err = filepath.Abs(workspace)
	if err != nil {
		return fmt.Errorf("resolve exec workspace: %w", err)
	}
	if err := PrepareInstanceRoot(root); err != nil {
		return err
	}
	plan, err := BuildStrictLinuxMountPlan(root, workspace)
	if err != nil {
		return err
	}

	originalPath := cmd.Path
	originalArgs := append([]string{}, cmd.Args...)
	_, execDir, err := resolveLinuxWorkingDir(cmd.Dir, originalPath)
	if err != nil {
		return err
	}
	resolvedPath, err := resolveLinuxCommandPath(originalPath, execDir)
	if err != nil {
		return err
	}
	if !mountPlanCovers(plan, resolvedPath) {
		plan = ensureLinuxMountRule(plan, resolvedPath, resolvedPath, "ro")
		plan = ensureLinuxMountRule(plan, filepath.Dir(resolvedPath), filepath.Dir(resolvedPath), "ro")
	}
	if resolved, resolveErr := filepath.EvalSymlinks(
		resolvedPath,
	); resolveErr == nil && resolved != resolvedPath &&
		!mountPlanCovers(plan, resolved) {
		plan = ensureLinuxMountRule(plan, resolved, resolved, "ro")
		plan = ensureLinuxMountRule(plan, filepath.Dir(resolved), filepath.Dir(resolved), "ro")
	}
	if execDir != "" && !mountPlanCovers(plan, execDir) {
		plan = ensureLinuxMountRule(plan, execDir, execDir, "rw")
		if resolved, resolveErr := filepath.EvalSymlinks(execDir); resolveErr == nil && resolved != execDir {
			plan = ensureLinuxMountRule(plan, resolved, resolved, "rw")
		}
	}

	args, err := buildStrictLinuxBwrapArgs(
		root, originalPath, resolvedPath, originalArgs, execDir, plan, opts.AllowNetwork,
	)
	if err != nil {
		return err
	}
	ApplyUserEnv(cmd, root)
	cmd.Path = bwrapPath
	cmd.Args = args
	cmd.Dir = ""
	return nil
}

func mountPlanCovers(plan []MountRule, path string) bool {
	candidate := filepath.Clean(path)
	for _, rule := range plan {
		root := filepath.Clean(rule.Target)
		rel, err := filepath.Rel(root, candidate)
		if err == nil && (rel == "." || filepath.IsLocal(rel)) {
			return true
		}
	}
	return false
}

func buildStrictLinuxBwrapArgs(
	root, originalPath, resolvedPath string,
	originalArgs []string,
	execDir string,
	plan []MountRule,
	allowNetwork bool,
) ([]string, error) {
	args := []string{
		"bwrap",
		"--die-with-parent",
		"--unshare-ipc",
		"--unshare-pid",
		"--new-session",
		"--cap-drop", "ALL",
		"--proc", "/proc",
		"--dev", "/dev",
	}
	if !allowNetwork {
		args = append(args, "--unshare-net")
	}
	cleanRoot := filepath.Clean(root)
	isolateRoot := false
	if filepath.IsAbs(cleanRoot) && cleanRoot != "/" {
		isolateRoot = !mountPlanCovers(plan, cleanRoot)
	}
	if isolateRoot {
		args = append(args, "--tmpfs", cleanRoot)
	}
	for _, rule := range plan {
		flag, err := linuxBindFlag(rule)
		if err != nil {
			return nil, err
		}
		args = append(args, flag, rule.Source, rule.Target)
	}
	if isolateRoot {
		args = append(args, "--remount-ro", cleanRoot)
	}
	if execDir != "" {
		args = append(args, "--chdir", execDir)
	}
	execPath := originalPath
	if isRelativeCommandPath(originalPath) {
		execPath = resolvedPath
	}
	args = append(args, "--", execPath)
	if len(originalArgs) > 1 {
		args = append(args, originalArgs[1:]...)
	}
	return args, nil
}
