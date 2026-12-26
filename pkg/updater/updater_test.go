package updater

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// matchesMagic checks whether the file at path looks like a platform binary
// by inspecting magic bytes (ELF for linux, MZ for windows).
func matchesMagic(path, platform string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	buf := make([]byte, 4)
	n, err := f.Read(buf)
	if err != nil && err != io.EOF {
		return false, err
	}
	if n >= 4 && buf[0] == 0x7f && buf[1] == 'E' && buf[2] == 'L' && buf[3] == 'F' {
		return strings.Contains(platform, "linux"), nil
	}
	if n >= 2 && buf[0] == 'M' && buf[1] == 'Z' {
		return strings.Contains(platform, "windows"), nil
	}
	return false, nil
}

const testReleaseAPIPath = "/repos/wenyinos/picoclaw/releases/latest"

var testReleaseAPIURL = GetProdReleaseAPIURL()

func officialAssetPath(name string) string {
	return officialReleaseDownloadPrefix + "v1.2.3/" + name
}

func officialAssetURL(name string) string {
	return "https://github.com" + officialAssetPath(name)
}

type rewriteTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (rt *rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	u := *clone.URL
	u.Scheme = rt.target.Scheme
	u.Host = rt.target.Host
	clone.URL = &u
	clone.Host = rt.target.Host
	return rt.base.RoundTrip(clone)
}

func withTestServerClient(t *testing.T, server *httptest.Server) {
	t.Helper()
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse test server URL: %v", err)
	}
	origClient := httpClient
	httpClient = &http.Client{
		Transport: &rewriteTransport{target: target, base: http.DefaultTransport},
		Timeout:   5 * time.Second,
	}
	t.Cleanup(func() {
		httpClient = origClient
	})
}

func releasePayload(name string, archive []byte) releaseJSON {
	sum := sha256.Sum256(archive)
	return releaseJSON{
		TagName: "v1.2.3",
		Assets: []releaseJSONAsset{
			{
				Name:               name,
				BrowserDownloadURL: officialAssetURL(name),
				Digest:             "sha256:" + hex.EncodeToString(sum[:]),
			},
		},
	}
}

func newReleaseServer(payload releaseJSON, handlers map[string]http.HandlerFunc) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == testReleaseAPIPath {
			writeReleasePayload(w, payload)
			return
		}
		if h, ok := handlers[r.URL.Path]; ok {
			h(w, r)
			return
		}
		http.NotFound(w, r)
	}))
}

func staticHandler(body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(body)
	}
}

func writeOldTarget(t *testing.T) string {
	t.Helper()
	target := filepath.Join(t.TempDir(), "picoclaw")
	if err := os.WriteFile(target, []byte("old binary content"), 0o755); err != nil {
		t.Fatalf("write old target: %v", err)
	}
	return target
}

func assertTargetContent(t *testing.T, target, want string) {
	t.Helper()
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read target: %v", err)
	}
	if string(got) != want {
		t.Fatalf("target content = %q, want %q", string(got), want)
	}
}

// TestDownloadAndExtractRelease_IntegrationLatestRelease downloads the latest
// public release for a single platform as an opt-in smoke test.
func TestDownloadAndExtractRelease_IntegrationLatestRelease(t *testing.T) {
	if os.Getenv("PICOCLAW_INTEGRATION_TESTS") == "" {
		t.Skip("skipping integration test (set PICOCLAW_INTEGRATION_TESTS=1 to enable)")
	}
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	const platform = "linux"
	const arch = "amd64"
	apiURL := GetProdReleaseAPIURL()
	asset, _, err := findReleaseAsset(apiURL, platform, arch, false)
	if err != nil {
		t.Fatalf("findReleaseAsset failed for %s/%s: %v", platform, arch, err)
	}
	t.Logf("asset URL: %s checksum: %s", asset.URL, asset.Checksum)

	dir, err := DownloadAndExtractRelease(apiURL, platform, arch)
	if err != nil {
		t.Fatalf("DownloadAndExtractRelease failed for %s/%s: %v", platform, arch, err)
	}
	defer os.RemoveAll(dir)

	var found bool
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() < 64 {
			return nil
		}
		ok, err := matchesMagic(path, platform)
		if err != nil {
			return err
		}
		if ok {
			found = true
			t.Logf("found artifact: %s (size=%d)", path, info.Size())
		}
		return nil
	})
	if !found {
		t.Fatalf("no binary-like artifact found for %s/%s", platform, arch)
	}
}

func TestFindReleaseAsset_SelectsStrictOfficialAsset(t *testing.T) {
	payload := releaseJSON{
		TagName: "v1.2.3",
		Assets: []releaseJSONAsset{
			{
				Name:               "picoclaw_Linux_x86_64.tar.gz",
				BrowserDownloadURL: officialAssetURL("picoclaw_Linux_x86_64.tar.gz"),
				Digest:             "sha256:" + strings.Repeat("2", 64),
			},
			{
				Name:               "picoclaw_Linux_x86_64.zip",
				BrowserDownloadURL: officialAssetURL("picoclaw_Linux_x86_64.zip"),
				Digest:             "sha256:" + strings.Repeat("1", 64),
			},
			{
				Name:               "picoclaw_Linux_x86_64_custom.tar.gz",
				BrowserDownloadURL: officialAssetURL("picoclaw_Linux_x86_64_custom.tar.gz"),
				Digest:             "sha256:" + strings.Repeat("9", 64),
			},
			{
				Name:               "picoclaw_Windows_x86_64.zip",
				BrowserDownloadURL: officialAssetURL("picoclaw_Windows_x86_64.zip"),
				Digest:             "sha256:" + strings.Repeat("3", 64),
			},
			{
				Name:               "picoclaw_Windows_arm64.zip",
				BrowserDownloadURL: officialAssetURL("picoclaw_Windows_arm64.zip"),
				Digest:             "sha256:" + strings.Repeat("4", 64),
			},
		},
	}
	server := newReleaseServer(payload, nil)
	defer server.Close()
	withTestServerClient(t, server)

	tests := []struct {
		name         string
		platform     string
		arch         string
		wantURL      string
		wantChecksum string
	}{
		{
			name:         "linux amd64 uses exact tar.gz",
			platform:     "linux",
			arch:         "amd64",
			wantURL:      officialAssetURL("picoclaw_Linux_x86_64.tar.gz"),
			wantChecksum: strings.Repeat("2", 64),
		},
		{
			name:         "windows amd64 uses exact x86_64 zip",
			platform:     "windows",
			arch:         "amd64",
			wantURL:      officialAssetURL("picoclaw_Windows_x86_64.zip"),
			wantChecksum: strings.Repeat("3", 64),
		},
		{
			name:         "windows arm64 uses exact arm64 zip",
			platform:     "windows",
			arch:         "arm64",
			wantURL:      officialAssetURL("picoclaw_Windows_arm64.zip"),
			wantChecksum: strings.Repeat("4", 64),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			asset, _, err := findReleaseAsset(testReleaseAPIURL, tc.platform, tc.arch, false)
			if err != nil {
				t.Fatalf("findReleaseAsset(%q, %q) error: %v", tc.platform, tc.arch, err)
			}
			if asset.URL != tc.wantURL {
				t.Fatalf("assetURL = %q, want %q", asset.URL, tc.wantURL)
			}
			if asset.Checksum != tc.wantChecksum {
				t.Fatalf("checksum = %q, want %q", asset.Checksum, tc.wantChecksum)
			}
		})
	}

	t.Run("unknown platform is rejected", func(t *testing.T) {
		if _, _, err := findReleaseAsset(testReleaseAPIURL, "plan9", "amd64", false); err == nil {
			t.Fatal("expected unsupported platform error")
		}
	})
	t.Run("unknown arch is rejected", func(t *testing.T) {
		if _, _, err := findReleaseAsset(testReleaseAPIURL, "linux", "mips", false); err == nil {
			t.Fatal("expected unsupported arch error")
		}
	})
}

func TestFindReleaseAsset_RejectsSimilarAssetName(t *testing.T) {
	payload := releaseJSON{
		TagName: "v1.2.3",
		Assets: []releaseJSONAsset{
			{
				Name:               "picoclaw_Linux_x86_64_custom.tar.gz",
				BrowserDownloadURL: officialAssetURL("picoclaw_Linux_x86_64_custom.tar.gz"),
				Digest:             "sha256:" + strings.Repeat("9", 64),
			},
		},
	}
	server := newReleaseServer(payload, nil)
	defer server.Close()
	withTestServerClient(t, server)

	if _, _, err := findReleaseAsset(testReleaseAPIURL, "linux", "amd64", false); err == nil {
		t.Fatal("expected error for non-matching asset name")
	}
}

func TestFindReleaseAsset_UsesChecksumAssetWhenDigestMissing(t *testing.T) {
	const checksum = "77b564f36da6d1e02169d0ecc837728eecb9ef983c317d9186ac9651798b924c"
	payload := releaseJSON{
		TagName: "v1.2.3",
		Assets: []releaseJSONAsset{
			{
				Name:               "picoclaw_Windows_x86_64.zip",
				BrowserDownloadURL: officialAssetURL("picoclaw_Windows_x86_64.zip"),
			},
			{
				Name:               "checksums.txt",
				BrowserDownloadURL: officialAssetURL("checksums.txt"),
			},
		},
	}
	server := newReleaseServer(payload, map[string]http.HandlerFunc{
		officialAssetPath("checksums.txt"): staticHandler([]byte(
			strings.Repeat("a", 64) + "  other.zip\n" +
				checksum + "  picoclaw_Windows_x86_64.zip\n",
		)),
	})
	defer server.Close()
	withTestServerClient(t, server)

	asset, _, err := findReleaseAsset(testReleaseAPIURL, "windows", "amd64", false)
	if err != nil {
		t.Fatalf("findReleaseAsset returned error: %v", err)
	}
	if asset.URL != officialAssetURL("picoclaw_Windows_x86_64.zip") {
		t.Fatalf("assetURL = %q", asset.URL)
	}
	if asset.Checksum != checksum {
		t.Fatalf("checksum = %q, want %q", asset.Checksum, checksum)
	}
}

func TestResolveReleaseSource_OfficialOnlyByDefault(t *testing.T) {
	valid := map[string]string{
		"": GetProdReleaseAPIURL(),
		"https://api.github.com/repos/wenyinos/picoclaw/releases/latest":       GetProdReleaseAPIURL(),
		"https://api.github.com/repos/wenyinos/picoclaw/releases/tags/nightly": GetNightlyReleaseAPIURL(),
		"https://github.com/wenyinos/picoclaw/releases/latest":                 GetProdReleaseAPIURL(),
		"https://github.com/wenyinos/picoclaw/releases/tag/v1.2.3": GetReleaseTagAPIURL(
			"wenyinos",
			"v1.2.3",
		),
		"https://github.com/wenyinos/picoclaw": GetProdReleaseAPIURL(),
		"https://github.com/wenyinos/picoclaw/releases/tag/v1.2.3-nightly.1": GetReleaseTagAPIURL(
			"wenyinos",
			"v1.2.3-nightly.1",
		),
	}
	for input, want := range valid {
		got, policy, err := resolveReleaseSource(input, false)
		if err != nil {
			t.Fatalf("resolveReleaseSource(%q) error: %v", input, err)
		}
		if got != want {
			t.Fatalf("resolveReleaseSource(%q) = %q, want %q", input, got, want)
		}
		if !policy.official {
			t.Fatalf("resolveReleaseSource(%q) should use official policy", input)
		}
	}

	invalid := []string{
		"http://api.github.com/repos/wenyinos/picoclaw/releases/latest",
		"http://github.com/wenyinos/picoclaw/releases/latest",
		"https://api.github.com/repos/evil/picoclaw/releases/latest",
		"https://api.github.com/repos/sipeed/evil/releases/latest",
		"https://github.com/evil/picoclaw/releases/latest",
		"https://github.com/wenyinos/picoclaw-fork/releases/latest",
		"https://evil.example/repos/wenyinos/picoclaw/releases/latest",
		"https://api.github.com.evil.example/repos/wenyinos/picoclaw/releases/latest",
		"https://api.github.com/repos/wenyinos/picoclaw/releases/tags/bad/tag",
		"https://api.github.com:8443/repos/wenyinos/picoclaw/releases/latest",
		"https://api.github.com/repos/wenyinos/picoclaw/releases/latest?next=https://evil.example",
		"ftp://github.com/wenyinos/picoclaw/releases/latest",
	}
	for _, input := range invalid {
		if _, _, err := resolveReleaseSource(input, false); err == nil {
			t.Fatalf("resolveReleaseSource(%q) unexpectedly succeeded", input)
		}
	}

	if _, _, err := resolveReleaseSource("https://release.example/payload.json", false); err == nil {
		t.Fatal("custom source should require explicit authorization")
	}
	if _, _, err := resolveReleaseSource("http://release.example/payload.json", true); err == nil {
		t.Fatal("custom source must still require HTTPS")
	}
	got, policy, err := resolveReleaseSource("https://release.example/payload.json", true)
	if err != nil {
		t.Fatalf("custom source with explicit authorization error: %v", err)
	}
	if got != "https://release.example/payload.json" || policy.official {
		t.Fatalf("custom source resolved to %q official=%v", got, policy.official)
	}
}

func TestFindReleaseAsset_RejectsUntrustedAssetURL(t *testing.T) {
	cases := []struct {
		name    string
		assetID string
	}{
		{name: "http downgrade", assetID: "http://github.com" + officialAssetPath("picoclaw_Linux_x86_64.tar.gz")},
		{name: "untrusted host", assetID: "https://evil.example/picoclaw_Linux_x86_64.tar.gz"},
		{
			name:    "official host wrong repo",
			assetID: "https://github.com/evil/picoclaw/releases/download/v1.2.3/picoclaw_Linux_x86_64.tar.gz",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := releaseJSON{
				TagName: "v1.2.3",
				Assets: []releaseJSONAsset{
					{
						Name:               "picoclaw_Linux_x86_64.tar.gz",
						BrowserDownloadURL: tc.assetID,
						Digest:             "sha256:" + strings.Repeat("2", 64),
					},
				},
			}
			server := newReleaseServer(payload, nil)
			defer server.Close()
			withTestServerClient(t, server)

			if _, _, err := findReleaseAsset(testReleaseAPIURL, "linux", "amd64", false); err == nil {
				t.Fatal("expected untrusted asset URL error")
			}
		})
	}
}

func TestUpdateSelf_AppliesRelease(t *testing.T) {
	archive := buildTestTarGz(t, map[string]string{
		"picoclaw_Linux_x86_64/picoclaw": "new binary content",
	})
	assetName := "picoclaw_Linux_x86_64.tar.gz"
	payload := releasePayload(assetName, archive)
	server := newReleaseServer(payload, map[string]http.HandlerFunc{
		officialAssetPath(assetName): staticHandler(archive),
	})
	defer server.Close()
	withTestServerClient(t, server)

	target := writeOldTarget(t)
	if err := updateSelfFromRelease(testReleaseAPIURL, "linux", "amd64", "picoclaw", false, target); err != nil {
		t.Fatalf("updateSelfFromRelease returned error: %v", err)
	}
	assertTargetContent(t, target, "new binary content")
}

func TestDownloadAndExtractRelease_RetriesTransientAssetFailure(t *testing.T) {
	zipContent := buildTestZip(t, map[string]string{
		"picoclaw.exe": "test windows binary payload",
	})
	assetName := "picoclaw_Windows_x86_64.zip"
	payload := releasePayload(assetName, zipContent)

	var assetAttempts int
	server := newReleaseServer(payload, map[string]http.HandlerFunc{
		officialAssetPath(assetName): func(w http.ResponseWriter, _ *http.Request) {
			assetAttempts++
			if assetAttempts == 1 {
				w.WriteHeader(http.StatusGatewayTimeout)
				return
			}
			_, _ = w.Write(zipContent)
		},
	})
	defer server.Close()
	withTestServerClient(t, server)

	dir, err := DownloadAndExtractRelease(testReleaseAPIURL, "windows", "amd64")
	if err != nil {
		t.Fatalf("DownloadAndExtractRelease returned error: %v", err)
	}
	defer os.RemoveAll(dir)

	if assetAttempts != 2 {
		t.Fatalf("asset attempts = %d, want 2", assetAttempts)
	}
	bs, err := os.ReadFile(filepath.Join(dir, "picoclaw.exe"))
	if err != nil {
		t.Fatalf("ReadFile extracted asset: %v", err)
	}
	if got := string(bs); got != "test windows binary payload" {
		t.Fatalf("extracted content = %q, want %q", got, "test windows binary payload")
	}
}

func TestUpdateSelf_RejectsUntrustedReleasesAndKeepsOldBinary(t *testing.T) {
	archive := buildTestTarGz(t, map[string]string{
		"picoclaw_Linux_x86_64/picoclaw": "new binary content",
	})
	assetName := "picoclaw_Linux_x86_64.tar.gz"
	validPayload := releasePayload(assetName, archive)

	t.Run("forged digest", func(t *testing.T) {
		payload := releasePayload(assetName, archive)
		payload.Assets[0].Digest = "sha256:" + strings.Repeat("0", 64)
		server := newReleaseServer(payload, map[string]http.HandlerFunc{
			officialAssetPath(assetName): staticHandler(archive),
		})
		defer server.Close()
		withTestServerClient(t, server)

		target := writeOldTarget(t)
		err := updateSelfFromRelease(testReleaseAPIURL, "linux", "amd64", "picoclaw", false, target)
		if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
			t.Fatalf("expected checksum mismatch, got %v", err)
		}
		assertTargetContent(t, target, "old binary content")
	})

	t.Run("forged checksum manifest", func(t *testing.T) {
		payload := releasePayload(assetName, archive)
		payload.Assets[0].Digest = ""
		payload.Assets = append(payload.Assets, releaseJSONAsset{
			Name:               "checksums.txt",
			BrowserDownloadURL: officialAssetURL("checksums.txt"),
		})
		server := newReleaseServer(payload, map[string]http.HandlerFunc{
			officialAssetPath("checksums.txt"): staticHandler([]byte(
				strings.Repeat("0", 64) + "  " + assetName + "\n",
			)),
			officialAssetPath(assetName): staticHandler(archive),
		})
		defer server.Close()
		withTestServerClient(t, server)

		target := writeOldTarget(t)
		err := updateSelfFromRelease(testReleaseAPIURL, "linux", "amd64", "picoclaw", false, target)
		if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
			t.Fatalf("expected checksum mismatch, got %v", err)
		}
		assertTargetContent(t, target, "old binary content")
	})

	t.Run("release applies without extra assets", func(t *testing.T) {
		payload := releasePayload(assetName, archive)
		payload.Assets = payload.Assets[:1]
		server := newReleaseServer(payload, map[string]http.HandlerFunc{
			officialAssetPath(assetName): staticHandler(archive),
		})
		defer server.Close()
		withTestServerClient(t, server)

		target := writeOldTarget(t)
		err := updateSelfFromRelease(testReleaseAPIURL, "linux", "amd64", "picoclaw", false, target)
		if err != nil {
			t.Fatalf("release should apply without extra assets: %v", err)
		}
		assertTargetContent(t, target, "new binary content")
	})

	t.Run("wrong binary in archive", func(t *testing.T) {
		wrongArchive := buildTestTarGz(t, map[string]string{
			"picoclaw_Linux_x86_64/other": "new binary content",
		})
		payload := releasePayload(assetName, wrongArchive)
		server := newReleaseServer(payload, map[string]http.HandlerFunc{
			officialAssetPath(assetName): staticHandler(wrongArchive),
		})
		defer server.Close()
		withTestServerClient(t, server)

		target := writeOldTarget(t)
		err := updateSelfFromRelease(testReleaseAPIURL, "linux", "amd64", "picoclaw", false, target)
		if err == nil || !strings.Contains(err.Error(), "not found in archive") {
			t.Fatalf("expected wrong binary error, got %v", err)
		}
		assertTargetContent(t, target, "old binary content")
	})

	t.Run("wrong platform or arch", func(t *testing.T) {
		server := newReleaseServer(validPayload, map[string]http.HandlerFunc{
			officialAssetPath(assetName): staticHandler(archive),
		})
		defer server.Close()
		withTestServerClient(t, server)

		target := writeOldTarget(t)
		err := updateSelfFromRelease(testReleaseAPIURL, "linux", "mips", "picoclaw", false, target)
		if err == nil || !strings.Contains(err.Error(), "unsupported arch") {
			t.Fatalf("expected unsupported arch error, got %v", err)
		}
		assertTargetContent(t, target, "old binary content")

		err = updateSelfFromRelease(testReleaseAPIURL, "windows", "amd64", "picoclaw", false, target)
		if err == nil || !strings.Contains(err.Error(), "no release asset matching") {
			t.Fatalf("expected missing platform asset error, got %v", err)
		}
		assertTargetContent(t, target, "old binary content")
	})

	t.Run("wrong binary name request", func(t *testing.T) {
		target := writeOldTarget(t)
		err := updateSelfFromRelease(testReleaseAPIURL, "linux", "amd64", "other-binary", false, target)
		if err == nil || !strings.Contains(err.Error(), "unsupported update binary") {
			t.Fatalf("expected unsupported binary error, got %v", err)
		}
		assertTargetContent(t, target, "old binary content")
	})

	t.Run("http downgrade release url", func(t *testing.T) {
		target := writeOldTarget(t)
		err := updateSelfFromRelease(
			"http://api.github.com"+testReleaseAPIPath,
			"linux",
			"amd64",
			"picoclaw",
			false,
			target,
		)
		if err == nil || !strings.Contains(err.Error(), "untrusted release source") {
			t.Fatalf("expected untrusted source error, got %v", err)
		}
		assertTargetContent(t, target, "old binary content")
	})

	t.Run("untrusted repository release url", func(t *testing.T) {
		target := writeOldTarget(t)
		err := updateSelfFromRelease(
			"https://api.github.com/repos/evil/picoclaw/releases/latest",
			"linux", "amd64", "picoclaw", false, target,
		)
		if err == nil || !strings.Contains(err.Error(), "untrusted release source") {
			t.Fatalf("expected untrusted source error, got %v", err)
		}
		assertTargetContent(t, target, "old binary content")
	})
}

func TestDownloadAndExtractRelease_RejectsCrossHostRedirect(t *testing.T) {
	archive := buildTestTarGz(t, map[string]string{
		"picoclaw_Linux_x86_64/picoclaw": "new binary content",
	})
	assetName := "picoclaw_Linux_x86_64.tar.gz"
	payload := releasePayload(assetName, archive)
	server := newReleaseServer(payload, map[string]http.HandlerFunc{
		officialAssetPath(assetName): func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://evil.example/payload.tar.gz", http.StatusFound)
		},
	})
	defer server.Close()
	withTestServerClient(t, server)

	target := writeOldTarget(t)
	err := updateSelfFromRelease(testReleaseAPIURL, "linux", "amd64", "picoclaw", false, target)
	if err == nil || !strings.Contains(err.Error(), "redirect rejected") {
		t.Fatalf("expected redirect rejection, got %v", err)
	}
	assertTargetContent(t, target, "old binary content")
}

func TestUpdateSelfChannel_RejectsUnknownChannel(t *testing.T) {
	if err := UpdateSelfChannel("beta", "picoclaw"); err == nil {
		t.Fatal("expected unsupported update channel error")
	}
	if got := GetReleaseAPIURL("evil"); got != "" {
		t.Fatalf("GetReleaseAPIURL(evil) = %q, want empty", got)
	}
	if got := GetReleaseTagAPIURL("evil", "v1"); got != "" {
		t.Fatalf("GetReleaseTagAPIURL(evil) = %q, want empty", got)
	}
	if got := GetReleaseTagAPIURL("wenyinos", "../bad"); got != "" {
		t.Fatalf("GetReleaseTagAPIURL(bad tag) = %q, want empty", got)
	}
}

func buildTestZip(t *testing.T, files map[string]string) []byte {
	t.Helper()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("Create zip entry %q: %v", name, err)
		}
		if _, err := io.WriteString(w, content); err != nil {
			t.Fatalf("Write zip entry %q: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("Close zip writer: %v", err)
	}
	return buf.Bytes()
}

func buildTestTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()

	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)

	for name, content := range files {
		if err := tw.WriteHeader(&tar.Header{
			Name: name,
			Mode: 0o755,
			Size: int64(len(content)),
		}); err != nil {
			t.Fatalf("Write tar header %q: %v", name, err)
		}
		if _, err := io.WriteString(tw, content); err != nil {
			t.Fatalf("Write tar entry %q: %v", name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("Close tar writer: %v", err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatalf("Close gzip writer: %v", err)
	}
	return buf.Bytes()
}

func writeReleasePayload(w http.ResponseWriter, payload releaseJSON) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}

func withExtractLimits(t *testing.T, maxFiles int, maxSingle, maxTotal int64) {
	t.Helper()
	origFiles := maxExtractFiles
	origSingle := maxExtractSingleFileBytes
	origTotal := maxExtractTotalBytes
	maxExtractFiles = maxFiles
	maxExtractSingleFileBytes = maxSingle
	maxExtractTotalBytes = maxTotal
	t.Cleanup(func() {
		maxExtractFiles = origFiles
		maxExtractSingleFileBytes = origSingle
		maxExtractTotalBytes = origTotal
	})
}

func TestDownloadAndExtractRelease_RejectsOversizedArchive(t *testing.T) {
	origMax := maxReleaseArchiveBytes
	maxReleaseArchiveBytes = 1024
	t.Cleanup(func() { maxReleaseArchiveBytes = origMax })

	raw := make([]byte, 2048)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	archive := buildTestTarGz(t, map[string]string{
		"picoclaw_Linux_x86_64/picoclaw": string(raw),
	})
	if int64(len(archive)) <= maxReleaseArchiveBytes {
		t.Fatalf("test archive size %d must exceed limit %d", len(archive), maxReleaseArchiveBytes)
	}
	assetName := "picoclaw_Linux_x86_64.tar.gz"
	payload := releasePayload(assetName, archive)
	server := newReleaseServer(payload, map[string]http.HandlerFunc{
		officialAssetPath(assetName): staticHandler(archive),
	})
	defer server.Close()
	withTestServerClient(t, server)

	if _, err := DownloadAndExtractRelease(testReleaseAPIURL, "linux", "amd64"); err == nil ||
		!strings.Contains(err.Error(), "exceeds maximum size") {
		t.Fatalf("expected oversized archive error, got %v", err)
	}
}

func TestDownloadAndExtractRelease_RejectsAssetRedirectToNonOfficialPath(t *testing.T) {
	archive := buildTestTarGz(t, map[string]string{
		"picoclaw_Linux_x86_64/picoclaw": "new binary content",
	})
	assetName := "picoclaw_Linux_x86_64.tar.gz"
	payload := releasePayload(assetName, archive)
	server := newReleaseServer(payload, map[string]http.HandlerFunc{
		officialAssetPath(assetName): func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(
				w,
				r,
				"https://github.com/evil/picoclaw/releases/download/v1.2.3/"+assetName,
				http.StatusFound,
			)
		},
	})
	defer server.Close()
	withTestServerClient(t, server)

	target := writeOldTarget(t)
	err := updateSelfFromRelease(testReleaseAPIURL, "linux", "amd64", "picoclaw", false, target)
	if err == nil || !strings.Contains(err.Error(), "redirect rejected") {
		t.Fatalf("expected redirect rejected for non-official github path, got %v", err)
	}
	assertTargetContent(t, target, "old binary content")

	// Official GitHub CDN hosts remain allowed for release asset redirects.
	policy := officialPolicy()
	for _, allowed := range []string{
		"https://objects.githubusercontent.com/github-production-release-asset/123/abc",
		"https://release-assets.githubusercontent.com/github-production-release-asset/123/abc",
	} {
		if err := policy.validateURL(allowed, true); err != nil {
			t.Fatalf("expected official CDN host %q to be allowed, got %v", allowed, err)
		}
	}
}

func TestExtractZip_EnforcesLimitsPermissionsAndRejectsSymlinks(t *testing.T) {
	t.Run("single file exceeds limit", func(t *testing.T) {
		withExtractLimits(t, 10, 16, 64)
		zipPath := filepath.Join(t.TempDir(), "big-single.zip")
		if err := os.WriteFile(zipPath, buildTestZip(t, map[string]string{
			"a.bin": strings.Repeat("x", 17),
		}), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := extractZip(zipPath, t.TempDir()); err == nil ||
			!strings.Contains(err.Error(), "exceeds maximum file size") {
			t.Fatalf("expected single file limit error, got %v", err)
		}
	})

	t.Run("total bytes exceed limit", func(t *testing.T) {
		withExtractLimits(t, 10, 16, 20)
		zipPath := filepath.Join(t.TempDir(), "big-total.zip")
		if err := os.WriteFile(zipPath, buildTestZip(t, map[string]string{
			"a.bin": strings.Repeat("x", 12),
			"b.bin": strings.Repeat("y", 12),
		}), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := extractZip(zipPath, t.TempDir()); err == nil ||
			!strings.Contains(err.Error(), "exceeds maximum total size") {
			t.Fatalf("expected total size limit error, got %v", err)
		}
	})

	t.Run("file count exceeds limit", func(t *testing.T) {
		withExtractLimits(t, 2, 1024, 2048)
		zipPath := filepath.Join(t.TempDir(), "too-many.zip")
		if err := os.WriteFile(zipPath, buildTestZip(t, map[string]string{
			"a": "1",
			"b": "2",
			"c": "3",
		}), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := extractZip(zipPath, t.TempDir()); err == nil ||
			!strings.Contains(err.Error(), "exceeds maximum file count") {
			t.Fatalf("expected file count limit error, got %v", err)
		}
	})

	t.Run("strips suid bit", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		hdr := &zip.FileHeader{Name: "picoclaw", Method: zip.Deflate}
		hdr.SetMode(0o4755)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, "bin"); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		zipPath := filepath.Join(t.TempDir(), "suid.zip")
		if err := os.WriteFile(zipPath, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		dest := t.TempDir()
		if err := extractZip(zipPath, dest); err != nil {
			t.Fatalf("extractZip failed: %v", err)
		}
		info, err := os.Stat(filepath.Join(dest, "picoclaw"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
			t.Fatalf("expected special mode bits stripped, got mode %v", info.Mode())
		}
	})

	t.Run("rejects symlink entry", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		hdr := &zip.FileHeader{Name: "evil-link", Method: zip.Store}
		hdr.SetMode(os.ModeSymlink | 0o777)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, "/etc/passwd"); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		zipPath := filepath.Join(t.TempDir(), "symlink.zip")
		if err := os.WriteFile(zipPath, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := extractZip(zipPath, t.TempDir()); err == nil ||
			!strings.Contains(err.Error(), "symlink entry rejected") {
			t.Fatalf("expected symlink rejection error, got %v", err)
		}
	})
}

func TestExtractTar_EnforcesLimitsPermissionsAndRejectsLinks(t *testing.T) {
	writeTar := func(t *testing.T, fn func(tw *tar.Writer)) string {
		t.Helper()
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		fn(tw)
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(t.TempDir(), "test.tar")
		if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	t.Run("single file exceeds limit", func(t *testing.T) {
		withExtractLimits(t, 10, 16, 64)
		p := writeTar(t, func(tw *tar.Writer) {
			data := strings.Repeat("x", 17)
			if err := tw.WriteHeader(&tar.Header{
				Name:     "a.bin",
				Mode:     0o644,
				Size:     int64(len(data)),
				Typeflag: tar.TypeReg,
			}); err != nil {
				t.Fatal(err)
			}
			_, _ = io.WriteString(tw, data)
		})
		if err := extractTar(p, t.TempDir()); err == nil ||
			!strings.Contains(err.Error(), "exceeds maximum file size") {
			t.Fatalf("expected single file limit error, got %v", err)
		}
	})

	t.Run("total bytes exceed limit", func(t *testing.T) {
		withExtractLimits(t, 10, 16, 20)
		p := writeTar(t, func(tw *tar.Writer) {
			for _, name := range []string{"a.bin", "b.bin"} {
				data := strings.Repeat("x", 12)
				if err := tw.WriteHeader(&tar.Header{
					Name:     name,
					Mode:     0o644,
					Size:     int64(len(data)),
					Typeflag: tar.TypeReg,
				}); err != nil {
					t.Fatal(err)
				}
				_, _ = io.WriteString(tw, data)
			}
		})
		if err := extractTar(p, t.TempDir()); err == nil ||
			!strings.Contains(err.Error(), "exceeds maximum total size") {
			t.Fatalf("expected total size limit error, got %v", err)
		}
	})

	t.Run("file count exceeds limit", func(t *testing.T) {
		withExtractLimits(t, 2, 1024, 2048)
		p := writeTar(t, func(tw *tar.Writer) {
			for _, name := range []string{"a", "b", "c"} {
				if err := tw.WriteHeader(&tar.Header{
					Name:     name,
					Mode:     0o644,
					Size:     1,
					Typeflag: tar.TypeReg,
				}); err != nil {
					t.Fatal(err)
				}
				_, _ = io.WriteString(tw, "1")
			}
		})
		if err := extractTar(p, t.TempDir()); err == nil ||
			!strings.Contains(err.Error(), "exceeds maximum file count") {
			t.Fatalf("expected file count limit error, got %v", err)
		}
	})

	t.Run("strips suid bit", func(t *testing.T) {
		p := writeTar(t, func(tw *tar.Writer) {
			if err := tw.WriteHeader(&tar.Header{
				Name:     "picoclaw",
				Mode:     0o4755,
				Size:     3,
				Typeflag: tar.TypeReg,
			}); err != nil {
				t.Fatal(err)
			}
			_, _ = io.WriteString(tw, "bin")
		})
		dest := t.TempDir()
		if err := extractTar(p, dest); err != nil {
			t.Fatalf("extractTar failed: %v", err)
		}
		info, err := os.Stat(filepath.Join(dest, "picoclaw"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
			t.Fatalf("expected special mode bits stripped, got mode %v", info.Mode())
		}
	})

	t.Run("rejects symlink entry", func(t *testing.T) {
		p := writeTar(t, func(tw *tar.Writer) {
			if err := tw.WriteHeader(&tar.Header{
				Name:     "evil-link",
				Linkname: "/etc/passwd",
				Typeflag: tar.TypeSymlink,
			}); err != nil {
				t.Fatal(err)
			}
		})
		if err := extractTar(p, t.TempDir()); err == nil ||
			!strings.Contains(err.Error(), "link entry rejected") {
			t.Fatalf("expected symlink rejection error, got %v", err)
		}
	})

	t.Run("rejects hardlink entry", func(t *testing.T) {
		p := writeTar(t, func(tw *tar.Writer) {
			if err := tw.WriteHeader(&tar.Header{
				Name:     "evil-hardlink",
				Linkname: "/etc/passwd",
				Typeflag: tar.TypeLink,
			}); err != nil {
				t.Fatal(err)
			}
		})
		if err := extractTar(p, t.TempDir()); err == nil ||
			!strings.Contains(err.Error(), "link entry rejected") {
			t.Fatalf("expected hardlink rejection error, got %v", err)
		}
	})
}

func TestApplyUpdateBinary_AtomicAndSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix atomic rename and symlink semantics")
	}

	t.Run("atomic replace regular file", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "new-picoclaw")
		target := filepath.Join(dir, "picoclaw")
		if err := os.WriteFile(src, []byte("v2"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte("v1"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := applyUpdateBinary(src, target); err != nil {
			t.Fatalf("applyUpdateBinary failed: %v", err)
		}
		assertTargetContent(t, target, "v2")
		if _, err := os.Stat(target + ".old"); !os.IsNotExist(err) {
			t.Fatalf("expected no .old backup for explicit targetPath, got err=%v", err)
		}
		info, err := os.Stat(target)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o755 {
			t.Fatalf("target perm = %o, want 755", info.Mode().Perm())
		}
	})

	t.Run("resolves symlink target", func(t *testing.T) {
		realDir := t.TempDir()
		linkDir := t.TempDir()
		realTarget := filepath.Join(realDir, "picoclaw-real")
		linkTarget := filepath.Join(linkDir, "picoclaw")
		src := filepath.Join(t.TempDir(), "new-picoclaw")

		if err := os.WriteFile(src, []byte("v2"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(realTarget, []byte("v1"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(realTarget, linkTarget); err != nil {
			t.Fatal(err)
		}

		if err := applyUpdateBinary(src, linkTarget); err != nil {
			t.Fatalf("applyUpdateBinary via symlink failed: %v", err)
		}
		// Symlink itself must remain a symlink pointing to realTarget.
		fi, err := os.Lstat(linkTarget)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("expected %q to remain a symlink", linkTarget)
		}
		assertTargetContent(t, realTarget, "v2")
		assertTargetContent(t, linkTarget, "v2")
	})
}

func TestRollbackBinary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix atomic rename and permissions semantics")
	}

	t.Run("unavailable when backup missing or empty", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "picoclaw")
		if err := os.WriteFile(target, []byte("v2"), 0o755); err != nil {
			t.Fatal(err)
		}
		if checkRollbackAvailableFor(target) {
			t.Fatal("expected rollback unavailable when .old missing")
		}
		if err := rollbackBinaryFor(target); err == nil {
			t.Fatal("expected error when .old missing")
		}

		if err := os.WriteFile(target+".old", nil, 0o755); err != nil {
			t.Fatal(err)
		}
		if checkRollbackAvailableFor(target) {
			t.Fatal("expected rollback unavailable when .old empty")
		}
		if err := rollbackBinaryFor(target); err == nil {
			t.Fatal("expected error when .old empty")
		}
		assertTargetContent(t, target, "v2")
	})

	t.Run("restores old binary and removes backup", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "picoclaw")
		if err := os.WriteFile(target, []byte("v2"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target+".old", []byte("v1"), 0o644); err != nil {
			t.Fatal(err)
		}
		if !checkRollbackAvailableFor(target) {
			t.Fatal("expected rollback available")
		}
		if err := rollbackBinaryFor(target); err != nil {
			t.Fatalf("rollbackBinaryFor failed: %v", err)
		}
		assertTargetContent(t, target, "v1")
		if _, err := os.Stat(target + ".old"); !os.IsNotExist(err) {
			t.Fatalf("expected .old removed after rollback, got err=%v", err)
		}
		if checkRollbackAvailableFor(target) {
			t.Fatal("expected rollback unavailable after rollback consumed")
		}
		info, err := os.Stat(target)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o755 {
			t.Fatalf("rolled-back perm = %o, want 755", info.Mode().Perm())
		}
	})

	t.Run("public helpers use executablePathFunc hook", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "picoclaw-launcher")
		if err := os.WriteFile(target, []byte("v2"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target+".old", []byte("v1"), 0o755); err != nil {
			t.Fatal(err)
		}
		orig := executablePathFunc
		executablePathFunc = func() (string, error) { return target, nil }
		t.Cleanup(func() { executablePathFunc = orig })

		if !CheckRollbackAvailable() {
			t.Fatal("expected CheckRollbackAvailable() true")
		}
		if err := RollbackBinary(); err != nil {
			t.Fatalf("RollbackBinary() failed: %v", err)
		}
		assertTargetContent(t, target, "v1")
	})
}
