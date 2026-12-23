package integrationtools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/fileutil"
)

const (
	cliDefaultTimeout = 60 * time.Second
	cliMaxOutputBytes = 4 << 20
	cliMaxLLMRunes    = 24000
)

// cliUserHomeDir returns the current OS user's home. os.UserHomeDir relies on
// $HOME; systemd user managers normally inject it even with linger, but if a
// unit unsets HOME fall back to the passwd/NSS record so user-level uv paths
// still resolve.
func cliUserHomeDir() string {
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return home
	}
	if current, err := user.Current(); err == nil && strings.TrimSpace(current.HomeDir) != "" {
		return current.HomeDir
	}
	return ""
}

// cliCandidateDirs returns the extra directories where uv tool install puts
// CLI entrypoints when the gateway runs under systemd with a minimal PATH.
func cliCandidateDirs() []string {
	dirs := []string{}
	if xdg := strings.TrimSpace(os.Getenv("XDG_BIN_HOME")); xdg != "" {
		dirs = append(dirs, xdg)
	}
	if home := cliUserHomeDir(); home != "" {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
		dirs = append(dirs, filepath.Join(home, ".local", "share", "uv", "tools", "bin"))
	}
	return dirs
}

// cliSearchPath returns the process PATH augmented with user-level bin
// directories, deduplicated and preserving order.
func cliSearchPath() string {
	parts := make([]string, 0, 6)
	seen := make(map[string]struct{}, 6)
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			return
		}
		if _, ok := seen[dir]; ok {
			return
		}
		seen[dir] = struct{}{}
		parts = append(parts, dir)
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		add(dir)
	}
	for _, dir := range cliCandidateDirs() {
		add(dir)
	}
	return strings.Join(parts, string(os.PathListSeparator))
}

// ResolveCLIBinary finds a CLI command on PATH first, then in standard uv
// user-install locations. The returned path is absolute so later execution
// does not depend on the process PATH.
func ResolveCLIBinary(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("command name is empty")
	}
	if path, err := exec.LookPath(name); err == nil {
		return path, nil
	}
	for _, dir := range cliCandidateDirs() {
		candidate := filepath.Join(dir, name)
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() && info.Mode().Perm()&0o111 != 0 {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%s not found on PATH or in ~/.local/bin; install it with uv tool install", name)
}

// cliCommandResult captures one CLI invocation.
type cliCommandResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

type cliExecOptions struct {
	Timeout time.Duration
	Env     []string
	Dir     string
}

// limitedBuffer keeps at most max bytes and silently drops the rest.
type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.max <= 0 {
		return len(p), nil
	}
	remaining := b.max - b.buf.Len()
	if remaining > 0 {
		if len(p) > remaining {
			_, _ = b.buf.Write(p[:remaining])
		} else {
			_, _ = b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string { return b.buf.String() }

// runCLI executes a CLI without a shell. The command is placed in its own
// process group so timeouts terminate the whole tree.
func runCLI(ctx context.Context, binary string, args []string, opts cliExecOptions) (cliCommandResult, error) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = cliDefaultTimeout
	}
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, binary, args...)
	if opts.Dir != "" {
		cmd.Dir = opts.Dir
	}
	// The gateway is usually started by systemd with a minimal PATH. Append
	// the user-level bin candidates to the child environment so the CLI and
	// its own subprocesses resolve tools installed via uv into ~/.local/bin.
	cmdEnv := os.Environ()
	cmdEnv = append(cmdEnv, "PATH="+cliSearchPath())
	if len(opts.Env) > 0 {
		cmdEnv = append(cmdEnv, opts.Env...)
	}
	cmd.Env = cmdEnv
	prepareCLIProcess(cmd)
	cmd.Cancel = func() error { return terminateCLIProcessTree(cmd) }
	cmd.WaitDelay = 2 * time.Second

	stdout := &limitedBuffer{max: cliMaxOutputBytes}
	stderr := &limitedBuffer{max: cliMaxOutputBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	err := cmd.Run()
	result := cliCommandResult{
		Stdout: stdout.String(),
		Stderr: stderr.String(),
	}
	if cmd.ProcessState != nil {
		result.ExitCode = cmd.ProcessState.ExitCode()
	}
	if err != nil {
		if errors.Is(cmdCtx.Err(), context.DeadlineExceeded) {
			return result, fmt.Errorf("%s timed out after %s", binary, timeout)
		}
		if cmdCtx.Err() != nil {
			return result, fmt.Errorf("%s canceled: %w", binary, cmdCtx.Err())
		}
		return result, fmt.Errorf("%s failed: %w", binary, err)
	}
	return result, nil
}

type cliEnvelopeError struct {
	Code    string          `json:"code"`
	Message string          `json:"message"`
	Details json.RawMessage `json:"details"`
}

type cliEnvelope struct {
	OK            bool              `json:"ok"`
	SchemaVersion string            `json:"schema_version"`
	Data          json.RawMessage   `json:"data"`
	Error         *cliEnvelopeError `json:"error"`
}

// decodeCLIEnvelope parses the shared CLI JSON envelope. Returns nil when the
// output is not JSON (commands such as logout or audio print plain text).
func decodeCLIEnvelope(stdout string) *cliEnvelope {
	trimmed := strings.TrimSpace(stdout)
	if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
		return nil
	}
	var env cliEnvelope
	if err := json.Unmarshal([]byte(trimmed), &env); err != nil {
		return nil
	}
	if !env.OK && env.Error == nil && env.Data == nil {
		return nil
	}
	return &env
}

// cliResultToTool converts a CLI invocation into a ToolResult. Success returns
// the structured data payload (or raw text for non-JSON commands); failure
// returns a sanitized error.
func cliResultToTool(op string, res cliCommandResult, err error) *ToolResult {
	if err != nil {
		detail := strings.TrimSpace(res.Stderr)
		if detail == "" {
			detail = strings.TrimSpace(res.Stdout)
		}
		if detail != "" {
			return ErrorResult(fmt.Sprintf("%s: %v: %s", op, err, truncateRunes(detail, 400))).WithError(err)
		}
		return ErrorResult(fmt.Sprintf("%s: %v", op, err)).WithError(err)
	}

	if env := decodeCLIEnvelope(res.Stdout); env != nil {
		if !env.OK {
			code := "error"
			message := "CLI returned an error"
			if env.Error != nil {
				if strings.TrimSpace(env.Error.Code) != "" {
					code = strings.TrimSpace(env.Error.Code)
				}
				if strings.TrimSpace(env.Error.Message) != "" {
					message = strings.TrimSpace(env.Error.Message)
				}
			}
			return ErrorResult(fmt.Sprintf("%s failed (%s): %s", op, code, message)).
				WithError(fmt.Errorf("cli %s failed: %s", code, message))
		}
		data := strings.TrimSpace(string(env.Data))
		if data == "" || data == "null" {
			return SilentResult(fmt.Sprintf("%s completed", op))
		}
		pretty, prettyErr := prettyJSON(data)
		if prettyErr != nil {
			pretty = data
		}
		return SilentResult(truncateRunes(pretty, cliMaxLLMRunes))
	}

	text := strings.TrimSpace(res.Stdout)
	if res.ExitCode != 0 {
		if text == "" {
			text = strings.TrimSpace(res.Stderr)
		}
		if text == "" {
			return ErrorResult(fmt.Sprintf("%s failed with exit code %d", op, res.ExitCode))
		}
		return ErrorResult(fmt.Sprintf("%s failed with exit code %d: %s", op, res.ExitCode, truncateRunes(text, 400)))
	}
	if text == "" {
		return SilentResult(fmt.Sprintf("%s completed", op))
	}
	return SilentResult(truncateRunes(text, cliMaxLLMRunes))
}

func prettyJSON(raw string) (string, error) {
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(raw), "", "  "); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// cliLoginLock serializes login/QR processes across both platforms because the
// credential directories are machine-wide.
type cliLoginLock struct {
	mu   sync.Mutex
	held bool
}

func (l *cliLoginLock) tryAcquire() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held {
		return false
	}
	l.held = true
	return true
}

func (l *cliLoginLock) release() {
	l.mu.Lock()
	l.held = false
	l.mu.Unlock()
}

var sharedCLILoginLock cliLoginLock

// parseCookieInput accepts either a Cookie header string ("k=v; k=v") or a
// JSON object of cookie names to string values.
func parseCookieInput(raw string) (map[string]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("cookies is required")
	}

	if strings.HasPrefix(raw, "{") {
		var obj map[string]any
		if err := json.Unmarshal([]byte(raw), &obj); err != nil {
			return nil, errors.New("cookies JSON is invalid")
		}
		out := make(map[string]string, len(obj))
		for key, value := range obj {
			name := strings.TrimSpace(key)
			if name == "" {
				continue
			}
			if name == "saved_at" {
				continue
			}
			switch v := value.(type) {
			case string:
				if trimmed := strings.TrimSpace(v); trimmed != "" {
					out[name] = trimmed
				}
			case float64:
				out[name] = strings.TrimSpace(fmt.Sprintf("%v", v))
			}
		}
		if len(out) == 0 {
			return nil, errors.New("cookies JSON contains no usable cookie values")
		}
		return out, nil
	}

	out := make(map[string]string)
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ';' || r == '\n' || r == '\r'
	}) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" || value == "" {
			continue
		}
		out[key] = value
	}
	if len(out) == 0 {
		return nil, errors.New("cookies must use the k=v; k=v format or a JSON object")
	}
	return out, nil
}

func readFileIfExists(path string) ([]byte, bool, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		return data, true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	return nil, false, err
}

// writePrivateJSON writes a 0600 JSON file inside a 0700 directory atomically.
func writePrivateJSON(path string, payload any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create credential dir: %w", err)
	}
	_ = os.Chmod(dir, 0o700)
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("encode credential: %w", err)
	}
	if err := fileutil.WriteFileAtomic(path, data, 0o600); err != nil {
		return fmt.Errorf("write credential: %w", err)
	}
	return nil
}

// restoreCredentialFile reverses a credential write after verification fails.
func restoreCredentialFile(path string, previous []byte, existed bool) {
	if existed {
		_ = fileutil.WriteFileAtomic(path, previous, 0o600)
		return
	}
	_ = os.Remove(path)
}

func cliUserHome() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", errors.New("cannot resolve home directory")
	}
	return home, nil
}

// resolveCLIWorkspacePath validates a workspace-relative file path.
func resolveCLIWorkspacePath(workspace, raw string, maxBytes int64) (string, error) {
	return resolveZhihuWorkspaceFile(workspace, raw, maxBytes)
}

// resolveCLIWorkspaceDir resolves a workspace-relative directory, creating it
// when missing while rejecting escapes.
func resolveCLIWorkspaceDir(workspace, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("directory path is required")
	}
	if strings.ContainsRune(raw, 0) || filepath.IsAbs(raw) || strings.HasPrefix(raw, "~") {
		return "", errors.New("directory must be a workspace-relative path")
	}
	clean := filepath.Clean(raw)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("directory escapes the workspace")
	}
	root, err := filepath.Abs(workspace)
	if err != nil {
		return "", fmt.Errorf("resolve workspace: %w", err)
	}
	if resolvedRoot, err := filepath.EvalSymlinks(root); err == nil {
		root = resolvedRoot
	}
	target := filepath.Join(root, clean)

	// Walk up to the deepest existing ancestor to ensure no symlink escape.
	existing := target
	for {
		if _, statErr := os.Lstat(existing); statErr == nil {
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}
		existing = parent
	}
	if resolvedExisting, evalErr := filepath.EvalSymlinks(existing); evalErr == nil {
		rel, relErr := filepath.Rel(root, resolvedExisting)
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", errors.New("directory escapes the workspace")
		}
	}
	if err := os.MkdirAll(target, 0o700); err != nil {
		return "", fmt.Errorf("create directory: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", fmt.Errorf("resolve directory: %w", err)
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("directory escapes the workspace")
	}
	return resolved, nil
}

// rejectFlagLike guards positional arguments against model-supplied options.
func rejectFlagLike(values ...string) error {
	for _, value := range values {
		if strings.HasPrefix(strings.TrimSpace(value), "-") {
			return fmt.Errorf("value must not start with '-'")
		}
	}
	return nil
}
