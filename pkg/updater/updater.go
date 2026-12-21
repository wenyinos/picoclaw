package updater

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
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
