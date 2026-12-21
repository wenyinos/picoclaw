package updater

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func validateProgramName(programName string) error {
	switch programName {
	case "picoclaw", "picoclaw-launcher":
		return nil
	default:
		return fmt.Errorf("unsupported update binary %q", programName)
	}
}

// UpdateSelfFromRelease downloads an official release matching the given
// parameters, verifies its checksum, extracts it and
// applies the binary named programName to update the currently running
// executable using an atomic rename. releaseURL must refer to the official
// repository; use UpdateSelfFromCustomSource for an explicit custom source.
// If releaseURL is empty, the latest official release is used. If platform or
// arch is empty, runtime values are used.
func UpdateSelfFromRelease(releaseURL, platform, arch, programName string) error {
	return updateSelfFromRelease(releaseURL, platform, arch, programName, false, "")
}

// UpdateSelfFromCustomSource updates from an explicitly authorized non-official
// HTTPS source. The checksum is still required.
func UpdateSelfFromCustomSource(releaseURL, platform, arch, programName string) error {
	return updateSelfFromRelease(releaseURL, platform, arch, programName, true, "")
}

func updateSelfFromRelease(releaseURL, platform, arch, programName string, allowCustom bool, targetPath string) error {
	if platform == "" {
		platform = runtime.GOOS
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	if err := validateProgramName(programName); err != nil {
		return err
	}
	if _, _, err := validatePlatformArch(platform, arch); err != nil {
		return err
	}

	dir, err := downloadAndExtractRelease(releaseURL, platform, arch, allowCustom)
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	binPath, err := findBinaryInDir(dir, programName)
	if err != nil {
		return err
	}

	// ensure executable bit on non-windows
	if runtime.GOOS != "windows" {
		_ = os.Chmod(binPath, 0o755)
	}

	if err := applyUpdateBinary(binPath, targetPath); err != nil {
		return fmt.Errorf("apply update: %w", err)
	}
	return nil
}

func applyUpdateBinary(sourcePath, targetPath string) error {
	keepBackup := false
	if targetPath == "" {
		exePath, err := os.Executable()
		if err != nil {
			return err
		}
		targetPath = exePath
		keepBackup = true
	}
	if _, err := os.Lstat(targetPath); err == nil {
		resolved, err := filepath.EvalSymlinks(targetPath)
		if err != nil {
			return err
		}
		targetPath = resolved
	}
	source, err := os.Open(sourcePath)
	if err != nil {
		return err
	}
	defer source.Close()

	dir := filepath.Dir(targetPath)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(targetPath)+".new-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanupTmp := func() { _ = os.Remove(tmpPath) }
	if _, err := io.Copy(tmp, source); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		return err
	}
	if err := tmp.Chmod(0o755); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanupTmp()
		return err
	}

	oldPath := targetPath + ".old"
	if runtime.GOOS == "windows" {
		_ = os.Remove(oldPath)
		if err := os.Rename(targetPath, oldPath); err != nil {
			cleanupTmp()
			return err
		}
		if err := os.Rename(tmpPath, targetPath); err != nil {
			_ = os.Rename(oldPath, targetPath)
			cleanupTmp()
			return err
		}
		if !keepBackup {
			_ = os.Remove(oldPath)
		}
		return nil
	}

	if keepBackup {
		if err := copyFileBackup(targetPath, oldPath); err != nil {
			cleanupTmp()
			return err
		}
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		cleanupTmp()
		return err
	}
	if err := syncDir(dir); err != nil {
		return err
	}
	return nil
}

func copyFileBackup(srcPath, dstPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return err
	}
	return dst.Close()
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// UpdateSelf updates the running executable by fetching the latest official
// stable release and applying the binary matching programName.
func UpdateSelf(programName string) error {
	return UpdateSelfChannel("stable", programName)
}

// UpdateSelfChannel updates the running executable from an official channel.
// Supported channels are "stable" (default) and "nightly".
func UpdateSelfChannel(channel, programName string) error {
	switch strings.ToLower(strings.TrimSpace(channel)) {
	case "", "stable":
		return UpdateSelfFromRelease(GetProdReleaseAPIURL(), runtime.GOOS, runtime.GOARCH, programName)
	case "nightly":
		return UpdateSelfFromRelease(GetNightlyReleaseAPIURL(), runtime.GOOS, runtime.GOARCH, programName)
	default:
		return fmt.Errorf("unsupported update channel %q", channel)
	}
}
