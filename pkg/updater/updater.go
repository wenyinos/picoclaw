package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/utils"
)

// httpClient is a shared HTTP client used for release checks and downloads.
// The Timeout value applies to the entire HTTP request: dialing, TLS
// handshake, redirects, and reading the response body. It is NOT only
// a connection (dial) timeout. To control lower-level timeouts (dial,
// TLS handshake, response header wait), supply a custom Transport with
// an appropriately configured net.Dialer.
var httpClient = &http.Client{Timeout: 2 * time.Minute}

const (
	officialReleaseOwner          = "wenyinos"
	officialReleaseRepo           = "picoclaw"
	officialReleaseDownloadPrefix = "/wenyinos/picoclaw/releases/download/"
	officialReleaseAPIPrefix      = "/repos/wenyinos/picoclaw/"
)

var (
	maxReleaseArchiveBytes    int64 = 256 << 20 // 256 MiB
	maxExtractFiles                 = 512
	maxExtractSingleFileBytes int64 = 256 << 20 // 256 MiB
	maxExtractTotalBytes      int64 = 512 << 20 // 512 MiB
)

var officialReleaseHosts = map[string]struct{}{
	"api.github.com":                       {},
	"github.com":                           {},
	"objects.githubusercontent.com":        {},
	"release-assets.githubusercontent.com": {},
}

var releaseTagPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

type sourcePolicy struct {
	official     bool
	allowedHosts map[string]struct{}
}

func officialPolicy() sourcePolicy {
	hosts := make(map[string]struct{}, len(officialReleaseHosts))
	for host := range officialReleaseHosts {
		hosts[host] = struct{}{}
	}
	return sourcePolicy{official: true, allowedHosts: hosts}
}

func customSourcePolicy(extraHost string) sourcePolicy {
	hosts := make(map[string]struct{}, len(officialReleaseHosts)+1)
	for host := range officialReleaseHosts {
		hosts[host] = struct{}{}
	}
	if extraHost != "" {
		hosts[strings.ToLower(extraHost)] = struct{}{}
	}
	return sourcePolicy{official: false, allowedHosts: hosts}
}

func (p sourcePolicy) validateURL(rawURL string, asset bool) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("invalid update URL: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return fmt.Errorf("update URL must use HTTPS: %s", rawURL)
	}
	if u.User != nil {
		return fmt.Errorf("update URL must not contain user info")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return fmt.Errorf("update URL is missing host: %s", rawURL)
	}
	if port := u.Port(); port != "" && port != "443" {
		return fmt.Errorf("update URL uses untrusted port %q", port)
	}
	if _, ok := p.allowedHosts[host]; !ok {
		return fmt.Errorf("untrusted update host %q", host)
	}
	if p.official && asset {
		switch host {
		case "github.com":
			if !strings.HasPrefix(u.EscapedPath(), officialReleaseDownloadPrefix) {
				return fmt.Errorf("release asset URL is not from official repository")
			}
		case "api.github.com":
			if !strings.HasPrefix(u.EscapedPath(), officialReleaseAPIPrefix) {
				return fmt.Errorf("release asset URL is not from official repository")
			}
		}
	}
	return nil
}

func (p sourcePolicy) newHTTPClient(asset bool) *http.Client {
	base := httpClient
	return &http.Client{
		Transport: base.Transport,
		Jar:       base.Jar,
		Timeout:   base.Timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("stopped after 10 redirects")
			}
			if err := p.validateURL(req.URL.String(), asset); err != nil {
				return fmt.Errorf("redirect rejected: %w", err)
			}
			return nil
		},
	}
}

func getWithPolicy(policy sourcePolicy, rawURL string, asset bool) (*http.Response, error) {
	if err := policy.validateURL(rawURL, asset); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	return utils.DoRequestWithRetry(policy.newHTTPClient(asset), req)
}

// DownloadAndExtractRelease downloads an official release archive and verifies
// its checksum before extracting it to a temporary directory. It returns the
// extraction directory on success. If releaseURL is empty, the latest official
// release is used. platform/arch select the asset (e.g. "linux", "amd64").
func DownloadAndExtractRelease(releaseURL, platform, arch string) (string, error) {
	return downloadAndExtractRelease(releaseURL, platform, arch, false)
}

func downloadAndExtractRelease(releaseURL, platform, arch string, allowCustom bool) (string, error) {
	asset, policy, err := findReleaseAsset(releaseURL, platform, arch, allowCustom)
	if err != nil {
		return "", err
	}

	tmpPattern := "picoclaw-release-*"
	lbase := strings.ToLower(asset.Name)
	switch {
	case strings.HasSuffix(lbase, ".zip"):
		tmpPattern += ".zip"
	case strings.HasSuffix(lbase, ".tar.gz") || strings.HasSuffix(lbase, ".tgz"):
		tmpPattern += ".tar.gz"
	case strings.HasSuffix(lbase, ".tar"):
		tmpPattern += ".tar"
	default:
		tmpPattern += ".archive"
	}

	tmpFile, err := os.CreateTemp("", tmpPattern)
	if err != nil {
		return "", err
	}
	tmpPath := tmpFile.Name()
	removeTemp := true
	defer func() {
		if removeTemp {
			_ = os.Remove(tmpPath)
		}
	}()

	resp, err := getWithPolicy(policy, asset.URL, true)
	if err != nil {
		_ = tmpFile.Close()
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_ = tmpFile.Close()
		return "", fmt.Errorf("failed to download asset: status %d", resp.StatusCode)
	}

	// Stream download while computing SHA256 to avoid a second download.
	// Also show a simple progress line to stderr so users see activity.
	h := sha256.New()
	pw := &progressWriter{total: resp.ContentLength}
	mw := io.MultiWriter(tmpFile, h, pw)
	written, err := io.Copy(mw, io.LimitReader(resp.Body, maxReleaseArchiveBytes+1))
	if err != nil {
		_ = tmpFile.Close()
		return "", err
	}
	if written > maxReleaseArchiveBytes {
		_ = tmpFile.Close()
		return "", fmt.Errorf("release archive exceeds maximum size of %d bytes", maxReleaseArchiveBytes)
	}
	// ensure final progress line ends with newline
	pw.Finish()
	if err := tmpFile.Close(); err != nil {
		return "", err
	}

	if asset.Checksum == "" {
		return "", fmt.Errorf("no checksum found for asset %s", asset.Name)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, asset.Checksum) {
		return "", fmt.Errorf("checksum mismatch: got %s expected %s", got, asset.Checksum)
	}

	destDir, err := os.MkdirTemp("", "picoclaw-extract-*")
	if err != nil {
		return "", err
	}
	if err := extractArchive(tmpPath, destDir); err != nil {
		_ = os.RemoveAll(destDir)
		return "", err
	}

	// cleanup archive file; keep extracted contents
	_ = os.Remove(tmpPath)
	removeTemp = false
	return destDir, nil
}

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

// GetReleaseAPIURL returns the GitHub Releases API URL for the official owner.
// Non-official owners are rejected with an empty string.
func GetReleaseAPIURL(owner string) string {
	if !strings.EqualFold(owner, officialReleaseOwner) {
		return ""
	}
	return fmt.Sprintf(
		"https://api.github.com/repos/%s/%s/releases/latest",
		officialReleaseOwner,
		officialReleaseRepo,
	)
}

// GetProdReleaseAPIURL returns the production release API URL.
func GetProdReleaseAPIURL() string {
	return GetReleaseAPIURL(officialReleaseOwner)
}

// GetReleaseTagAPIURL returns the GitHub Releases API URL for a specific tag
// of the official repository. Non-official owners or invalid tags are rejected
// with an empty string.
func GetReleaseTagAPIURL(owner, tag string) string {
	if !strings.EqualFold(owner, officialReleaseOwner) || !releaseTagPattern.MatchString(tag) {
		return ""
	}
	return fmt.Sprintf(
		"https://api.github.com/repos/%s/%s/releases/tags/%s",
		officialReleaseOwner,
		officialReleaseRepo,
		tag,
	)
}

// GetNightlyReleaseAPIURL returns the nightly release API URL for the production repo.
func GetNightlyReleaseAPIURL() string {
	return GetReleaseTagAPIURL(officialReleaseOwner, "nightly")
}

type releaseJSONAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest"`
}

type releaseJSON struct {
	TagName string             `json:"tag_name"`
	Assets  []releaseJSONAsset `json:"assets"`
}

type releaseAssetInfo struct {
	URL      string
	Name     string
	Checksum string
}

func officialReleaseAPIURL(releaseURL string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(releaseURL))
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.User != nil {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", false
	}
	if port := u.Port(); port != "" && port != "443" {
		return "", false
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	path := strings.TrimSuffix(u.Path, "/")
	switch host {
	case "api.github.com":
		prefix := fmt.Sprintf("/repos/%s/%s/releases/", officialReleaseOwner, officialReleaseRepo)
		if path == prefix+"latest" {
			return GetProdReleaseAPIURL(), true
		}
		if strings.HasPrefix(path, prefix+"tags/") {
			tag := strings.TrimPrefix(path, prefix+"tags/")
			if releaseTagPattern.MatchString(tag) {
				return GetReleaseTagAPIURL(officialReleaseOwner, tag), true
			}
		}
	case "github.com":
		base := fmt.Sprintf("/%s/%s", officialReleaseOwner, officialReleaseRepo)
		if path == base || path == base+"/releases" || path == base+"/releases/latest" {
			return GetProdReleaseAPIURL(), true
		}
		if strings.HasPrefix(path, base+"/releases/tag/") {
			tag := strings.TrimPrefix(path, base+"/releases/tag/")
			if releaseTagPattern.MatchString(tag) {
				return GetReleaseTagAPIURL(officialReleaseOwner, tag), true
			}
		}
	}
	return "", false
}

func resolveReleaseSource(releaseURL string, allowCustom bool) (string, sourcePolicy, error) {
	if releaseURL == "" {
		return GetProdReleaseAPIURL(), officialPolicy(), nil
	}
	if apiURL, ok := officialReleaseAPIURL(releaseURL); ok {
		return apiURL, officialPolicy(), nil
	}
	if !allowCustom {
		return "", sourcePolicy{}, fmt.Errorf(
			"untrusted release source %q: only official %s/%s releases are allowed",
			releaseURL,
			officialReleaseOwner,
			officialReleaseRepo,
		)
	}
	if looksLikeDirectAssetURL(releaseURL) {
		return "", sourcePolicy{}, fmt.Errorf("no checksum found for asset %s", releaseURL)
	}
	u, err := url.Parse(strings.TrimSpace(releaseURL))
	if err != nil {
		return "", sourcePolicy{}, fmt.Errorf("invalid custom release source: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return "", sourcePolicy{}, fmt.Errorf("custom release source must use HTTPS")
	}
	if u.Hostname() == "" || u.User != nil {
		return "", sourcePolicy{}, fmt.Errorf("invalid custom release source host")
	}
	return u.String(), customSourcePolicy(u.Hostname()), nil
}

func isSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func parseReleaseDigest(raw string) (string, error) {
	d := strings.ToLower(strings.TrimSpace(raw))
	if d == "" {
		return "", nil
	}
	if strings.HasPrefix(d, "sha256:") {
		h := strings.TrimPrefix(d, "sha256:")
		if !isSHA256Hex(h) {
			return "", fmt.Errorf("invalid release digest %q", raw)
		}
		return h, nil
	}
	if isSHA256Hex(d) {
		return d, nil
	}
	return "", fmt.Errorf("unsupported release digest %q", raw)
}

func isChecksumAssetName(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "sha256") ||
		strings.Contains(n, "sha256sum") ||
		strings.Contains(n, "checksums") ||
		strings.HasSuffix(n, ".sha256") ||
		strings.HasSuffix(n, ".sha256sum")
}

func findChecksumAsset(assets []releaseJSONAsset, assetName string, policy sourcePolicy) (string, error) {
	for _, a := range assets {
		if !isChecksumAssetName(a.Name) {
			continue
		}
		if err := policy.validateURL(a.BrowserDownloadURL, true); err != nil {
			continue
		}
		resp, err := getWithPolicy(policy, a.BrowserDownloadURL, true)
		if err != nil {
			continue
		}
		bs, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			continue
		}
		if h, ok := findHashInChecksumContent(bs, assetName); ok {
			return h, nil
		}
	}
	return "", fmt.Errorf("no checksum found for asset %s", assetName)
}

func validatePlatformArch(platform, arch string) (string, []string, error) {
	platformTitles := map[string]string{
		"linux":   "Linux",
		"windows": "Windows",
		"darwin":  "Darwin",
		"freebsd": "FreeBSD",
		"netbsd":  "NetBSD",
	}
	archTokens := map[string][]string{
		"amd64":   {"x86_64"},
		"386":     {"i386"},
		"arm64":   {"arm64"},
		"arm":     {"armv7", "armv6"},
		"armv6":   {"armv6"},
		"armv7":   {"armv7"},
		"riscv64": {"riscv64"},
		"loong64": {"loong64"},
		"s390x":   {"s390x"},
	}
	p := strings.ToLower(strings.TrimSpace(platform))
	title, ok := platformTitles[p]
	if !ok {
		return "", nil, fmt.Errorf("unsupported platform %q", platform)
	}
	a := strings.ToLower(strings.TrimSpace(arch))
	switch a {
	case "x86_64", "x64":
		a = "amd64"
	case "aarch64":
		a = "arm64"
	case "i386":
		a = "386"
	}
	tokens, ok := archTokens[a]
	if !ok {
		return "", nil, fmt.Errorf("unsupported arch %q", arch)
	}
	return title, tokens, nil
}

func candidateReleaseAssetNames(platform, arch string) ([]string, error) {
	title, tokens, err := validatePlatformArch(platform, arch)
	if err != nil {
		return nil, err
	}
	ext := ".tar.gz"
	if strings.EqualFold(strings.TrimSpace(platform), "windows") {
		ext = ".zip"
	}
	names := make([]string, 0, len(tokens))
	for _, token := range tokens {
		names = append(names, "picoclaw_"+title+"_"+token+ext)
	}
	return names, nil
}

func findReleaseAsset(
	releaseURL, platform, arch string,
	allowCustom bool,
) (*releaseAssetInfo, sourcePolicy, error) {
	candidateNames, err := candidateReleaseAssetNames(platform, arch)
	if err != nil {
		return nil, sourcePolicy{}, err
	}
	apiURL, policy, err := resolveReleaseSource(releaseURL, allowCustom)
	if err != nil {
		return nil, sourcePolicy{}, err
	}

	resp, err := getWithPolicy(policy, apiURL, false)
	if err != nil {
		return nil, policy, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, policy, fmt.Errorf("failed to query releases: status %d", resp.StatusCode)
	}

	var data releaseJSON
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&data); err != nil {
		return nil, policy, err
	}

	var selected *releaseJSONAsset
	for _, name := range candidateNames {
		for i := range data.Assets {
			if data.Assets[i].Name == name {
				selected = &data.Assets[i]
				break
			}
		}
		if selected != nil {
			break
		}
	}
	if selected == nil {
		return nil, policy, fmt.Errorf("no release asset matching platform %q and arch %q", platform, arch)
	}
	if err := policy.validateURL(selected.BrowserDownloadURL, true); err != nil {
		return nil, policy, err
	}

	checksum, err := parseReleaseDigest(selected.Digest)
	if err != nil {
		return nil, policy, err
	}
	if checksum == "" {
		checksum, err = findChecksumAsset(data.Assets, selected.Name, policy)
		if err != nil {
			return nil, policy, err
		}
	}

	return &releaseAssetInfo{
		URL:      selected.BrowserDownloadURL,
		Name:     selected.Name,
		Checksum: checksum,
	}, policy, nil
}

func looksLikeDirectAssetURL(u string) bool {
	if u == "" {
		return false
	}
	lower := strings.ToLower(u)
	if strings.HasSuffix(lower, ".zip") ||
		strings.HasSuffix(lower, ".tar.gz") ||
		strings.HasSuffix(lower, ".tgz") ||
		strings.HasSuffix(lower, ".tar") {
		return true
	}
	if strings.Contains(lower, "/releases/download/") {
		return true
	}
	return false
}

// findHashInChecksumContent locates the 64-hex SHA256 for assetName in a
// checksum manifest. It requires an exact filename match on a line.
func findHashInChecksumContent(bs []byte, assetName string) (string, bool) {
	target := strings.ToLower(filepath.Base(assetName))
	for _, line := range strings.Split(string(bs), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		hash := strings.ToLower(fields[0])
		name := strings.TrimPrefix(strings.ToLower(fields[1]), "*")
		if strings.ToLower(filepath.Base(name)) == target && isSHA256Hex(hash) {
			return hash, true
		}
	}
	return "", false
}

// progressWriter implements io.Writer and prints a simple progress
// line to stderr while bytes are written. It is intended to be used
// as one writer in an io.MultiWriter so we can stream-to-disk, compute
// the sha256, and update the progress display in a single pass.
type progressWriter struct {
	total   int64
	written int64
	last    time.Time
}

func (pw *progressWriter) Write(p []byte) (int, error) {
	n := len(p)
	pw.written += int64(n)
	now := time.Now()
	if pw.last.IsZero() || now.Sub(pw.last) >= 200*time.Millisecond || (pw.total > 0 && pw.written == pw.total) {
		pw.print()
		pw.last = now
	}
	return n, nil
}

func (pw *progressWriter) print() {
	if pw.total > 0 {
		pct := float64(pw.written) * 100.0 / float64(pw.total)
		fmt.Fprintf(os.Stderr, "\rDownloading: %s / %s (%.1f%%)", humanBytes(pw.written), humanBytes(pw.total), pct)
	} else {
		fmt.Fprintf(os.Stderr, "\rDownloading: %s", humanBytes(pw.written))
	}
}

func (pw *progressWriter) Finish() {
	pw.print()
	fmt.Fprintln(os.Stderr, "")
}

func humanBytes(n int64) string {
	f := float64(n)
	const (
		KB = 1024.0
		MB = KB * 1024.0
		GB = MB * 1024.0
	)
	switch {
	case f >= GB:
		return fmt.Sprintf("%.2f GB", f/GB)
	case f >= MB:
		return fmt.Sprintf("%.2f MB", f/MB)
	case f >= KB:
		return fmt.Sprintf("%.2f KB", f/KB)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func extractArchive(archivePath, destDir string) error {
	lower := strings.ToLower(archivePath)
	if strings.HasSuffix(lower, ".zip") {
		return extractZip(archivePath, destDir)
	}
	// treat .tar.gz and .tgz as gzip+tar
	if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") {
		return extractTarGz(archivePath, destDir)
	}
	if strings.HasSuffix(lower, ".tar") {
		return extractTar(archivePath, destDir)
	}
	// fallback: try tar.gz
	return extractTarGz(archivePath, destDir)
}

func copyWithExtractLimits(dst io.Writer, src io.Reader, totalBytes *int64, name string) error {
	remaining := maxExtractTotalBytes - *totalBytes
	if remaining < 0 {
		return fmt.Errorf("extracted archive exceeds maximum total size of %d bytes", maxExtractTotalBytes)
	}
	limit := maxExtractSingleFileBytes
	if remaining < limit {
		limit = remaining
	}
	written, err := io.Copy(dst, io.LimitReader(src, limit+1))
	if err != nil {
		return err
	}
	if written > maxExtractSingleFileBytes {
		return fmt.Errorf("archive entry %q exceeds maximum file size of %d bytes", name, maxExtractSingleFileBytes)
	}
	if *totalBytes+written > maxExtractTotalBytes {
		return fmt.Errorf("extracted archive exceeds maximum total size of %d bytes", maxExtractTotalBytes)
	}
	*totalBytes += written
	return nil
}

func extractZip(archivePath, destDir string) error {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer r.Close()
	destClean := filepath.Clean(destDir)
	var fileCount int
	var totalBytes int64
	for _, f := range r.File {
		fileCount++
		if fileCount > maxExtractFiles {
			return fmt.Errorf("archive exceeds maximum file count of %d", maxExtractFiles)
		}
		target := filepath.Clean(filepath.Join(destClean, f.Name))
		if !strings.HasPrefix(target, destClean+string(os.PathSeparator)) && target != destClean {
			return fmt.Errorf("path traversal detected: %s", f.Name)
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink entry rejected in zip: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := (f.Mode() & 0o777) | 0o600
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
		if err != nil {
			_ = rc.Close()
			return err
		}
		if err := copyWithExtractLimits(out, rc, &totalBytes, f.Name); err != nil {
			_ = rc.Close()
			_ = out.Close()
			return err
		}
		if err := rc.Close(); err != nil {
			_ = out.Close()
			return fmt.Errorf("close zip entry reader: %w", err)
		}
		if err := out.Close(); err != nil {
			return fmt.Errorf("close extracted file %q: %w", target, err)
		}
	}
	return nil
}

func extractTarGz(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gzr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gzr.Close()
	tr := tar.NewReader(gzr)
	return extractTarFromReader(tr, destDir)
}

func extractTar(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	tr := tar.NewReader(f)
	return extractTarFromReader(tr, destDir)
}

// extractTarFromReader contains logic common to extracting entries from a
// tar.Reader and is used by both extractTarGz and extractTar to avoid
// duplicated code (golangci-lint: dupl).
func extractTarFromReader(tr *tar.Reader, destDir string) error {
	destClean := filepath.Clean(destDir)
	var fileCount int
	var totalBytes int64
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		fileCount++
		if fileCount > maxExtractFiles {
			return fmt.Errorf("archive exceeds maximum file count of %d", maxExtractFiles)
		}
		target := filepath.Clean(filepath.Join(destClean, hdr.Name))
		if !strings.HasPrefix(target, destClean+string(os.PathSeparator)) && target != destClean {
			return fmt.Errorf("path traversal detected: %s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeSymlink, tar.TypeLink:
			return fmt.Errorf("link entry rejected in tar: %s", hdr.Name)
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := (os.FileMode(hdr.Mode) & 0o777) | 0o600
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			if err := copyWithExtractLimits(out, tr, &totalBytes, hdr.Name); err != nil {
				_ = out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return fmt.Errorf("close extracted file %q: %w", target, err)
			}
		}
	}
	return nil
}

func findBinaryInDir(dir, programName string) (string, error) {
	wanted := []string{programName}
	if runtime.GOOS == "windows" {
		wanted = append([]string{programName + ".exe"}, wanted...)
	} else {
		// also accept programs with .exe in archives targeting windows
		wanted = append(wanted, programName+".exe")
	}

	var found string
	if err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return infoErr
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		base := filepath.Base(p)
		for _, w := range wanted {
			if base == w {
				if found != "" {
					return fmt.Errorf("multiple binaries named %q found in archive", programName)
				}
				found = p
				return nil
			}
		}
		return nil
	}); err != nil {
		return "", err
	}
	if found == "" {
		return "", fmt.Errorf("binary %q not found in archive", programName)
	}
	return found, nil
}

// NewUpdateCommand returns a cobra command that triggers UpdateSelfFromRelease.
func NewUpdateCommand(binaryName string) *cobra.Command {
	var urlStr, platform, arch string
	var allowCustomSource bool
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Check and apply updates from official GitHub releases",
		RunE: func(cmd *cobra.Command, args []string) error {
			if platform == "" {
				platform = runtime.GOOS
			}
			if arch == "" {
				arch = runtime.GOARCH
			}
			fmt.Printf("Current version: %s\n", config.FormatVersion())
			var err error
			if urlStr == "" {
				err = UpdateSelfFromRelease("", platform, arch, binaryName)
			} else if _, ok := officialReleaseAPIURL(urlStr); ok {
				err = UpdateSelfFromRelease(urlStr, platform, arch, binaryName)
			} else {
				if !allowCustomSource {
					return fmt.Errorf(
						"refusing to update from custom source %q without --allow-custom-source",
						urlStr,
					)
				}
				err = UpdateSelfFromCustomSource(urlStr, platform, arch, binaryName)
			}
			if err != nil {
				return err
			}
			fmt.Println("Update applied; restart to use the new version.")
			return nil
		},
	}
	cmd.Flags().StringVarP(&urlStr, "url", "u", "",
		"Official release URL or release page (custom sources require --allow-custom-source)")
	cmd.Flags().BoolVar(&allowCustomSource, "allow-custom-source", false,
		"Explicitly allow a non-official HTTPS update source (checksum is still required)")
	cmd.Flags().StringVar(&platform, "platform", "", "Target platform (default: runtime.GOOS)")
	cmd.Flags().StringVar(&arch, "arch", "", "Target arch (default: runtime.GOARCH)")
	return cmd
}
