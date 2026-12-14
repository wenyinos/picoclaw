//go:build windows

package statebackup

import (
	"path/filepath"
	"strings"
)

func sameFilesystem(a, b string) (bool, error) {
	if strings.EqualFold(filepath.VolumeName(a), filepath.VolumeName(b)) {
		return true, nil
	}
	return false, nil
}
