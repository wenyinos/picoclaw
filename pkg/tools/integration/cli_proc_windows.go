//go:build windows

package integrationtools

import (
	"os/exec"
	"strconv"
)

func prepareCLIProcess(cmd *exec.Cmd) {
	// Windows uses taskkill for tree termination.
}

func terminateCLIProcessTree(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	pid := cmd.Process.Pid
	if pid <= 0 {
		return nil
	}
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run()
	_ = cmd.Process.Kill()
	return nil
}
