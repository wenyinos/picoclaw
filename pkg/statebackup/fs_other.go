//go:build !windows && !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly && !android

package statebackup

func sameFilesystem(_, _ string) (bool, error) { return true, nil }
