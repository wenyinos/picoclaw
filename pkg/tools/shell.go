package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/creack/pty"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/constants"
	"github.com/sipeed/picoclaw/pkg/isolation"
	"github.com/sipeed/picoclaw/pkg/logger"
)

var (
	globalSessionManager = NewSessionManager()
	sessionManagerMu     sync.RWMutex
	sessionOwners        = make(map[string]sessionOwner)
	sessionOwnersMu      sync.RWMutex
)

type sessionOwner struct {
	channel    string
	chatID     string
	sessionKey string
}

func callerSessionOwner(ctx context.Context) sessionOwner {
	return sessionOwner{
		channel:    strings.TrimSpace(ToolChannel(ctx)),
		chatID:     strings.TrimSpace(ToolChatID(ctx)),
		sessionKey: strings.TrimSpace(ToolSessionKey(ctx)),
	}
}

func (o sessionOwner) isEmpty() bool {
	return o.channel == "" && o.chatID == "" && o.sessionKey == ""
}

func (o sessionOwner) matches(other sessionOwner) bool {
	if o.isEmpty() && other.isEmpty() {
		return true
	}
	return o.channel == other.channel &&
		o.chatID == other.chatID &&
		o.sessionKey == other.sessionKey
}

func setSessionOwner(sessionID string, owner sessionOwner) {
	sessionOwnersMu.Lock()
	sessionOwners[sessionID] = owner
	sessionOwnersMu.Unlock()
}

func getSessionOwner(sessionID string) sessionOwner {
	sessionOwnersMu.RLock()
	owner := sessionOwners[sessionID]
	sessionOwnersMu.RUnlock()
	return owner
}

func deleteSessionOwner(sessionID string) {
	sessionOwnersMu.Lock()
	delete(sessionOwners, sessionID)
	sessionOwnersMu.Unlock()
}

func getSessionManager() *SessionManager {
	sessionManagerMu.RLock()
	defer sessionManagerMu.RUnlock()
	return globalSessionManager
}

type ExecTool struct {
	workingDir          string
	timeout             time.Duration
	denyPatterns        []*regexp.Regexp
	allowPatterns       []*regexp.Regexp
	customAllowPatterns []*regexp.Regexp
	allowedPathPatterns []*regexp.Regexp
	maintenancePaths    []string
	protectedDirs       []string
	chatPolicy          chatKindPolicy
	restrictToWorkspace bool
	allowRemote         bool
	allowNetwork        bool
	isolationMode       string
	sessionManager      *SessionManager
}

var (
	defaultDenyPatterns = []*regexp.Regexp{
		// Recursive delete is intentionally not denied globally: the workspace is
		// meant to be fully manageable. Workspace containment is enforced by the
		// path guard below, and workspace/memory has its own deletion guard.
		// Wiping the filesystem root stays blocked even when workspace
		// restriction is disabled.
		regexp.MustCompile(`(?i)\brm\s+(?:-{1,2}[a-z][a-z-]*\s+)*\/(?:\s|$|[;&|)])`),
		regexp.MustCompile(`(?i)\brm\s+(?:-{1,2}[a-z][a-z-]*\s+)*\/\*(?:\s|$|[;&|)])`),
		regexp.MustCompile(`\bdel\s+/[fq]\b`),
		regexp.MustCompile(`\brmdir\s+/s\b`),
		// Match disk wiping commands (must be followed by space/args)
		regexp.MustCompile(
			`(^|[^-\w])\b(format|mkfs|diskpart)\b\s`,
		),
		regexp.MustCompile(`\bdd\s+if=`),
		// Block writes to block devices (all common naming schemes).
		regexp.MustCompile(
			`>\s*/dev/(sd[a-z]|hd[a-z]|vd[a-z]|xvd[a-z]|nvme\d|mmcblk\d|loop\d|dm-\d|md\d|sr\d|nbd\d)`,
		),
		regexp.MustCompile(`\b(shutdown|reboot|poweroff)\b`),
		regexp.MustCompile(`:\(\)\s*\{.*\};\s*:`),
		regexp.MustCompile(`\$\([^)]+\)`),
		regexp.MustCompile(`\$\{[^}]+\}`),
		regexp.MustCompile("`[^`]+`"),
		regexp.MustCompile(`\|\s*sh\b`),
		regexp.MustCompile(`\|\s*bash\b`),
		regexp.MustCompile(`<<\s*EOF`),
		regexp.MustCompile(`\$\(\s*cat\s+`),
		regexp.MustCompile(`\$\(\s*curl\s+`),
		regexp.MustCompile(`\$\(\s*wget\s+`),
		regexp.MustCompile(`\$\(\s*which\s+`),
		regexp.MustCompile(`\bsudo\b`),
		regexp.MustCompile(`\bchown\b`),
		regexp.MustCompile(`\bpkill\b`),
		regexp.MustCompile(`\bkillall\b`),
		regexp.MustCompile(`\bkill\b`),
		regexp.MustCompile(`\bcurl\b.*\|\s*(sh|bash)`),
		regexp.MustCompile(`\bwget\b.*\|\s*(sh|bash)`),
		regexp.MustCompile(`\bnpm\s+install\s+-g\b`),
		regexp.MustCompile(`\bpip\s+install\s+--user\b`),
		regexp.MustCompile(`\bapt\s+(install|remove|purge)\b`),
		regexp.MustCompile(`\byum\s+(install|remove)\b`),
		regexp.MustCompile(`\bdnf\s+(install|remove)\b`),
		regexp.MustCompile(`\bdocker\s+run\b`),
		regexp.MustCompile(`\bdocker\s+exec\b`),
		regexp.MustCompile(`\bgit\s+push\b`),
		regexp.MustCompile(`\bgit\s+force\b`),
		regexp.MustCompile(`\bssh\b.*@`),
		regexp.MustCompile(`\beval\b`),
		regexp.MustCompile(`\bsource\s+.*\.sh\b`),
	}

	// windowsDenyPatterns contains PowerShell-specific deny patterns that only
	// apply on Windows, where commands are executed via powershell -Command.
	windowsDenyPatterns = []*regexp.Regexp{
		// [Text.Encoding] used to construct command strings at runtime.
		// Matches [Text.Encoding] and [System.Text.Encoding] variants.
		regexp.MustCompile(`\[(?:\w+\.)?text\.encoding\]`),
		// PowerShell -EncodedCommand flag (base64-encoded command) and all short forms.
		// Matches: -e, -ec, -enc, -en, -EncodedCommand (all with space prefix)
		regexp.MustCompile(` -e(?:$|\s)| -ec(?:$|\s)| -enc(?:$|\s)| -en(?:$|\s)| -encodedcommand\b`),
		// .GetString called on byte array to decode commands.
		regexp.MustCompile(`\.getstring\s*\(\s*\[byte\[\]`),
		// FromBase64String used in command construction chain.
		regexp.MustCompile(`frombase64string\(`),
		// PowerShell variable holding byte array used in GetString.
		regexp.MustCompile(`\$[a-zA-Z_]\w*\s*=\s*\[byte\[\]`),
		// Unicode escape sequences that could be used to construct commands.
		// Matches \uXXXX format used to represent characters like i = "i"
		regexp.MustCompile(`\\u[0-9a-fA-F]{4}`),
	}

	// absolutePathPattern matches absolute file paths in commands (Unix and Windows).
	absolutePathPattern = regexp.MustCompile(`[A-Za-z]:\\[^\\\"']+|/[^\s\"']+`)

	// safePaths are kernel pseudo-devices that are always safe to reference in
	// commands, regardless of workspace restriction. They contain no user data
	// and cannot cause destructive writes.
	safePaths = map[string]bool{
		"/dev/null":    true,
		"/dev/zero":    true,
		"/dev/random":  true,
		"/dev/urandom": true,
		"/dev/stdin":   true,
		"/dev/stdout":  true,
		"/dev/stderr":  true,
	}
)

func NewExecTool(workingDir string, restrict bool, allowPaths ...[]*regexp.Regexp) (*ExecTool, error) {
	return NewExecToolWithConfig(workingDir, restrict, nil, allowPaths...)
}

func NewExecToolWithConfig(
	workingDir string,
	restrict bool,
	cfg *config.Config,
	allowPaths ...[]*regexp.Regexp,
) (*ExecTool, error) {
	denyPatterns := make([]*regexp.Regexp, 0)
	customAllowPatterns := make([]*regexp.Regexp, 0)
	var allowedPathPatterns []*regexp.Regexp
	allowRemote := true
	var allowedChatKinds []string
	allowNetwork := true
	isolationMode := "off"
	var maintenancePaths []string
	if len(allowPaths) > 0 {
		allowedPathPatterns = allowPaths[0]
	}

	if cfg != nil {
		execConfig := cfg.Tools.Exec
		enableDenyPatterns := execConfig.EnableDenyPatterns
		allowRemote = execConfig.AllowRemote
		allowedChatKinds = []string(execConfig.AllowedChatKinds)
		allowNetwork = execConfig.AllowNetwork
		isolationMode = strings.ToLower(strings.TrimSpace(execConfig.Isolation))
		maintenancePaths = append([]string(nil), execConfig.MaintenancePaths...)
		if enableDenyPatterns {
			denyPatterns = append(denyPatterns, defaultDenyPatterns...)
			if runtime.GOOS == "windows" {
				denyPatterns = append(denyPatterns, windowsDenyPatterns...)
			}
			if len(execConfig.CustomDenyPatterns) > 0 {
				logger.InfoCF("tools", "using custom deny patterns", map[string]any{
					"patterns": execConfig.CustomDenyPatterns,
				})
				for _, pattern := range execConfig.CustomDenyPatterns {
					re, err := regexp.Compile(pattern)
					if err != nil {
						return nil, fmt.Errorf("invalid custom deny pattern %q: %w", pattern, err)
					}
					denyPatterns = append(denyPatterns, re)
				}
			}
		} else {
			// If deny patterns are disabled, we won't add any patterns, allowing all commands.
			logger.WarnCF("tools", "deny patterns are disabled, all commands will be allowed", nil)
		}
		for _, pattern := range execConfig.CustomAllowPatterns {
			re, err := regexp.Compile(pattern)
			if err != nil {
				return nil, fmt.Errorf("invalid custom allow pattern %q: %w", pattern, err)
			}
			customAllowPatterns = append(customAllowPatterns, re)
		}
	} else {
		denyPatterns = append(denyPatterns, defaultDenyPatterns...)
		if runtime.GOOS == "windows" {
			denyPatterns = append(denyPatterns, windowsDenyPatterns...)
		}
	}

	var timeout time.Duration
	if cfg != nil && cfg.Tools.Exec.TimeoutSeconds > 0 {
		timeout = time.Duration(cfg.Tools.Exec.TimeoutSeconds) * time.Second
	}

	chatPolicy, err := newChatKindPolicy(allowedChatKinds)
	if err != nil {
		return nil, fmt.Errorf("invalid tools.exec.allowed_chat_kinds: %w", err)
	}
	switch isolationMode {
	case "":
		isolationMode = "preferred"
	case "off", "preferred", "required":
	default:
		return nil, fmt.Errorf("invalid tools.exec.isolation: %q", isolationMode)
	}

	protectedDirs := collectProtectedDirs(workingDir, cfg)

	return &ExecTool{
		workingDir:          workingDir,
		timeout:             timeout,
		denyPatterns:        denyPatterns,
		allowPatterns:       nil,
		customAllowPatterns: customAllowPatterns,
		allowedPathPatterns: allowedPathPatterns,
		protectedDirs:       protectedDirs,
		maintenancePaths:    maintenancePaths,
		chatPolicy:          chatPolicy,
		restrictToWorkspace: restrict,
		allowRemote:         allowRemote,
		allowNetwork:        allowNetwork,
		isolationMode:       isolationMode,
		sessionManager:      getSessionManager(),
	}, nil
}

func (t *ExecTool) Name() string {
	return "exec"
}

func (t *ExecTool) Description() string {
	return `Execute shell commands. Use background=true for long-running commands (returns sessionId). Use pty=true for interactive commands (can combine with background=true). Use poll/read/write/send-keys/kill with sessionId to manage background sessions. Sessions auto-cleanup 30 minutes after process exits; use kill to terminate early. Output buffer limit: 1MB.`
}

//nolint:dupl // Tool parameter schemas intentionally use similar JSON-schema map literals.
func (t *ExecTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"action": map[string]any{
				"type":        "string",
				"enum":        []string{"run", "list", "poll", "read", "write", "kill", "send-keys"},
				"description": "Action: run (execute command), list (show sessions), poll (check status), read (get output), write (send input), kill (terminate), send-keys (send keys to PTY)",
			},
			"command": map[string]any{
				"type":        "string",
				"description": "Shell command to execute (required for run)",
			},
			"sessionId": map[string]any{
				"type":        "string",
				"description": "Session ID (required for poll/read/write/kill/send-keys)",
			},
			"keys": map[string]any{
				"type":        "string",
				"description": "Key names for send-keys: up, down, left, right, enter, tab, escape, backspace, ctrl-c, ctrl-d, home, end, pageup, pagedown, f1-f12",
			},
			"data": map[string]any{
				"type":        "string",
				"description": "Data to write to stdin (required for write)",
			},
			"background": map[string]any{
				"type":        "string",
				"description": "Run in background immediately",
			},
			"pty": map[string]any{
				"type":        "string",
				"description": "Run in a pseudo-terminal (PTY) when available",
			},
			"cwd": map[string]any{
				"type":        "string",
				"description": "Working directory for the command",
			},
			"timeout": map[string]any{
				"type":        "integer",
				"description": "Timeout in seconds (0 = no timeout)",
			},
		},
		"required": []string{"action"},
	}
}

func (t *ExecTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	action, _ := args["action"].(string)
	if action == "" {
		return ErrorResult("action is required")
	}

	// GHSA-pv8c-p6jf-3fpp: block exec from remote channels (e.g. Telegram webhooks)
	// unless explicitly opted-in via config. Fail-closed: empty channel = blocked.
	if !t.allowRemote {
		channel := strings.TrimSpace(ToolChannel(ctx))
		if channel == "" || !constants.IsInternalChannel(channel) {
			return ErrorResult("exec is restricted to internal channels")
		}
	}
	if !t.chatPolicy.allows(ctx) {
		return ErrorResult("exec is restricted to private chats; group/public scripts are permanently disabled")
	}

	switch action {
	case "run":
		return t.executeRun(ctx, args)
	case "list":
		return t.executeList(ctx)
	case "poll":
		return t.executePoll(ctx, args)
	case "read":
		return t.executeRead(ctx, args)
	case "write":
		return t.executeWrite(ctx, args)
	case "kill":
		return t.executeKill(ctx, args)
	case "send-keys":
		return t.executeSendKeys(ctx, args)
	default:
		return ErrorResult(fmt.Sprintf("unknown action: %s", action))
	}
}

func (t *ExecTool) executeRun(ctx context.Context, args map[string]any) *ToolResult {
	command, ok := args["command"].(string)
	if !ok {
		return ErrorResult("command is required")
	}

	getBoolArg := func(key string) bool {
		switch v := args[key].(type) {
		case bool:
			return v
		case string:
			return v == "true"
		}
		return false
	}
	isPty := getBoolArg("pty")
	isBackground := getBoolArg("background")

	if isPty {
		if runtime.GOOS == "windows" {
			return ErrorResult("PTY is not supported on Windows. Use background=true without pty.")
		}
	}

	cwd := t.workingDir
	if wd, ok := args["cwd"].(string); ok && wd != "" {
		if t.restrictToWorkspace && t.workingDir != "" {
			resolvedWD, err := validatePathWithAllowPaths(wd, t.workingDir, true, t.allowedPathPatterns)
			if err != nil {
				return ErrorResult("Command blocked by safety guard (" + err.Error() + ")")
			}
			cwd = resolvedWD
		} else {
			cwd = wd
		}
	}

	if cwd == "" {
		wd, err := os.Getwd()
		if err == nil {
			cwd = wd
		}
	}

	if guardError := t.guardCommand(command, cwd); guardError != "" {
		return ErrorResult(guardError)
	}

	// Re-resolve symlinks immediately before execution to shrink the TOCTOU window
	// between validation and cmd.Dir assignment.
	if t.restrictToWorkspace && t.workingDir != "" && cwd != t.workingDir {
		resolved, err := filepath.EvalSymlinks(cwd)
		if err != nil {
			return ErrorResult(fmt.Sprintf("Command blocked by safety guard (path resolution failed: %v)", err))
		}
		if isAllowedPath(resolved, t.allowedPathPatterns) {
			cwd = resolved
		} else {
			absWorkspace, _ := filepath.Abs(t.workingDir)
			wsResolved, _ := filepath.EvalSymlinks(absWorkspace)
			if wsResolved == "" {
				wsResolved = absWorkspace
			}
			rel, err := filepath.Rel(wsResolved, resolved)
			if err != nil || !filepath.IsLocal(rel) {
				return ErrorResult("Command blocked by safety guard (working directory escaped workspace)")
			}
			cwd = resolved
		}
	}

	if approvedCWD := ToolApprovedCWD(ctx); approvedCWD != "" {
		actualCWD := filepath.Clean(cwd)
		if resolved, err := filepath.EvalSymlinks(actualCWD); err == nil {
			actualCWD = resolved
		} else if resolvedAncestor, ancestorErr := resolvePathAgainstExistingAncestor(actualCWD); ancestorErr == nil {
			actualCWD = resolvedAncestor
		}
		if filepath.Clean(actualCWD) != filepath.Clean(approvedCWD) {
			return ErrorResult("Command blocked by safety guard (working directory changed after approval)")
		}
	}

	if isBackground {
		return t.runBackground(ctx, command, cwd, isPty)
	}

	return t.runSync(ctx, command, cwd)
}

func (t *ExecTool) runSync(ctx context.Context, command, cwd string) *ToolResult {
	// timeout == 0 means no timeout
	var cmdCtx context.Context
	var cancel context.CancelFunc
	if t.timeout > 0 {
		cmdCtx, cancel = context.WithTimeout(ctx, t.timeout)
	} else {
		cmdCtx, cancel = context.WithCancel(ctx)
	}
	defer cancel()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(cmdCtx, "powershell", "-NoProfile", "-NonInteractive", "-Command", command)
	} else {
		cmd = exec.CommandContext(cmdCtx, "sh", "-c", command)
	}
	if cwd != "" {
		cmd.Dir = cwd
	}

	prepareCommandForTermination(cmd)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	// Route shell execution through the shared isolation entry point so exec tool
	// subprocesses receive the same isolation policy as other integrations.
	if err := isolation.StartExec(cmd, isolation.ExecStartOptions{
		Workspace:    t.workingDir,
		AllowNetwork: t.allowNetwork,
		Mode:         t.isolationMode,
	}); err != nil {
		return ErrorResult(fmt.Sprintf("failed to start command: %v", err))
	}

	done := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.ErrorCF("shell", "cmd.Wait goroutine panic recovered",
					map[string]any{
						"panic": fmt.Sprintf("%v", r),
						"stack": string(debug.Stack()),
					})
				done <- fmt.Errorf("panic in cmd.Wait: %v", r)
			}
		}()
		done <- cmd.Wait()
	}()

	var err error
	select {
	case err = <-done:
	case <-cmdCtx.Done():
		_ = terminateProcessTree(cmd)
		select {
		case err = <-done:
		case <-time.After(2 * time.Second):
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			err = <-done
		}
	}

	output := stdout.String()
	if stderr.Len() > 0 {
		output += "\nSTDERR:\n" + stderr.String()
	}

	if err != nil {
		if errors.Is(cmdCtx.Err(), context.DeadlineExceeded) {
			msg := fmt.Sprintf("Command timed out after %v", t.timeout)
			if output != "" {
				msg += "\n\nPartial output before timeout:\n" + output
			}
			return &ToolResult{
				ForLLM:  msg,
				ForUser: msg,
				IsError: true,
				Err:     fmt.Errorf("command timeout: %w", err),
			}
		}

		// Extract detailed exit information
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode := exitErr.ExitCode()
			output += fmt.Sprintf("\n\n[Command exited with code %d]", exitCode)

			// Add signal information if killed by signal (Unix)
			if exitCode == -1 {
				output += " (killed by signal)"
			}
		} else {
			output += fmt.Sprintf("\n\n[Command failed: %v]", err)
		}
	}

	if output == "" {
		output = "(no output)"
	}

	maxLen := 10000
	if len(output) > maxLen {
		output = output[:maxLen] + fmt.Sprintf("\n... (truncated, %d more chars)", len(output)-maxLen)
	}

	if err != nil {
		return &ToolResult{
			ForLLM:  output,
			ForUser: output,
			IsError: true,
		}
	}

	return &ToolResult{
		ForLLM:  output,
		ForUser: output,
		IsError: false,
	}
}

func (t *ExecTool) runBackground(ctx context.Context, command, cwd string, ptyEnabled bool) *ToolResult {
	sessionID := generateSessionID()
	session := &ProcessSession{
		ID:         sessionID,
		Command:    command,
		PTY:        ptyEnabled,
		Background: true,
		StartTime:  time.Now().Unix(),
		Status:     "running",
		ptyKeyMode: PtyKeyModeCSI,
	}

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", command)
	} else {
		cmd = exec.Command("sh", "-c", command)
	}
	if cwd != "" {
		cmd.Dir = cwd
	}

	prepareCommandForTermination(cmd)

	var stdoutReader io.ReadCloser
	var stderrReader io.ReadCloser
	var stdinWriter io.WriteCloser

	if ptyEnabled {
		ptmx, tty, err := pty.Open()
		if err != nil {
			return ErrorResult(fmt.Sprintf("failed to create PTY: %v", err))
		}

		cmd.Stdin = tty
		cmd.Stdout = tty
		cmd.Stderr = tty

		// For PTY, we need Setsid to create a new session.
		// Note: Setsid and Setpgid conflict, so we must replace SysProcAttr entirely.
		setSysProcAttrForPty(cmd)

		session.ptyMaster = ptmx
	} else {
		var err error
		stdoutReader, err = cmd.StdoutPipe()
		if err != nil {
			return ErrorResult(fmt.Sprintf("failed to create stdout pipe: %v", err))
		}
		stderrReader, err = cmd.StderrPipe()
		if err != nil {
			return ErrorResult(fmt.Sprintf("failed to create stderr pipe: %v", err))
		}
		stdinWriter, err = cmd.StdinPipe()
		if err != nil {
			return ErrorResult(fmt.Sprintf("failed to create stdin pipe: %v", err))
		}
		session.stdoutPipe = io.MultiReader(stdoutReader, stderrReader)
		session.stdinWriter = stdinWriter
	}

	// Background sessions use the same startup path so isolation stays consistent
	// with synchronous exec runs.
	if err := isolation.StartExec(cmd, isolation.ExecStartOptions{
		Workspace:    t.workingDir,
		AllowNetwork: t.allowNetwork,
		Mode:         t.isolationMode,
	}); err != nil {
		if session.ptyMaster != nil {
			_ = session.ptyMaster.Close()
		}
		return ErrorResult(fmt.Sprintf("failed to start command: %v", err))
	}

	session.PID = cmd.Process.Pid
	setSessionOwner(sessionID, callerSessionOwner(ctx))
	t.sessionManager.Add(session)

	session.outputBuffer = &bytes.Buffer{}

	// PTY mode: read from ptyMaster and wait for process
	// Note: On Linux, closing ptyMaster doesn't interrupt blocking Read() calls,
	// so we need cmd.Wait() in a separate goroutine to detect process exit.
	if session.PTY && session.ptyMaster != nil {
		go func() {
			defer func() {
				if r := recover(); r != nil {
					logger.ErrorCF("shell", "PTY cmd.Wait goroutine panic recovered",
						map[string]any{
							"panic": fmt.Sprintf("%v", r),
							"stack": string(debug.Stack()),
						})
					session.mu.Lock()
					session.Status = "error"
					session.mu.Unlock()
				}
			}()
			cmd.Wait() // Wait for process to exit
			session.mu.Lock()
			if cmd.ProcessState != nil {
				session.ExitCode = cmd.ProcessState.ExitCode()
			}
			session.Status = "done"
			session.mu.Unlock()
		}()

		go func() {
			defer func() {
				if r := recover(); r != nil {
					logger.ErrorCF("shell", "PTY read goroutine panic recovered",
						map[string]any{
							"panic": fmt.Sprintf("%v", r),
							"stack": string(debug.Stack()),
						})
				}
			}()
			buf := make([]byte, 4096)
			for {
				n, err := session.ptyMaster.Read(buf)
				if n > 0 {
					raw := string(buf[:n])
					if mode := detectPtyKeyMode(raw); mode != PtyKeyModeNotFound && mode != session.GetPtyKeyMode() {
						session.SetPtyKeyMode(mode)
					}

					session.mu.Lock()
					if session.outputBuffer.Len() >= maxOutputBufferSize {
						if !session.outputTruncated {
							session.outputBuffer.WriteString(outputTruncateMarker)
							session.outputTruncated = true
						}
					} else {
						session.outputBuffer.Write(buf[:n])
					}
					session.mu.Unlock()
				}
				if err != nil {
					break
				}
			}
		}()
	} else {
		// Non-PTY mode: single goroutine reads pipes.
		// When Read() returns EOF (pipe closed), we break.
		// When process exits, OS closes pipe write end → Read() returns EOF → we exit.
		go func() {
			defer func() {
				if r := recover(); r != nil {
					logger.ErrorCF("shell", "pipe read goroutine panic recovered",
						map[string]any{
							"panic": fmt.Sprintf("%v", r),
							"stack": string(debug.Stack()),
						})
				}
			}()
			buf := make([]byte, 4096)

			// Read stdout
			for {
				n, err := stdoutReader.Read(buf)
				if n > 0 {
					session.mu.Lock()
					if session.outputBuffer.Len() >= maxOutputBufferSize {
						if !session.outputTruncated {
							session.outputBuffer.WriteString(outputTruncateMarker)
							session.outputTruncated = true
						}
					} else {
						session.outputBuffer.Write(buf[:n])
					}
					session.mu.Unlock()
				}
				if err != nil {
					break
				}
			}

			// Read stderr
			for {
				n, err := stderrReader.Read(buf)
				if n > 0 {
					session.mu.Lock()
					if session.outputBuffer.Len() >= maxOutputBufferSize {
						if !session.outputTruncated {
							session.outputBuffer.WriteString(outputTruncateMarker)
							session.outputTruncated = true
						}
					} else {
						session.outputBuffer.Write(buf[:n])
					}
					session.mu.Unlock()
				}
				if err != nil {
					break
				}
			}

			// All pipes closed, get exit status
			if stdinWriter != nil {
				_ = stdinWriter.Close()
			}
			cmd.Wait()

			session.mu.Lock()
			if cmd.ProcessState != nil {
				session.ExitCode = cmd.ProcessState.ExitCode()
			}
			session.Status = "done"
			session.mu.Unlock()
		}()
	}

	resp := ExecResponse{
		SessionID: sessionID,
		Status:    "running",
	}
	data, err := json.Marshal(resp)
	if err != nil {
		return ErrorResult(err.Error())
	}
	return &ToolResult{
		ForLLM:  string(data),
		ForUser: fmt.Sprintf("Session %s started", sessionID),
		IsError: false,
	}
}

func (t *ExecTool) executeList(ctx context.Context) *ToolResult {
	caller := callerSessionOwner(ctx)
	allSessions := t.sessionManager.List()
	sessions := make([]SessionInfo, 0, len(allSessions))
	for _, s := range allSessions {
		if getSessionOwner(s.ID).matches(caller) {
			sessions = append(sessions, s)
		}
	}
	resp := ExecResponse{
		Sessions: sessions,
	}
	data, err := json.Marshal(resp)
	if err != nil {
		return ErrorResult(err.Error())
	}
	return &ToolResult{
		ForLLM:  string(data),
		ForUser: fmt.Sprintf("%d active sessions", len(sessions)),
		IsError: false,
	}
}

func (t *ExecTool) executePoll(ctx context.Context, args map[string]any) *ToolResult {
	sessionID, ok := args["sessionId"].(string)
	if !ok {
		return ErrorResult("sessionId is required")
	}

	session, err := t.sessionManager.Get(sessionID)
	if err != nil {
		if errors.Is(err, ErrSessionNotFound) {
			return ErrorResult(fmt.Sprintf("session not found: %s", sessionID))
		}
		return ErrorResult(err.Error())
	}
	if !getSessionOwner(sessionID).matches(callerSessionOwner(ctx)) {
		return ErrorResult(fmt.Sprintf("session not found: %s", sessionID))
	}

	resp := ExecResponse{
		SessionID: sessionID,
		Status:    session.GetStatus(),
		ExitCode:  session.GetExitCode(),
	}
	data, err := json.Marshal(resp)
	if err != nil {
		return ErrorResult(err.Error())
	}
	return &ToolResult{
		ForLLM:  string(data),
		IsError: false,
	}
}

func (t *ExecTool) executeRead(ctx context.Context, args map[string]any) *ToolResult {
	sessionID, ok := args["sessionId"].(string)
	if !ok {
		return ErrorResult("sessionId is required")
	}

	session, err := t.sessionManager.Get(sessionID)
	if err != nil {
		if errors.Is(err, ErrSessionNotFound) {
			return ErrorResult(fmt.Sprintf("session not found: %s", sessionID))
		}
		return ErrorResult(err.Error())
	}
	if !getSessionOwner(sessionID).matches(callerSessionOwner(ctx)) {
		return ErrorResult(fmt.Sprintf("session not found: %s", sessionID))
	}

	output := session.Read()

	resp := ExecResponse{
		SessionID: sessionID,
		Output:    output,
		Status:    session.GetStatus(),
	}
	data, err := json.Marshal(resp)
	if err != nil {
		return ErrorResult(err.Error())
	}
	return &ToolResult{
		ForLLM:  string(data),
		IsError: false,
	}
}

func (t *ExecTool) executeWrite(ctx context.Context, args map[string]any) *ToolResult {
	sessionID, ok := args["sessionId"].(string)
	if !ok {
		return ErrorResult("sessionId is required")
	}

	data, ok := args["data"].(string)
	if !ok {
		return ErrorResult("data is required")
	}

	session, err := t.sessionManager.Get(sessionID)
	if err != nil {
		if errors.Is(err, ErrSessionNotFound) {
			return ErrorResult(fmt.Sprintf("session not found: %s", sessionID))
		}
		return ErrorResult(err.Error())
	}
	if !getSessionOwner(sessionID).matches(callerSessionOwner(ctx)) {
		return ErrorResult(fmt.Sprintf("session not found: %s", sessionID))
	}

	if session.IsDone() {
		return ErrorResult(fmt.Sprintf("process already exited with code %d", session.GetExitCode()))
	}

	if err = session.Write(data); err != nil {
		if errors.Is(err, ErrSessionDone) {
			return ErrorResult(fmt.Sprintf("process already exited with code %d", session.GetExitCode()))
		}
		return ErrorResult(fmt.Sprintf("failed to write to session: %v", err))
	}

	resp := ExecResponse{
		SessionID: sessionID,
		Status:    session.GetStatus(),
	}
	respData, err := json.Marshal(resp)
	if err != nil {
		return ErrorResult(err.Error())
	}
	return &ToolResult{
		ForLLM:  string(respData),
		IsError: false,
	}
}

func (t *ExecTool) executeKill(ctx context.Context, args map[string]any) *ToolResult {
	sessionID, ok := args["sessionId"].(string)
	if !ok {
		return ErrorResult("sessionId is required")
	}

	session, err := t.sessionManager.Get(sessionID)
	if err != nil {
		if errors.Is(err, ErrSessionNotFound) {
			return ErrorResult(fmt.Sprintf("session not found: %s", sessionID))
		}
		return ErrorResult(err.Error())
	}
	if !getSessionOwner(sessionID).matches(callerSessionOwner(ctx)) {
		return ErrorResult(fmt.Sprintf("session not found: %s", sessionID))
	}

	if session.IsDone() {
		return ErrorResult(fmt.Sprintf("process already exited with code %d", session.GetExitCode()))
	}

	if err = session.Kill(); err != nil {
		return ErrorResult(fmt.Sprintf("failed to kill session: %v", err))
	}

	t.sessionManager.Remove(sessionID)
	deleteSessionOwner(sessionID)

	resp := ExecResponse{
		SessionID: sessionID,
		Status:    "done",
	}
	data, err := json.Marshal(resp)
	if err != nil {
		return ErrorResult(err.Error())
	}
	return &ToolResult{
		ForLLM:  string(data),
		ForUser: fmt.Sprintf("Session %s killed", sessionID),
		IsError: false,
	}
}

// keyMap maps key names to their escape sequences.
var keyMap = map[string]string{
	"enter":     "\r",
	"return":    "\r",
	"tab":       "\t",
	"escape":    "\x1b",
	"esc":       "\x1b",
	"space":     " ",
	"backspace": "\x7f",
	"bspace":    "\x7f",
	"up":        "\x1b[A",
	"down":      "\x1b[B",
	"right":     "\x1b[C",
	"left":      "\x1b[D",
	"home":      "\x1b[1~",
	"end":       "\x1b[4~",
	"pageup":    "\x1b[5~",
	"pagedown":  "\x1b[6~",
	"pgup":      "\x1b[5~",
	"pgdn":      "\x1b[6~",
	"insert":    "\x1b[2~",
	"ic":        "\x1b[2~",
	"delete":    "\x1b[3~",
	"del":       "\x1b[3~",
	"dc":        "\x1b[3~",
	"btab":      "\x1b[Z",
	"f1":        "\x1bOP",
	"f2":        "\x1bOQ",
	"f3":        "\x1bOR",
	"f4":        "\x1bOS",
	"f5":        "\x1b[15~",
	"f6":        "\x1b[17~",
	"f7":        "\x1b[18~",
	"f8":        "\x1b[19~",
	"f9":        "\x1b[20~",
	"f10":       "\x1b[21~",
	"f11":       "\x1b[23~",
	"f12":       "\x1b[24~",
}

// ss3KeysMap maps key names to SS3 escape sequences
var ss3KeysMap = map[string]string{
	"up":    "\x1bOA",
	"down":  "\x1bOB",
	"right": "\x1bOC",
	"left":  "\x1bOD",
	"home":  "\x1bOH",
	"end":   "\x1bOF",
}

func detectPtyKeyMode(raw string) PtyKeyMode {
	const SMKX = "\x1b[?1h"
	const RMKX = "\x1b[?1l"

	lastSmkx := strings.LastIndex(raw, SMKX)
	lastRmkx := strings.LastIndex(raw, RMKX)

	if lastSmkx == -1 && lastRmkx == -1 {
		return PtyKeyModeNotFound
	}

	if lastSmkx > lastRmkx {
		return PtyKeyModeSS3
	}
	return PtyKeyModeCSI
}

// encodeKeyToken encodes a single key token into its escape sequence.
// Supports:
//   - Named keys: "enter", "tab", "up", "ctrl-c", "alt-x", etc.
//   - Ctrl modifier: "ctrl-c" or "c-c" (sends Ctrl+char)
//   - Alt modifier: "alt-x" or "m-x" (sends ESC+char)
func encodeKeyToken(token string, ptyKeyMode PtyKeyMode) (string, error) {
	token = strings.ToLower(strings.TrimSpace(token))
	if token == "" {
		return "", nil
	}

	// Handle ctrl-X format (c-x)
	if strings.HasPrefix(token, "c-") {
		if len(token) != 3 {
			return "", fmt.Errorf("invalid ctrl key: %s", token)
		}
		char := token[2]
		if char >= 'a' && char <= 'z' {
			return string(rune(char) & 0x1f), nil // ctrl-a through ctrl-z
		}
		return "", fmt.Errorf("invalid ctrl key: %s", token)
	}

	// Handle ctrl-X format (ctrl-x)
	if strings.HasPrefix(token, "ctrl-") {
		if len(token) != 6 {
			return "", fmt.Errorf("invalid ctrl key: %s", token)
		}
		char := token[5]
		if char >= 'a' && char <= 'z' {
			return string(rune(char) & 0x1f), nil
		}
		return "", fmt.Errorf("invalid ctrl key: %s", token)
	}

	// Handle alt-X format (m-x or alt-x)
	if strings.HasPrefix(token, "m-") || strings.HasPrefix(token, "alt-") {
		var char string
		if strings.HasPrefix(token, "m-") {
			char = token[2:]
		} else {
			char = token[4:]
		}
		if len(char) == 1 {
			return "\x1b" + char, nil
		}
		return "", fmt.Errorf("invalid alt key: %s", token)
	}

	// Handle shift modifier for special keys (shift-up, shift-down, etc.)
	if strings.HasPrefix(token, "s-") || strings.HasPrefix(token, "shift-") {
		var key string
		if strings.HasPrefix(token, "s-") {
			key = token[2:]
		} else {
			key = token[6:]
		}
		// Apply shift modifier: for single-char keys, return uppercase
		if seq, ok := keyMap[key]; ok {
			// For escape sequences, we can't easily add shift
			// For single-char keys (letters), return uppercase
			if len(seq) == 1 {
				return strings.ToUpper(seq), nil
			}
			return seq, nil
		}
		return "", fmt.Errorf("unknown key with shift: %s", key)
	}

	if ptyKeyMode == PtyKeyModeSS3 {
		if seq, ok := ss3KeysMap[token]; ok {
			return seq, nil
		}
	}

	if seq, ok := keyMap[token]; ok {
		return seq, nil
	}

	return "", fmt.Errorf("unknown key: %s (use write action for text input)", token)
}

// encodeKeySequence encodes a slice of key tokens into a single string.
func encodeKeySequence(tokens []string, ptyKeyMode PtyKeyMode) (string, error) {
	var result string
	for _, token := range tokens {
		seq, err := encodeKeyToken(token, ptyKeyMode)
		if err != nil {
			return "", err
		}
		result += seq
	}
	return result, nil
}

func (t *ExecTool) executeSendKeys(ctx context.Context, args map[string]any) *ToolResult {
	sessionID, ok := args["sessionId"].(string)
	if !ok {
		return ErrorResult("sessionId is required")
	}

	keysStr, ok := args["keys"].(string)
	if !ok {
		return ErrorResult("keys must be a string")
	}

	if keysStr == "" {
		return ErrorResult("keys cannot be empty")
	}

	// Parse comma-separated key names
	keyNames := strings.Split(keysStr, ",")
	var keys []string
	for _, k := range keyNames {
		k = strings.TrimSpace(k)
		if k != "" {
			keys = append(keys, k)
		}
	}

	if len(keys) == 0 {
		return ErrorResult("keys cannot be empty")
	}

	session, err := t.sessionManager.Get(sessionID)
	if err != nil {
		if errors.Is(err, ErrSessionNotFound) {
			return ErrorResult(fmt.Sprintf("session not found: %s", sessionID))
		}
		return ErrorResult(err.Error())
	}
	if !getSessionOwner(sessionID).matches(callerSessionOwner(ctx)) {
		return ErrorResult(fmt.Sprintf("session not found: %s", sessionID))
	}

	ptyKeyMode := session.GetPtyKeyMode()

	data, err := encodeKeySequence(keys, ptyKeyMode)
	if err != nil {
		return ErrorResult(fmt.Sprintf("invalid key: %v", err))
	}

	if session.IsDone() {
		return ErrorResult(fmt.Sprintf("process already exited with code %d", session.GetExitCode()))
	}

	if err = session.Write(data); err != nil {
		if errors.Is(err, ErrSessionDone) {
			return ErrorResult(fmt.Sprintf("process already exited with code %d", session.GetExitCode()))
		}
		return ErrorResult(fmt.Sprintf("failed to send keys: %v", err))
	}

	resp := ExecResponse{
		SessionID: sessionID,
		Status:    "running",
		Output:    fmt.Sprintf("Sent keys: %v", keys),
	}
	respData, err := json.Marshal(resp)
	if err != nil {
		return ErrorResult(err.Error())
	}
	return &ToolResult{
		ForLLM:  string(respData),
		IsError: false,
	}
}

// expandPowerShellEnvVars expands environment variable syntax used by both
// PowerShell ($env:VAR) and CMD (%VAR%) to their actual values.
func expandPowerShellEnvVars(cmd string) string {
	// Handle PowerShell style: $env:VAR and ${env:VAR}
	rePs := regexp.MustCompile(`\$\{?env:(\w+)\}?`)
	cmd = rePs.ReplaceAllStringFunc(cmd, func(match string) string {
		varName := rePs.FindStringSubmatch(match)[1]
		if val := os.Getenv(varName); val != "" {
			return val
		}
		return match
	})

	// Handle CMD style: %VAR%
	reCmd := regexp.MustCompile(`%([^%]+)%`)
	return reCmd.ReplaceAllStringFunc(cmd, func(match string) string {
		varName := reCmd.FindStringSubmatch(match)[1]
		if val := os.Getenv(varName); val != "" {
			return val
		}
		return match
	})
}

func (t *ExecTool) commandMatchesAllowPattern(lower string) bool {
	for _, pattern := range t.allowPatterns {
		if pattern.MatchString(lower) {
			return true
		}
	}
	for _, pattern := range t.customAllowPatterns {
		if pattern.MatchString(lower) {
			return true
		}
	}
	return false
}

func (t *ExecTool) guardCommand(command, cwd string) string {
	cmd := strings.TrimSpace(command)
	if runtime.GOOS != "windows" {
		// The shell expands these before running; expand them here too so the
		// workspace boundary checks see the real target path.
		cmd = expandGuardPathVars(cmd, cwd)
	}
	lower := strings.ToLower(cmd)

	// Deny patterns always apply, even when a command matches a custom allow rule.
	// Custom allow rules can permit a command, but must not disable secret-safety
	// deny rules such as jq env access checks (#3079).
	for _, pattern := range t.denyPatterns {
		if pattern.MatchString(lower) {
			return "Command blocked by safety guard (dangerous pattern detected)"
		}
	}

	if len(t.allowPatterns) > 0 {
		if !t.commandMatchesAllowPattern(lower) {
			return "Command blocked by safety guard (not in allowlist)"
		}
	}

	// workspace/memory holds the long-term memory database and ledger. Scripts
	// may update data through sqlite3, but direct file deletion is refused.
	if guardError := t.guardProtectedDeletion(cmd, cwd); guardError != "" {
		return guardError
	}

	if t.restrictToWorkspace {
		// Bare "/" and ".." do not match the absolute-path scanner reliably;
		// block them before resolving individual path arguments.
		if bareParentPathPattern.MatchString(cmd) {
			return "Command blocked by safety guard (path traversal detected)"
		}
		if bareRootPathPattern.MatchString(cmd) {
			return "Command blocked by safety guard (path outside working dir)"
		}
		if guardError := t.guardDirectoryOptions(cmd); guardError != "" {
			return guardError
		}
		// Block path traversal patterns including .../.../ variants
		if regexp.MustCompile(`\.\.(?:[\\/]\.\.)*[\\/]`).MatchString(cmd) {
			return "Command blocked by safety guard (path traversal detected)"
		}

		cwdPath, err := filepath.Abs(cwd)
		if err != nil {
			return "Command blocked by safety guard (path resolution failed)"
		}

		// Web URL schemes whose path components (starting with //) should be exempt
		// from workspace sandbox checks. file: is intentionally excluded so that
		// file:// URIs are still validated against the workspace boundary.
		webSchemes := []string{"http:", "https:", "ftp:", "ftps:", "sftp:", "ssh:", "git:"}

		// On Windows, expand ~ and PowerShell environment variables ($env:VAR) before path checking
		if runtime.GOOS == "windows" {
			// Expand PowerShell environment variables ($env:VAR and ${env:VAR})
			cmd = expandPowerShellEnvVars(cmd)
			// Also expand ~ for completeness
			if home, err := os.UserHomeDir(); err == nil {
				cmd = strings.ReplaceAll(cmd, "~", filepath.FromSlash(home))
			}
		}

		matchIndices := absolutePathPattern.FindAllStringIndex(cmd, -1)

		for _, loc := range matchIndices {
			raw := cmd[loc[0]:loc[1]]

			// Skip URL path components that look like they're from web URLs.
			// When a URL like "https://github.com" is parsed, the regex captures
			// "//github.com" as a match (the path portion after "https:").
			// Use the exact match position (loc[0]) so that duplicate //path substrings
			// in the same command are each evaluated at their own position.
			if strings.HasPrefix(raw, "//") && loc[0] > 0 {
				before := cmd[:loc[0]]
				isWebURL := false

				for _, scheme := range webSchemes {
					if strings.HasSuffix(before, scheme) {
						isWebURL = true
						break
					}
				}

				if isWebURL {
					continue
				}
			}

			// Skip scheme-less URL paths like "wttr.in/Beijing".
			// When a /path is immediately preceded by a token that looks
			// like a domain name and that token does NOT exist as a local
			// filesystem entry, treat the path as part of a URL and skip
			// workspace sandbox validation.
			//
			// The local-path-exists guard prevents symlink bypass: if
			// "foo.bar" exists as a local symlink or directory, the path
			// still undergoes full workspace validation (see #2965).
			if loc[0] > 0 && raw[0] == '/' {
				// Find the token immediately before the "/".
				j := loc[0] - 1
				for j >= 0 && !isShellTokenBoundary(cmd[j]) {
					j--
				}
				token := cmd[j+1 : loc[0]]
				if strings.EqualFold(token, "file:") {
					// file:// is a local path; do not skip it as a URL.
				} else if looksLikeDomain(token) && !localPathExists(cwd, token) {
					continue
				}
			}

			p, err := commandPathAbs(commandPathTextFromMatch(cmd, loc[0], loc[1]), cwdPath)
			if err != nil {
				continue
			}

			// Windows-specific: normalize paths to block ADS and extended-length paths
			if runtime.GOOS == "windows" {
				// Strip \\?\ prefix (extended-length path)
				p = strings.TrimPrefix(p, `\\?\`)
				// Strip NTFS alternate data streams (only if colon is not at position 1 = drive letter)
				if idx := strings.Index(p, ":"); idx > 1 {
					p = p[:idx]
				}
			}

			// Check symlinks and junctions. If the target does not exist yet,
			// resolve its longest existing ancestor so a new file cannot be
			// created through a symlinked directory outside the workspace.
			resolved, err := filepath.EvalSymlinks(p)
			if err == nil {
				p = resolved
			} else if errors.Is(err, os.ErrNotExist) {
				resolvedAncestor, ancestorErr := resolvePathAgainstExistingAncestor(p)
				if ancestorErr != nil {
					return "Command blocked by safety guard (path resolution failed)"
				}
				p = resolvedAncestor
			} else {
				return "Command blocked by safety guard (path resolution failed)"
			}

			if safePaths[p] {
				continue
			}
			if isAllowedPath(p, t.allowedPathPatterns) || t.isAllowedMaintenancePath(p) {
				continue
			}

			rel, err := filepath.Rel(cwdPath, p)
			if err != nil {
				return "Command blocked by safety guard (path resolution failed)"
			}

			if strings.HasPrefix(rel, "..") {
				return "Command blocked by safety guard (path outside working dir)"
			}
		}
	}

	return ""
}

const protectedMemoryGuardMessage = "Command blocked by safety guard (workspace/memory is protected: use sqlite3 or scripts to modify data; direct deletion is not allowed)"

var (
	homePathVarPattern     = regexp.MustCompile(`(?i)\$\{HOME\}|\$HOME\b`)
	pwdPathVarPattern      = regexp.MustCompile(`(?i)\$\{PWD\}|\$PWD\b`)
	tildePathPattern       = regexp.MustCompile(`(^|[\s=:'"()])~([\s/'"]|$)`)
	bareRootPathPattern    = regexp.MustCompile(`(?:^|[\s'"=])/(?:$|[\s'"])`)
	bareParentPathPattern  = regexp.MustCompile(`(?:^|[\s/'"=])\.\.(?:$|[\s/'"])`)
	shellAssignmentPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
)

// expandGuardPathVars expands ~, $HOME and $PWD the way the shell would, so
// the workspace checks below cannot be bypassed by referencing the home or
// current directory indirectly.
func expandGuardPathVars(command, cwd string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		command = homePathVarPattern.ReplaceAllLiteralString(command, home)
		command = tildePathPattern.ReplaceAllStringFunc(command, func(match string) string {
			parts := tildePathPattern.FindStringSubmatch(match)
			if len(parts) != 3 {
				return match
			}
			return parts[1] + home + parts[2]
		})
	}
	if cwd != "" {
		command = pwdPathVarPattern.ReplaceAllLiteralString(command, cwd)
	}
	return command
}

// collectProtectedDirs returns the directories that may be modified through
// scripts but must not be removed by shell commands.
func collectProtectedDirs(workspace string, cfg *config.Config) []string {
	if strings.TrimSpace(workspace) == "" {
		return nil
	}
	workspaceAbs, err := filepath.Abs(workspace)
	if err != nil {
		return nil
	}
	candidates := []string{filepath.Join(workspaceAbs, "memory")}
	if cfg != nil {
		if dbPath := strings.TrimSpace(cfg.Memory.DBPath); dbPath != "" {
			if !filepath.IsAbs(dbPath) {
				dbPath = filepath.Join(workspaceAbs, dbPath)
			}
			candidates = append(candidates, filepath.Dir(filepath.Clean(dbPath)))
		}
	}

	seen := make(map[string]struct{}, len(candidates))
	dirs := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		candidate = filepath.Clean(candidate)
		if _, ok := seen[candidate]; ok {
			continue
		}
		seen[candidate] = struct{}{}
		dirs = append(dirs, candidate)
	}
	return dirs
}

// splitShellWords splits a command into words and shell operator tokens while
// honoring single/double quotes and backslash escapes. It is deliberately
// small: it only needs to be good enough to identify command names, arguments
// and redirection targets for the guards below.
func splitShellWords(command string) []string {
	words := make([]string, 0, 16)
	var current strings.Builder

	flush := func() {
		if current.Len() == 0 {
			return
		}
		words = append(words, current.String())
		current.Reset()
	}

	var quote byte
	for i := 0; i < len(command); i++ {
		c := command[i]
		if quote != 0 {
			if c == quote {
				quote = 0
				continue
			}
			if c == '\\' && quote == '"' && i+1 < len(command) {
				i++
				current.WriteByte(command[i])
				continue
			}
			current.WriteByte(c)
			continue
		}

		switch c {
		case '\'', '"':
			quote = c
		case '\\':
			if i+1 < len(command) {
				i++
				current.WriteByte(command[i])
			}
		case ' ', '\t', '\r':
			flush()
		case '\n', ';', '|', '&', '(', ')':
			flush()
			words = append(words, string(c))
			if i+1 < len(command) && command[i+1] == c {
				i++
			}
		case '>':
			flush()
			op := string(c)
			if i+1 < len(command) && (command[i+1] == '>' || command[i+1] == '|' || command[i+1] == '&') {
				i++
				op += string(command[i])
			}
			words = append(words, op)
		case '<':
			flush()
			words = append(words, string(c))
			if i+1 < len(command) && command[i+1] == c {
				i++
			}
		default:
			current.WriteByte(c)
		}
	}
	flush()
	return words
}

func isShellSeparator(word string) bool {
	switch word {
	case "\n", ";", "&", "|", "&&", "||", "(", ")":
		return true
	default:
		return false
	}
}

func splitShellSegments(command string) [][]string {
	words := splitShellWords(command)
	segments := make([][]string, 0, 4)
	start := 0
	for i, word := range words {
		if !isShellSeparator(word) {
			continue
		}
		if i > start {
			segments = append(segments, words[start:i])
		}
		start = i + 1
	}
	if start < len(words) {
		segments = append(segments, words[start:])
	}
	return segments
}

func isShellAssignment(word string) bool {
	return shellAssignmentPattern.MatchString(word)
}

func isShellFlag(word string) bool {
	return strings.HasPrefix(word, "-") && word != ""
}

func shellSegmentProgram(words []string) (string, []string) {
	i := 0
	for i < len(words) {
		word := words[i]
		if word == "" || isShellAssignment(word) {
			i++
			continue
		}
		prog := strings.ToLower(filepath.Base(word))
		switch prog {
		case "env":
			// Skip env options and assignments, including options that take a
			// separate value (-u NAME, -C DIR).
			i++
			for i < len(words) {
				switch words[i] {
				case "-u", "--unset", "-C", "--chdir", "-S", "--split-string":
					i += 2
					continue
				}
				if isShellFlag(words[i]) || isShellAssignment(words[i]) {
					i++
					continue
				}
				break
			}
		case "nice":
			i++
			if i < len(words) && (words[i] == "-n" || words[i] == "--adjustment") {
				i += 2
			} else {
				for i < len(words) && isShellFlag(words[i]) {
					i++
				}
			}
		case "command", "nohup", "time", "stdbuf", "exec":
			// Skip the wrapper and its flags; the wrapped command is the
			// program that matters for the guards.
			i++
			for i < len(words) && (isShellFlag(words[i]) || isShellAssignment(words[i])) {
				i++
			}
		default:
			return prog, words[i+1:]
		}
	}
	return "", nil
}

func nonFlagShellArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for _, arg := range args {
		if isShellFlag(arg) {
			continue
		}
		out = append(out, arg)
	}
	return out
}

func shellArgsContain(args []string, target string) bool {
	for _, arg := range args {
		if arg == target {
			return true
		}
	}
	return false
}

func findStartPaths(args []string) []string {
	paths := make([]string, 0, 2)
	for _, arg := range args {
		switch arg {
		case "-L", "-H", "-P":
			continue
		}
		if isShellFlag(arg) || arg == "!" || arg == "(" || arg == ")" {
			break
		}
		paths = append(paths, arg)
	}
	return paths
}

func pathTouchesProtected(candidate, protected string) bool {
	candidate = filepath.Clean(candidate)
	protected = filepath.Clean(protected)
	if rel, err := filepath.Rel(candidate, protected); err == nil {
		if rel == "." || filepath.IsLocal(rel) {
			return true
		}
	}
	if rel, err := filepath.Rel(protected, candidate); err == nil {
		if rel == "." || filepath.IsLocal(rel) {
			return true
		}
	}
	return false
}

func (t *ExecTool) matchesProtectedPath(raw, cwd string) bool {
	raw = strings.TrimSpace(raw)
	raw = strings.Trim(raw, `"'`)
	if raw == "" {
		return false
	}
	raw = strings.TrimPrefix(raw, "file://")
	// A bare glob at a directory that contains a protected directory would
	// expand to include it. We cannot expand the glob here, so treat the
	// parent directory as the target.
	if raw == "*" || raw == "./*" || raw == "**" || raw == "./**" {
		for _, protected := range t.protectedDirs {
			if pathTouchesProtected(cwd, protected) {
				return true
			}
		}
	}
	if !filepath.IsAbs(raw) {
		raw = filepath.Join(cwd, raw)
	}
	raw = filepath.Clean(raw)
	candidates := []string{raw}
	if resolved, err := resolvePathAgainstExistingAncestor(raw); err == nil && resolved != raw {
		candidates = append(candidates, resolved)
	}
	for _, protected := range t.protectedDirs {
		for _, candidate := range candidates {
			if pathTouchesProtected(candidate, protected) {
				return true
			}
			// Catch globs such as "memory*" without expanding them.
			if trimmed := strings.TrimRight(candidate, "*?"); trimmed != candidate && pathTouchesProtected(trimmed, protected) {
				return true
			}
		}
	}
	return false
}

func (t *ExecTool) textMentionsProtected(text string) bool {
	lower := strings.ToLower(text)
	for _, protected := range t.protectedDirs {
		if strings.Contains(lower, strings.ToLower(protected)) {
			return true
		}
		if strings.Contains(lower, strings.ToLower(filepath.Base(protected))) {
			return true
		}
	}
	return false
}

func targetDirectoryArgs(args []string) []string {
	var dirs []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-t" || arg == "--target-directory":
			if i+1 < len(args) {
				dirs = append(dirs, args[i+1])
				i++
			}
		case strings.HasPrefix(arg, "--target-directory="):
			dirs = append(dirs, strings.TrimPrefix(arg, "--target-directory="))
		case strings.HasPrefix(arg, "-t") && len(arg) > 2:
			dirs = append(dirs, strings.TrimPrefix(arg, "-t"))
		}
	}
	return dirs
}

func (t *ExecTool) checkProtectedSegment(words []string, cwd string) string {
	for i, word := range words {
		switch word {
		case ">", ">>", ">|", "&>":
			if i+1 < len(words) && t.matchesProtectedPath(words[i+1], cwd) {
				return protectedMemoryGuardMessage
			}
		}
	}

	prog, args := shellSegmentProgram(words)
	if prog == "" {
		return ""
	}

	switch prog {
	case "rm", "rmdir", "unlink", "shred", "truncate", "srm", "wipe":
		for _, arg := range args {
			if isShellFlag(arg) {
				continue
			}
			if t.matchesProtectedPath(arg, cwd) {
				return protectedMemoryGuardMessage
			}
		}
	case "mv":
		// Any path touched by mv is relevant: sources are removed and the
		// destination may be overwritten.
		for _, arg := range nonFlagShellArgs(args) {
			if t.matchesProtectedPath(arg, cwd) {
				return protectedMemoryGuardMessage
			}
		}
	case "cp", "install":
		// Copying over a database file replaces it. Only check the destination;
		// copying a protected file out as a backup stays allowed.
		for _, dir := range targetDirectoryArgs(args) {
			if t.matchesProtectedPath(dir, cwd) {
				return protectedMemoryGuardMessage
			}
		}
		paths := nonFlagShellArgs(args)
		if len(paths) > 0 && t.matchesProtectedPath(paths[len(paths)-1], cwd) {
			return protectedMemoryGuardMessage
		}
	case "ln":
		for _, dir := range targetDirectoryArgs(args) {
			if t.matchesProtectedPath(dir, cwd) {
				return protectedMemoryGuardMessage
			}
		}
		paths := nonFlagShellArgs(args)
		if len(paths) > 0 && t.matchesProtectedPath(paths[len(paths)-1], cwd) {
			return protectedMemoryGuardMessage
		}
	case "tee":
		for _, arg := range nonFlagShellArgs(args) {
			if t.matchesProtectedPath(arg, cwd) {
				return protectedMemoryGuardMessage
			}
		}
	case "sed", "perl", "ruby", "gawk", "awk":
		inPlace := false
		for _, arg := range args {
			if arg == "--in-place" || strings.HasPrefix(arg, "-i") || strings.HasPrefix(arg, "-pi") || strings.HasPrefix(arg, "-ni") {
				inPlace = true
				break
			}
		}
		if inPlace {
			for _, arg := range nonFlagShellArgs(args) {
				if t.matchesProtectedPath(arg, cwd) {
					return protectedMemoryGuardMessage
				}
			}
		}
	case "find":
		deletes := shellArgsContain(args, "-delete")
		if !deletes {
			for i, arg := range args {
				if arg != "-exec" && arg != "-execdir" || i+1 >= len(args) {
					continue
				}
				switch strings.ToLower(filepath.Base(args[i+1])) {
				case "rm", "unlink", "shred", "rmdir":
					deletes = true
				}
			}
		}
		if deletes {
			startPaths := findStartPaths(args)
			if len(startPaths) == 0 {
				startPaths = []string{"."}
			}
			for _, startPath := range startPaths {
				if t.matchesProtectedPath(startPath, cwd) {
					return protectedMemoryGuardMessage
				}
			}
		}
	case "rsync":
		for _, dir := range targetDirectoryArgs(args) {
			if t.matchesProtectedPath(dir, cwd) {
				return protectedMemoryGuardMessage
			}
		}
		paths := nonFlagShellArgs(args)
		if len(paths) > 0 && t.matchesProtectedPath(paths[len(paths)-1], cwd) {
			return protectedMemoryGuardMessage
		}
	case "sh", "bash", "dash", "zsh", "ksh", "fish":
		for i, arg := range args {
			if i+1 >= len(args) {
				break
			}
			// Match -c and combined forms such as -lc or -ec.
			isCommandFlag := arg == "-c" ||
				(strings.HasPrefix(arg, "-") &&
					!strings.HasPrefix(arg, "--") &&
					strings.Contains(arg, "c"))
			if !isCommandFlag {
				continue
			}
			if guardError := t.guardProtectedDeletion(args[i+1], cwd); guardError != "" {
				return guardError
			}
		}
	case "python", "python3", "node":
		joined := strings.Join(args, " ")
		lower := strings.ToLower(joined)
		deletes := strings.Contains(lower, "rmtree") ||
			strings.Contains(lower, "os.remove") ||
			strings.Contains(lower, "os.unlink") ||
			strings.Contains(lower, "fs.rm") ||
			strings.Contains(lower, "fs.unlink") ||
			strings.Contains(lower, "unlink(")
		if deletes && t.textMentionsProtected(joined) {
			return protectedMemoryGuardMessage
		}
	}
	return ""
}

// guardProtectedDeletion blocks direct file deletion under the protected
// memory directories. SQL updates through sqlite3 remain allowed.
func (t *ExecTool) guardProtectedDeletion(command, cwd string) string {
	if len(t.protectedDirs) == 0 {
		return ""
	}

	currentCwd := cwd
	for _, segment := range splitShellSegments(command) {
		if len(segment) == 0 {
			continue
		}
		prog, args := shellSegmentProgram(segment)
		switch prog {
		case "cd", "pushd":
			if len(args) == 0 || args[0] == "-" {
				if t.restrictToWorkspace {
					return "Command blocked by safety guard (working directory outside workspace)"
				}
				break
			}
			if t.restrictToWorkspace && t.workingDir != "" {
				resolved, err := validatePathWithAllowPaths(args[0], t.workingDir, true, t.allowedPathPatterns)
				if err != nil {
					maintenancePath, absErr := commandPathAbs(args[0], t.workingDir)
					if absErr != nil || !t.isAllowedMaintenancePath(maintenancePath) {
						return "Command blocked by safety guard (" + err.Error() + ")"
					}
					resolved = maintenancePath
				}
				currentCwd = resolved
			} else {
				nextCwd := args[0]
				if !filepath.IsAbs(nextCwd) {
					nextCwd = filepath.Join(currentCwd, nextCwd)
				}
				currentCwd = filepath.Clean(nextCwd)
			}
		case "popd":
			if t.restrictToWorkspace {
				return "Command blocked by safety guard (working directory change outside workspace)"
			}
		}
		if guardError := t.checkProtectedSegment(segment, currentCwd); guardError != "" {
			return guardError
		}
	}
	return ""
}

// guardDirectoryOptions validates directory-changing options such as
// "git -C DIR", "env -C DIR", "env --chdir=DIR", or "make -C DIR" against the
// workspace boundary.
func (t *ExecTool) guardDirectoryOptions(command string) string {
	if !t.restrictToWorkspace || t.workingDir == "" {
		return ""
	}
	for _, segment := range splitShellSegments(command) {
		for i := 0; i < len(segment); i++ {
			arg := segment[i]
			var target string
			switch {
			case arg == "-C" || arg == "--directory" || arg == "--cwd" || arg == "--chdir":
				if i+1 < len(segment) {
					target = segment[i+1]
					i++
				}
			case strings.HasPrefix(arg, "--directory="):
				target = strings.TrimPrefix(arg, "--directory=")
			case strings.HasPrefix(arg, "--cwd="):
				target = strings.TrimPrefix(arg, "--cwd=")
			case strings.HasPrefix(arg, "--chdir="):
				target = strings.TrimPrefix(arg, "--chdir=")
			case strings.HasPrefix(arg, "-C") && len(arg) > 2:
				target = strings.TrimPrefix(arg, "-C")
			default:
				continue
			}
			if target == "" || target == "-" {
				continue
			}
			if _, err := validatePathWithAllowPaths(target, t.workingDir, true, t.allowedPathPatterns); err != nil {
				return "Command blocked by safety guard (working directory outside workspace)"
			}
		}
	}
	return ""
}

func commandPathAbs(pathText, cwdPath string) (string, error) {
	if filepath.IsAbs(pathText) {
		return filepath.Abs(pathText)
	}
	return filepath.Abs(filepath.Join(cwdPath, pathText))
}

func commandPathTextFromMatch(cmd string, start, end int) string {
	raw := cmd[start:end]
	// file:///abs/path is a local path, not a URL. Strip the scheme so the
	// workspace check evaluates the absolute filesystem path. The regex can
	// match the slash after "file:" rather than the scheme itself.
	before := strings.ToLower(cmd[:start])
	if strings.HasSuffix(before, "file:") && strings.HasPrefix(raw, "//") {
		return strings.TrimPrefix(raw, "/")
	}
	if strings.HasPrefix(strings.ToLower(raw), "file://") {
		trimmed := strings.TrimPrefix(raw, "file://")
		if strings.HasPrefix(trimmed, "/") {
			return trimmed
		}
	}
	if !strings.HasPrefix(raw, "/") || isUnixAbsolutePathMatchStart(cmd, start) {
		return raw
	}

	tokenStart, tokenEnd := shellTokenBounds(cmd, start)
	prefix := cmd[tokenStart:start]
	// For --flag=rel/path, validate the value. For ambiguous attached option
	// forms like -isystem/path, keep the slash-starting path conservative.
	if eq := strings.IndexByte(prefix, '='); eq >= 0 {
		return cmd[tokenStart+eq+1 : tokenEnd]
	}
	if strings.HasPrefix(prefix, "-") {
		return raw
	}
	return cmd[tokenStart:tokenEnd]
}

func shellTokenBounds(cmd string, idx int) (int, int) {
	start := idx
	for start > 0 && !isShellTokenBoundary(cmd[start-1]) {
		start--
	}
	end := idx
	for end < len(cmd) && !isShellTokenBoundary(cmd[end]) {
		end++
	}
	return start, end
}

// isUnixAbsolutePathMatchStart returns true when a regex match beginning with
// "/" is actually an absolute path token, not the separator inside a relative
// path such as "skills/foo.py".
func isUnixAbsolutePathMatchStart(cmd string, idx int) bool {
	if idx <= 0 {
		return true
	}

	prev := cmd[idx-1]
	if isShellTokenBoundary(prev) || prev == '=' || prev == ',' || prev == '(' || prev == '[' || prev == '{' {
		return true
	}

	j := idx - 1
	for j >= 0 && !isShellTokenBoundary(cmd[j]) {
		j--
	}
	prefix := cmd[j+1 : idx]

	return strings.HasPrefix(prefix, "-") && !strings.Contains(prefix, "=")
}

// isShellTokenBoundary returns true when b is a byte that separates
// tokens in a shell command (space, tab, colon, semicolon, pipe, etc.).
func isShellTokenBoundary(b byte) bool {
	switch b {
	case ' ', '\t', ':', ';', '|', '&', '<', '>', '\'', '"', '`', '\n', '\r':
		return true
	}
	return false
}

// looksLikeDomain returns true when s looks like a DNS domain name:
// it contains at least one dot, starts with an alphanumeric character,
// and does not end with a common file extension.
func looksLikeDomain(s string) bool {
	if len(s) < 3 || !strings.ContainsRune(s, '.') {
		return false
	}
	first := s[0]
	if !((first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z') || (first >= '0' && first <= '9')) {
		return false
	}
	// Exclude tokens ending with common file/programming extensions,
	// e.g. "script.py", "main.go", "app.exe".
	if idx := strings.LastIndexByte(s, '.'); idx >= 0 {
		ext := strings.ToLower(s[idx+1:])
		if commonFileExtension(ext) {
			return false
		}
	}
	return true
}

// commonFileExtension returns true when ext is a file extension that
// strongly indicates a local file rather than a domain TLD.
func commonFileExtension(ext string) bool {
	switch ext {
	case "py", "js", "ts", "tsx", "jsx", "go", "rs", "rb", "php",
		"java", "c", "cpp", "h", "hpp", "cs", "swift", "kt", "scala",
		"sh", "bash", "zsh", "fish", "ps1", "bat", "cmd",
		"txt", "md", "rst", "log", "json", "yaml", "yml", "toml",
		"xml", "html", "css", "scss", "ini", "cfg", "conf", "env",
		"exe", "dll", "so", "dylib", "lib", "a", "o", "obj",
		"zip", "tar", "gz", "bz2", "xz", "7z", "rar",
		"png", "jpg", "jpeg", "gif", "svg", "ico", "bmp", "webp",
		"mp3", "mp4", "wav", "avi", "mov", "mkv", "flac",
		"pdf", "doc", "docx", "xls", "xlsx", "ppt", "pptx",
		"pub", "pem", "key", "crt", "cer", "p12", "pfx",
		"bak", "tmp", "swp", "lock",
		"ttf", "otf", "woff", "woff2", "eot",
		"deb", "rpm", "apk", "msi", "dmg",
		"sql", "sqlite", "db":
		return true
	}
	return false
}

// localPathExists returns true when the given token resolves to an
// existing filesystem entry relative to cwd.
func localPathExists(cwd, token string) bool {
	info, err := os.Lstat(filepath.Join(cwd, token))
	return err == nil && info != nil
}

func (t *ExecTool) SetTimeout(timeout time.Duration) {
	t.timeout = timeout
}

func (t *ExecTool) SetRestrictToWorkspace(restrict bool) {
	t.restrictToWorkspace = restrict
}

func (t *ExecTool) SetAllowPatterns(patterns []string) error {
	t.allowPatterns = make([]*regexp.Regexp, 0, len(patterns))
	for _, p := range patterns {
		re, err := regexp.Compile(p)
		if err != nil {
			return fmt.Errorf("invalid allow pattern %q: %w", p, err)
		}
		t.allowPatterns = append(t.allowPatterns, re)
	}
	return nil
}

// isAllowedMaintenancePath reports whether path is inside one of the
// owner-configured maintenance roots. These roots are only reachable from
// private chat exec calls because the chat-kind gate runs first.
func (t *ExecTool) isAllowedMaintenancePath(path string) bool {
	if len(t.maintenancePaths) == 0 {
		return false
	}
	candidate := filepath.Clean(path)
	for _, root := range t.maintenancePaths {
		cleanRoot := filepath.Clean(strings.TrimSpace(root))
		if cleanRoot == "" || !filepath.IsAbs(cleanRoot) {
			continue
		}
		rel, err := filepath.Rel(cleanRoot, candidate)
		if err == nil && (rel == "." || filepath.IsLocal(rel)) {
			return true
		}
	}
	return false
}
