//go:build !linux

package isolation

import (
	"fmt"
	"os/exec"
	"runtime"
)

func prepareExecPlatform(_ *exec.Cmd, _ ExecStartOptions) error {
	return fmt.Errorf("%w on %s", ErrExecIsolationUnavailable, runtime.GOOS)
}
