//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly || android

package statebackup

import (
	"fmt"
	"os"
	"syscall"
)

func sameFilesystem(a, b string) (bool, error) {
	ia, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	ib, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	sa, ok := ia.Sys().(*syscall.Stat_t)
	if !ok {
		return true, nil
	}
	sb, ok := ib.Sys().(*syscall.Stat_t)
	if !ok {
		return true, nil
	}
	if sa.Dev != sb.Dev {
		return false, fmt.Errorf("statebackup: %s and %s are on different filesystems", a, b)
	}
	return true, nil
}
