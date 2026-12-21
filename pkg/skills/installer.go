package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/fileutil"
	"github.com/sipeed/picoclaw/pkg/utils"
)

// GitHubContent represents a file or directory in GitHub API response
type GitHubContent struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Type        string `json:"type"` // "file" or "dir"
	DownloadURL string `json:"download_url"`
	URL         string `json:"url"` // API URL for subdirectories
}

// GitHubRef represents a parsed GitHub reference
type GitHubRef struct {
	Owner    string // Repository owner
	RepoName string // Repository name
	Ref      string // Git reference (branch, tag, or commit)
	SubPath  string // Path within the repository
}

type gitHubTarget struct {
	Ref       GitHubRef
	Endpoints gitHubEndpoints
}

type SkillInstaller struct {
	workspace        string
	client           *http.Client
	githubBaseURL    string
	githubAPIBaseURL string
	githubRawBaseURL string
	githubToken      string
	proxy            string
}

// NewSkillInstaller creates a new skill installer.
// proxy is an optional HTTP/HTTPS/SOCKS5 proxy URL for downloading skills.
func NewSkillInstaller(workspace, githubToken, proxy string) (*SkillInstaller, error) {
	return NewSkillInstallerWithBaseURL(workspace, "", githubToken, proxy)
}

// NewSkillInstallerWithBaseURL creates a new skill installer with a custom GitHub base URL.
// For github.com this can be left empty. For GitHub Enterprise, set it to the web URL.
func NewSkillInstallerWithBaseURL(workspace, githubBaseURL, githubToken, proxy string) (*SkillInstaller, error) {
	client, err := utils.CreateHTTPClient(proxy, 15*time.Second)
	if err != nil {
		return nil, fmt.Errorf("failed to create HTTP client: %w", err)
	}
	endpoints, err := resolveGitHubEndpoints(githubBaseURL)
	if err != nil {
		return nil, err
	}

	return &SkillInstaller{
		workspace:        workspace,
		client:           client,
		githubBaseURL:    endpoints.WebBaseURL,
		githubAPIBaseURL: endpoints.APIBaseURL,
		githubRawBaseURL: endpoints.RawBaseURL,
		githubToken:      githubToken,
		proxy:            proxy,
	}, nil
}

type gitHubEndpoints struct {
	WebBaseURL string
	APIBaseURL string
	RawBaseURL string
}

func resolveGitHubEndpoints(baseURL string) (gitHubEndpoints, error) {
	trimmed := strings.TrimSpace(baseURL)
	if trimmed == "" {
		return gitHubEndpoints{
			WebBaseURL: "https://github.com",
			APIBaseURL: "https://api.github.com",
			RawBaseURL: "https://raw.githubusercontent.com",
		}, nil
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return gitHubEndpoints{}, fmt.Errorf("invalid github base url: %w", err)
	}
	if u.Scheme == "" || u.Host == "" {
		return gitHubEndpoints{}, fmt.Errorf("invalid github base url %q", baseURL)
	}

	trimmedPath := strings.TrimSuffix(u.Path, "/")
	origin := u.Scheme + "://" + u.Host

	if u.Host == "api.github.com" {
		return gitHubEndpoints{
			WebBaseURL: "https://github.com",
			APIBaseURL: "https://api.github.com",
			RawBaseURL: "https://raw.githubusercontent.com",
		}, nil
	}

	if strings.HasSuffix(trimmedPath, "/api/v3") {
		webBaseURL := origin + strings.TrimSuffix(trimmedPath, "/api/v3")
		webBaseURL = strings.TrimSuffix(webBaseURL, "/")
		if webBaseURL == origin {
			webBaseURL = origin
		}
		return gitHubEndpoints{
			WebBaseURL: webBaseURL,
			APIBaseURL: origin + trimmedPath,
			RawBaseURL: webBaseURL + "/raw",
		}, nil
	}

	webBaseURL := origin + trimmedPath
	webBaseURL = strings.TrimSuffix(webBaseURL, "/")
	if u.Host == "github.com" {
		return gitHubEndpoints{
			WebBaseURL: "https://github.com",
			APIBaseURL: "https://api.github.com",
			RawBaseURL: "https://raw.githubusercontent.com",
		}, nil
	}

	return gitHubEndpoints{
		WebBaseURL: webBaseURL,
		APIBaseURL: webBaseURL + "/api/v3",
		RawBaseURL: webBaseURL + "/raw",
	}, nil
}

func parseGitHubRefPathParts(repoURL *url.URL, githubBaseURL string) []string {
	parts := strings.Split(strings.Trim(repoURL.Path, "/"), "/")
	if len(parts) == 0 {
		return parts
	}
	if githubBaseURL == "" {
		return parts
	}
	baseURL, err := url.Parse(strings.TrimSpace(githubBaseURL))
	if err != nil {
		return parts
	}
	if !strings.EqualFold(repoURL.Host, baseURL.Host) || !strings.EqualFold(repoURL.Scheme, baseURL.Scheme) {
		return parts
	}
	baseParts := strings.Split(strings.Trim(baseURL.Path, "/"), "/")
	if len(baseParts) == 1 && baseParts[0] == "" {
		baseParts = nil
	}
	if len(baseParts) == 0 || len(parts) < len(baseParts)+2 {
		return parts
	}
	for i, part := range baseParts {
		if parts[i] != part {
			return parts
		}
	}
	return parts[len(baseParts):]
}

func supportedGitHubBaseURL(repoURL *url.URL, githubBaseURL string) string {
	if repoURL == nil {
		return ""
	}
	trimmedBaseURL := strings.TrimSpace(githubBaseURL)
	if trimmedBaseURL != "" && matchesGitHubWebBase(repoURL, trimmedBaseURL) {
		return trimmedBaseURL
	}
	if matchesGitHubWebBase(repoURL, "https://github.com") {
		return "https://github.com"
	}
	return ""
}

func matchesGitHubWebBase(repoURL *url.URL, webBaseURL string) bool {
	baseURL, err := url.Parse(strings.TrimSpace(webBaseURL))
	if err != nil {
		return false
	}
	if !strings.EqualFold(repoURL.Scheme, baseURL.Scheme) {
		return false
	}
	if !strings.EqualFold(repoURL.Host, baseURL.Host) {
		return false
	}
	basePath := strings.Trim(baseURL.Path, "/")
	if basePath == "" {
		return true
	}
	repoPath := strings.Trim(repoURL.Path, "/")
	return repoPath == basePath || strings.HasPrefix(repoPath, basePath+"/")
}

func splitGitHubTreeOrBlobRefPath(parts []string, defaultRef string) (string, string) {
	if len(parts) == 0 {
		return defaultRef, ""
	}
	if anchor := knownSkillSubPathAnchor(parts); anchor > 0 {
		return strings.Join(parts[:anchor], "/"), strings.Join(parts[anchor:], "/")
	}
	if parts[len(parts)-1] == "SKILL.md" {
		return strings.Join(parts[:len(parts)-1], "/"), "SKILL.md"
	}
	return parts[0], strings.Join(parts[1:], "/")
}

func knownSkillSubPathAnchor(parts []string) int {
	for i := 1; i < len(parts); i++ {
		candidateSubPath := strings.Join(parts[i:], "/")
		if strings.HasPrefix(candidateSubPath, ".agents/skills/") || strings.HasPrefix(candidateSubPath, "skills/") {
			return i
		}
	}
	return -1
}

func isSkillMarkdownPath(subPath string) bool {
	subPath = strings.Trim(strings.TrimSpace(subPath), "/")
	return subPath == "SKILL.md" || strings.HasSuffix(subPath, "/SKILL.md")
}

// parseGitHubRef parses a GitHub reference.
// Supports: "owner/repo", "owner/repo/path", or full URL like "https://github.com/owner/repo/tree/ref/path"
func parseGitHubRef(repo string) (GitHubRef, error) {
	return parseGitHubRefWithBaseURL(repo, "", "main")
}

func parseGitHubRefWithBaseURL(repo, githubBaseURL, defaultRef string) (GitHubRef, error) {
	target, err := parseGitHubTargetWithBaseURL(repo, githubBaseURL, defaultRef)
	if err != nil {
		return GitHubRef{}, err
	}
	return target.Ref, nil
}

func parseGitHubTargetWithBaseURL(repo, githubBaseURL, defaultRef string) (gitHubTarget, error) {
	repo = strings.TrimSpace(repo)
	defaultRef = strings.TrimSpace(defaultRef)

	// Handle full URL
	if strings.HasPrefix(repo, "http://") || strings.HasPrefix(repo, "https://") {
		u, err := url.Parse(repo)
		if err != nil {
			return gitHubTarget{}, fmt.Errorf("invalid URL: %w", err)
		}
		matchedBaseURL := supportedGitHubBaseURL(u, githubBaseURL)
		if matchedBaseURL == "" {
			return gitHubTarget{}, fmt.Errorf("invalid GitHub URL host %q", u.Host)
		}
		endpoints, err := resolveGitHubEndpoints(matchedBaseURL)
		if err != nil {
			return gitHubTarget{}, err
		}
		parts := parseGitHubRefPathParts(u, matchedBaseURL)
		if len(parts) < 2 {
			return gitHubTarget{}, fmt.Errorf("invalid GitHub URL")
		}
		if len(parts) > 2 {
			if parts[2] != "tree" && parts[2] != "blob" {
				return gitHubTarget{}, fmt.Errorf("invalid GitHub repository URL path %q", u.Path)
			}
			if len(parts) < 4 {
				return gitHubTarget{}, fmt.Errorf("invalid GitHub %s URL path %q", parts[2], u.Path)
			}
		}
		ref := GitHubRef{
			Owner:    parts[0],
			RepoName: parts[1],
			Ref:      defaultRef,
		}
		// Look for /tree/ or /blob/ in the path
		for i := 2; i < len(parts); i++ {
			if parts[i] == "tree" || parts[i] == "blob" {
				if i+1 < len(parts) {
					ref.Ref, ref.SubPath = splitGitHubTreeOrBlobRefPath(parts[i+1:], defaultRef)
				}
				break
			}
		}
		return gitHubTarget{Ref: ref, Endpoints: endpoints}, nil
	}

	endpoints, err := resolveGitHubEndpoints(githubBaseURL)
	if err != nil {
		return gitHubTarget{}, err
	}

	// Handle shorthand format
	parts := strings.Split(strings.Trim(repo, "/"), "/")
	if len(parts) < 2 {
		return gitHubTarget{}, fmt.Errorf("invalid format %q: expected 'owner/repo'", repo)
	}
	ref := GitHubRef{
		Owner:    parts[0],
		RepoName: parts[1],
		Ref:      defaultRef,
	}
	if len(parts) > 2 {
		ref.SubPath = strings.Join(parts[2:], "/")
	}
	return gitHubTarget{Ref: ref, Endpoints: endpoints}, nil
}

type gitHubRepository struct {
	DefaultBranch string `json:"default_branch"`
}

func (si *SkillInstaller) resolveGitHubTarget(ctx context.Context, repo, version string) (gitHubTarget, error) {
	target, err := parseGitHubTargetWithBaseURL(repo, si.githubBaseURL, "")
	if err != nil {
		return gitHubTarget{}, err
	}
	if version != "" {
		target.Ref.Ref = version
		return target, nil
	}
	if target.Ref.Ref != "" {
		return target, nil
	}
	defaultBranch, err := si.fetchDefaultBranchWithAPIBaseURL(
		ctx,
		target.Endpoints.APIBaseURL,
		target.Ref.Owner,
		target.Ref.RepoName,
	)
	if err != nil {
		return gitHubTarget{}, err
	}
	target.Ref.Ref = defaultBranch
	return target, nil
}

func (si *SkillInstaller) fetchDefaultBranchWithAPIBaseURL(
	ctx context.Context,
	apiBaseURL, owner, repo string,
) (string, error) {
	apiURL := fmt.Sprintf("%s/repos/%s/%s", strings.TrimRight(apiBaseURL, "/"), owner, repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", err
	}
	if si.githubToken != "" {
		req.Header.Set("Authorization", "Bearer "+si.githubToken)
	}

	resp, err := utils.DoRequestWithRetry(si.client, req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("failed to read repository metadata: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("failed to resolve default branch: HTTP %d: %s", resp.StatusCode, string(body))
	}

	var repository gitHubRepository
	if err := json.Unmarshal(body, &repository); err != nil {
		return "", fmt.Errorf("failed to parse repository metadata: %w", err)
	}
	if strings.TrimSpace(repository.DefaultBranch) == "" {
		return "", fmt.Errorf("repository %s/%s did not report a default branch", owner, repo)
	}
	return repository.DefaultBranch, nil
}

func githubInstallDirNameWithBaseURL(repo, githubBaseURL string) (string, error) {
	if !strings.HasPrefix(repo, "http://") && !strings.HasPrefix(repo, "https://") {
		if err := ValidateInstallTarget(repo); err != nil {
			return "", err
		}
	}
	ref, err := parseGitHubRefWithBaseURL(repo, githubBaseURL, "main")
	if err != nil {
		return "", err
	}
	if ref.SubPath != "" {
		if isSkillMarkdownPath(ref.SubPath) {
			skillDir := path.Dir(strings.Trim(ref.SubPath, "/"))
			if skillDir == "." || skillDir == "" {
				return ref.RepoName, nil
			}
			return path.Base(skillDir), nil
		}
		return filepath.Base(ref.SubPath), nil
	}
	return ref.RepoName, nil
}

func (si *SkillInstaller) InstallFromGitHub(ctx context.Context, repo string) error {
	skillName, err := githubInstallDirNameWithBaseURL(repo, si.githubBaseURL)
	if err != nil {
		return err
	}
	skillDirectory := filepath.Join(si.workspace, "skills", skillName)

	if _, statErr := os.Stat(skillDirectory); statErr == nil {
		return fmt.Errorf("skill '%s' already exists", skillName)
	}
	_, err = si.InstallFromGitHubToDir(ctx, repo, "", skillDirectory)
	return err
}

func (si *SkillInstaller) InstallFromGitHubToDir(
	ctx context.Context,
	repo, version, skillDirectory string,
) (*InstallResult, error) {
	target, err := si.resolveGitHubTarget(ctx, repo, version)
	if err != nil {
		return nil, err
	}
	ref := target.Ref
	apiSubPath := strings.Trim(ref.SubPath, "/")
	if isSkillMarkdownPath(apiSubPath) {
		if dir := path.Dir(apiSubPath); dir == "." {
			apiSubPath = ""
		} else {
			apiSubPath = dir
		}
	}

	// Build GitHub API URL
	apiPath := path.Join(ref.Owner, ref.RepoName, "contents")
	if apiSubPath != "" {
		apiPath = path.Join(apiPath, apiSubPath)
	}
	apiURL := fmt.Sprintf("%s/repos/%s?ref=%s", target.Endpoints.APIBaseURL, apiPath, url.QueryEscape(ref.Ref))

	if err := si.getGithubDirAllFiles(ctx, apiURL, skillDirectory, true); err != nil {
		// Fallback to raw download
		if downloadErr := si.downloadRaw(
			ctx,
			target.Endpoints.RawBaseURL,
			ref.Owner,
			ref.RepoName,
			ref.Ref,
			ref.SubPath,
			skillDirectory,
		); downloadErr != nil {
			return nil, downloadErr
		}
	} else if _, err := os.Stat(filepath.Join(skillDirectory, "SKILL.md")); err != nil {
		return nil, fmt.Errorf("SKILL.md not found in repository")
	}

	return &InstallResult{Version: ref.Ref}, nil
}

const (
	maxSkillFetchDepth       = 5
	maxSkillFetchFiles       = 100
	maxSkillFileBytes        = 5 << 20
	maxSkillAPIResponseBytes = 2 << 20
)

func sameURLOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return a.Scheme != "" && a.Host != "" &&
		strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Host, b.Host)
}

func validateSkillFetchURL(rawURL string, origin *url.URL) (*url.URL, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid url %q: %w", rawURL, err)
	}
	if parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("invalid url %q: missing scheme or host", rawURL)
	}
	if strings.EqualFold(parsed.Scheme, "https") || sameURLOrigin(parsed, origin) {
		return parsed, nil
	}
	return nil, fmt.Errorf("disallowed url scheme %q in %q", parsed.Scheme, rawURL)
}

func validateGitHubItemName(name, localDir string) (string, error) {
	if name == "" || name == "." || name == ".." {
		return "", fmt.Errorf("invalid item name %q", name)
	}
	if strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) {
		return "", fmt.Errorf("invalid item name %q", name)
	}
	cleanDir := filepath.Clean(localDir)
	localPath := filepath.Clean(filepath.Join(cleanDir, name))
	rel, err := filepath.Rel(cleanDir, localPath)
	if err != nil || rel == "." || rel == ".." || strings.ContainsRune(rel, filepath.Separator) ||
		!filepath.IsLocal(rel) {
		return "", fmt.Errorf("item path escapes target directory: %q", name)
	}
	return localPath, nil
}

func (si *SkillInstaller) clientForSameOriginAuth(origin *url.URL) *http.Client {
	if si.client == nil {
		return &http.Client{}
	}
	cloned := *si.client
	prevCheck := si.client.CheckRedirect
	cloned.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if !sameURLOrigin(req.URL, origin) {
			req.Header.Del("Authorization")
		}
		if prevCheck != nil {
			return prevCheck(req, via)
		}
		if len(via) >= 10 {
			return fmt.Errorf("stopped after 10 redirects")
		}
		return nil
	}
	return &cloned
}

// downloadDir recursively downloads a directory from GitHub API
// isRoot: true if this is the skill root directory (only download SKILL.md at root)
func (si *SkillInstaller) getGithubDirAllFiles(ctx context.Context, apiURL, localDir string, isRoot bool) error {
	origin, err := url.Parse(apiURL)
	if err != nil {
		return fmt.Errorf("invalid api url: %w", err)
	}
	if origin.Scheme == "" || origin.Host == "" {
		return fmt.Errorf("invalid api url %q: missing scheme or host", apiURL)
	}
	fileCount := 0
	return si.getGithubDirAllFilesWithLimits(ctx, apiURL, origin, localDir, isRoot, 0, &fileCount)
}

func (si *SkillInstaller) getGithubDirAllFilesWithLimits(
	ctx context.Context,
	apiURL string,
	origin *url.URL,
	localDir string,
	isRoot bool,
	depth int,
	fileCount *int,
) error {
	if depth > maxSkillFetchDepth {
		return fmt.Errorf("skill directory depth exceeds limit (%d)", maxSkillFetchDepth)
	}
	parsedURL, err := validateSkillFetchURL(apiURL, origin)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, "GET", parsedURL.String(), nil)
	if err != nil {
		return err
	}
	if si.githubToken != "" && sameURLOrigin(parsedURL, origin) {
		req.Header.Set("Authorization", "Bearer "+si.githubToken)
	}

	client := si.clientForSameOriginAuth(origin)
	resp, err := utils.DoRequestWithRetry(client, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	var items []GitHubContent
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxSkillAPIResponseBytes)).Decode(&items); err != nil {
		return err
	}

	for _, item := range items {
		localPath, err := validateGitHubItemName(item.Name, localDir)
		if err != nil {
			return err
		}

		switch item.Type {
		case "file":
			if !shouldDownload(item.Name, isRoot) {
				continue
			}
			*fileCount++
			if *fileCount > maxSkillFetchFiles {
				return fmt.Errorf("skill file count exceeds limit (%d)", maxSkillFetchFiles)
			}
			if _, err := validateSkillFetchURL(item.DownloadURL, origin); err != nil {
				return fmt.Errorf("invalid download url for %s: %w", item.Name, err)
			}
			if err := si.downloadFile(ctx, item.DownloadURL, localPath); err != nil {
				return fmt.Errorf("download %s: %w", item.Name, err)
			}
		case "dir":
			if !isSkillDirectory(item.Name) {
				continue
			}
			if err := si.getGithubDirAllFilesWithLimits(
				ctx,
				item.URL,
				origin,
				localPath,
				false,
				depth+1,
				fileCount,
			); err != nil {
				return err
			}
		}
	}
	return nil
}

// downloadRaw is a fallback that downloads just SKILL.md from raw.githubusercontent.com
func (si *SkillInstaller) downloadRaw(
	ctx context.Context,
	rawBaseURL, owner, repo, ref, subPath, localDir string,
) error {
	urlPath := path.Join(owner, repo, ref)
	if subPath != "" {
		if isSkillMarkdownPath(subPath) {
			urlPath = strings.TrimSuffix(path.Join(urlPath, subPath), "/SKILL.md")
		} else {
			urlPath = path.Join(urlPath, subPath)
		}
	}
	url := fmt.Sprintf("%s/%s/SKILL.md", strings.TrimRight(rawBaseURL, "/"), urlPath)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	// Use chunked download to temporary file.
	tmpPath, err := utils.DownloadToFile(ctx, si.client, req, maxSkillFileBytes)
	if err != nil {
		return fmt.Errorf("failed to fetch skill: %w", err)
	}
	defer os.Remove(tmpPath)

	if err := os.MkdirAll(localDir, 0o755); err != nil {
		return fmt.Errorf("failed to create skill directory: %w", err)
	}

	localPath := filepath.Join(localDir, "SKILL.md")

	if err := fileutil.CopyFile(tmpPath, localPath, 0o600); err != nil {
		return fmt.Errorf("failed to write skill file: %w", err)
	}
	return nil
}

func (si *SkillInstaller) downloadFile(ctx context.Context, url, localPath string) error {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}

	// Use chunked download to temporary file, then move atomically to target.
	tmpPath, err := utils.DownloadToFile(ctx, si.client, req, maxSkillFileBytes)
	if err != nil {
		return err
	}
	defer os.Remove(tmpPath)

	if err := os.MkdirAll(filepath.Dir(localPath), 0o755); err != nil {
		return err
	}

	if err := fileutil.CopyFile(tmpPath, localPath, 0o600); err != nil {
		return fmt.Errorf("failed to move downloaded file: %w", err)
	}
	return nil
}

// shouldDownload determines if a file should be downloaded
// root: true if we're at the skill root directory
func shouldDownload(name string, root bool) bool {
	if root {
		return name == "SKILL.md"
	}
	return true
}

// isSkillDir checks if a directory is a standard skill resource directory
func isSkillDirectory(name string) bool {
	switch name {
	case "scripts", "references", "assets", "templates", "docs":
		return true
	}
	return false
}

func (si *SkillInstaller) Uninstall(skillName string) error {
	trimmed := strings.TrimSpace(skillName)
	if trimmed == "" || strings.ContainsRune(trimmed, '\\') || strings.ContainsRune(trimmed, 0) {
		return fmt.Errorf("invalid skill name %q", skillName)
	}
	parts := strings.Split(trimmed, "/")
	var finalSkillName string
	for _, part := range parts {
		if part == "." || part == ".." {
			return fmt.Errorf("invalid skill name %q: path traversal is not allowed", skillName)
		}
	}
	for i := len(parts) - 1; i >= 0; i-- {
		if parts[i] != "" {
			finalSkillName = parts[i]
			break
		}
	}
	if err := ValidateSkillName(finalSkillName); err != nil {
		return fmt.Errorf("invalid skill name %q: %w", skillName, err)
	}

	skillsRoot := filepath.Join(si.workspace, "skills")
	skillDir := filepath.Join(skillsRoot, finalSkillName)

	info, err := os.Lstat(skillDir)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("skill '%s' not found (processed as '%s')", skillName, finalSkillName)
		}
		return fmt.Errorf("failed to stat skill '%s': %w", finalSkillName, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to uninstall symlink skill '%s'", finalSkillName)
	}

	resolvedRoot, err := filepath.EvalSymlinks(skillsRoot)
	if err != nil {
		return fmt.Errorf("failed to resolve skills root: %w", err)
	}
	resolvedSkillDir, err := filepath.EvalSymlinks(skillDir)
	if err != nil {
		return fmt.Errorf("failed to resolve skill directory '%s': %w", finalSkillName, err)
	}
	rel, err := filepath.Rel(resolvedRoot, resolvedSkillDir)
	if err != nil || rel == "." || rel == ".." || strings.ContainsRune(rel, filepath.Separator) ||
		!filepath.IsLocal(rel) {
		return fmt.Errorf("skill path '%s' escapes skills root", skillName)
	}

	if err := os.RemoveAll(resolvedSkillDir); err != nil {
		return fmt.Errorf("failed to remove skill '%s': %w", finalSkillName, err)
	}

	return nil
}
