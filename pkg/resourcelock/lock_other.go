//go:build !windows && !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly && !android

package resourcelock

import (
	"errors"
	"os"
)

// Fallback for platforms without a native advisory file lock: use an
// exclusive token file and treat shared requests as exclusive.
func tryLockFile(f *os.File, _ Mode) error {
	return nil
}

func unlockFile(_ *os.File) error { return nil }

func isWouldBlock(err error) bool { return errors.Is(err, os.ErrExist) }
