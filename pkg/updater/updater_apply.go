package updater

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var executablePathFunc = os.Executable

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
		exePath, err := executablePathFunc()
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
	defer func() { _ = src.Close() }()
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

// LatestReleaseInfo describes the latest release metadata from the official
// GitHub repository.
type LatestReleaseInfo struct {
	Channel     string `json:"channel"`
	TagName     string `json:"tag_name"`
	Name        string `json:"name,omitempty"`
	HTMLURL     string `json:"html_url,omitempty"`
	PublishedAt string `json:"published_at,omitempty"`
}

// CheckLatestRelease queries the official GitHub release API for the given
// channel ("stable" or "nightly").
func CheckLatestRelease(channel string) (LatestReleaseInfo, error) {
	normalized := strings.ToLower(strings.TrimSpace(channel))
	var apiURL string
	switch normalized {
	case "", "stable":
		normalized = "stable"
		apiURL = GetProdReleaseAPIURL()
	case "nightly":
		apiURL = GetNightlyReleaseAPIURL()
	default:
		return LatestReleaseInfo{}, fmt.Errorf("unsupported update channel %q", channel)
	}

	resp, err := getWithPolicy(officialPolicy(), apiURL, false)
	if err != nil {
		return LatestReleaseInfo{}, fmt.Errorf("check release: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return LatestReleaseInfo{}, fmt.Errorf("check release: unexpected status %d", resp.StatusCode)
	}

	var payload struct {
		TagName     string `json:"tag_name"`
		Name        string `json:"name"`
		HTMLURL     string `json:"html_url"`
		PublishedAt string `json:"published_at"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return LatestReleaseInfo{}, fmt.Errorf("decode release metadata: %w", err)
	}
	return LatestReleaseInfo{
		Channel:     normalized,
		TagName:     strings.TrimSpace(payload.TagName),
		Name:        strings.TrimSpace(payload.Name),
		HTMLURL:     strings.TrimSpace(payload.HTMLURL),
		PublishedAt: strings.TrimSpace(payload.PublishedAt),
	}, nil
}

func resolveExecutableTarget(targetPath string) (string, error) {
	if targetPath == "" {
		exePath, err := executablePathFunc()
		if err != nil {
			return "", err
		}
		targetPath = exePath
	}
	if _, err := os.Lstat(targetPath); err == nil {
		resolved, err := filepath.EvalSymlinks(targetPath)
		if err != nil {
			return "", err
		}
		targetPath = resolved
	}
	return targetPath, nil
}

// CheckRollbackAvailable reports whether a usable backup binary (.old) exists
// alongside the current executable.
func CheckRollbackAvailable() bool {
	return checkRollbackAvailableFor("")
}

func checkRollbackAvailableFor(targetPath string) bool {
	resolved, err := resolveExecutableTarget(targetPath)
	if err != nil {
		return false
	}
	info, err := os.Stat(resolved + ".old")
	if err != nil {
		return false
	}
	return info.Mode().IsRegular() && info.Size() > 0
}

// RollbackBinary atomically restores the backup binary (<exe>.old) over the
// current executable. If replacement fails, the current binary is restored.
func RollbackBinary() error {
	return rollbackBinaryFor("")
}

func rollbackBinaryFor(targetPath string) error {
	resolved, err := resolveExecutableTarget(targetPath)
	if err != nil {
		return fmt.Errorf("resolve executable: %w", err)
	}
	oldPath := resolved + ".old"
	info, err := os.Stat(oldPath)
	if err != nil {
		return fmt.Errorf("rollback backup not found: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return fmt.Errorf("rollback backup %q is invalid", oldPath)
	}

	dir := filepath.Dir(resolved)
	base := filepath.Base(resolved)

	// Stage the backup binary into a temp file in the same directory for atomic rename.
	src, err := os.Open(oldPath)
	if err != nil {
		return fmt.Errorf("open rollback backup: %w", err)
	}
	defer func() { _ = src.Close() }()

	tmp, err := os.CreateTemp(dir, "."+base+".rollback-*")
	if err != nil {
		return fmt.Errorf("create rollback temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanupTmp := func() { _ = os.Remove(tmpPath) }

	if _, err := io.Copy(tmp, src); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		return fmt.Errorf("copy rollback backup: %w", err)
	}
	if runtime.GOOS != "windows" {
		if err := tmp.Chmod(0o755); err != nil {
			_ = tmp.Close()
			cleanupTmp()
			return fmt.Errorf("chmod rollback temp file: %w", err)
		}
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		return fmt.Errorf("sync rollback temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanupTmp()
		return fmt.Errorf("close rollback temp file: %w", err)
	}

	// Keep a safety backup of the current executable while swapping.
	safetyPath := filepath.Join(dir, "."+base+".rollback-prev")
	if runtime.GOOS == "windows" {
		_ = os.Remove(safetyPath)
		if err := os.Rename(resolved, safetyPath); err != nil {
			cleanupTmp()
			return fmt.Errorf("backup current executable: %w", err)
		}
		if err := os.Rename(tmpPath, resolved); err != nil {
			_ = os.Rename(safetyPath, resolved)
			cleanupTmp()
			return fmt.Errorf("replace executable during rollback: %w", err)
		}
		_ = os.Remove(safetyPath)
		_ = os.Remove(oldPath)
		return nil
	}

	if err := copyFileBackup(resolved, safetyPath); err != nil {
		cleanupTmp()
		return fmt.Errorf("backup current executable: %w", err)
	}
	if err := os.Rename(tmpPath, resolved); err != nil {
		cleanupTmp()
		if restoreErr := os.Rename(safetyPath, resolved); restoreErr != nil {
			return fmt.Errorf("replace executable during rollback: %w (restore failed: %v)", err, restoreErr)
		}
		return fmt.Errorf("replace executable during rollback: %w", err)
	}
	_ = os.Remove(safetyPath)
	_ = os.Remove(oldPath)
	if err := syncDir(dir); err != nil {
		return fmt.Errorf("sync executable dir: %w", err)
	}
	return nil
}
