//go:build !windows && !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly && !android

package resourcelock

import (
	"errors"
	"os"
)

// Fallback for platforms without a native advisory file lock: fail closed
// rather than reporting an unlocked critical section as locked.
func tryLockFile(f *os.File, _ Mode) error {
	return errors.New("resourcelock: file locking is not supported on this platform")
}

func unlockFile(_ *os.File) error { return nil }

func isWouldBlock(err error) bool { return errors.Is(err, os.ErrExist) }
