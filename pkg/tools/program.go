package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/constants"
	"github.com/sipeed/picoclaw/pkg/isolation"
)

// RunProgramTool executes an allowlisted program with a structured argv. It
// never invokes a shell, so shell metacharacters are passed as literal args.
// It is still a same-user process and must use the strict isolation profile.
type RunProgramTool struct {
	workingDir          string
	timeout             time.Duration
	allowRemote         bool
	allowNetwork        bool
	isolationMode       string
	allowedChatKinds    chatKindPolicy
	allowedPathPatterns []*regexp.Regexp
	allowedPrograms     map[string][]string
}

func NewRunProgramTool(
	workingDir string,
	restrict bool,
	cfg *config.Config,
	allowPaths ...[]*regexp.Regexp,
) (*RunProgramTool, error) {
	if cfg == nil {
		return nil, fmt.Errorf("run_program requires configuration")
	}
	var allowedPathPatterns []*regexp.Regexp
	if len(allowPaths) > 0 {
		allowedPathPatterns = allowPaths[0]
	}
	runCfg := cfg.Tools.RunProgram
	chatPolicy, err := newChatKindPolicy([]string(runCfg.AllowedChatKinds))
	if err != nil {
		return nil, fmt.Errorf("invalid tools.run_program.allowed_chat_kinds: %w", err)
	}
	mode := strings.ToLower(strings.TrimSpace(runCfg.Isolation))
	if mode == "" {
		mode = "preferred"
	}
	switch mode {
	case "off", "preferred", "required":
	default:
		return nil, fmt.Errorf("invalid tools.run_program.isolation: %q", mode)
	}
	programs := make(map[string][]string, len(runCfg.AllowedPrograms))
	for program, subcommands := range runCfg.AllowedPrograms {
		program = strings.ToLower(strings.TrimSpace(program))
		if program == "" {
			continue
		}
		programs[program] = append([]string(nil), subcommands...)
	}
	timeout := time.Duration(runCfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &RunProgramTool{
		workingDir:          workingDir,
		timeout:             timeout,
		allowRemote:         runCfg.AllowRemote,
		allowNetwork:        runCfg.AllowNetwork,
		isolationMode:       mode,
		allowedChatKinds:    chatPolicy,
		allowedPathPatterns: allowedPathPatterns,
		allowedPrograms:     programs,
	}, nil
}

func (t *RunProgramTool) Name() string { return "run_program" }

func (t *RunProgramTool) Description() string {
	return "Run an allowlisted program with an argument array. This tool never uses a shell; shell metacharacters are literal arguments. The program and its first argument must be allowlisted."
}

func (t *RunProgramTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"program": map[string]any{
				"type":        "string",
				"description": "Program name or path; must match tools.run_program.allowed_programs",
			},
			"args": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Argument array passed directly to the program",
			},
			"cwd": map[string]any{
				"type":        "string",
				"description": "Optional working directory inside the workspace",
			},
			"timeout": map[string]any{
				"type":        "integer",
				"description": "Timeout in seconds; 0 uses the configured default",
			},
		},
		"required": []string{"program", "args"},
	}
}

func (t *RunProgramTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	program, _ := args["program"].(string)
	program = strings.TrimSpace(program)
	if program == "" {
		return ErrorResult("program is required")
	}
	argv, errResult := parseProgramArgs(args["args"])
	if errResult != nil {
		return errResult
	}
	if !t.allowRemote {
		channel := ToolChannel(ctx)
		if channel == "" || !constants.IsInternalChannel(channel) {
			return ErrorResult("run_program is restricted to internal channels")
		}
	}
	if !t.allowedChatKinds.allows(ctx) {
		return ErrorResult("run_program is restricted to private chats; group/public scripts are permanently disabled")
	}

	allowed, ok := t.allowedPrograms[strings.ToLower(program)]
	if !ok {
		return ErrorResult(fmt.Sprintf("program %q is not allowlisted", program))
	}
	if !programArgsAllowed(argv, allowed) {
		return ErrorResult(fmt.Sprintf("program %q arguments are not allowlisted", program))
	}

	resolvedProgram, err := exec.LookPath(program)
	if err != nil {
		return ErrorResult(fmt.Sprintf("program %q not found: %v", program, err))
	}
	if t.workingDir != "" {
		progPath, err := filepath.EvalSymlinks(resolvedProgram)
		if err != nil {
			progPath, err = filepath.Abs(resolvedProgram)
			if err != nil {
				return ErrorResult(fmt.Sprintf("program %q path resolution failed: %v", program, err))
			}
		}
		wsPath, err := filepath.EvalSymlinks(t.workingDir)
		if err != nil {
			wsPath, err = filepath.Abs(t.workingDir)
			if err != nil {
				return ErrorResult(fmt.Sprintf("workspace path resolution failed: %v", err))
			}
		}
		if rel, err := filepath.Rel(wsPath, progPath); err == nil && filepath.IsLocal(rel) {
			return ErrorResult(fmt.Sprintf("program %q resolves inside workspace and is not allowed", program))
		}
	}

	cwd := t.workingDir
	if wd, ok := args["cwd"].(string); ok && strings.TrimSpace(wd) != "" {
		if t.workingDir == "" {
			return ErrorResult("working directory is not configured")
		}
		resolvedWD, err := validatePathWithAllowPaths(wd, t.workingDir, true, t.allowedPathPatterns)
		if err != nil {
			return ErrorResult("run_program cwd rejected: " + err.Error())
		}
		cwd = resolvedWD
	}

	timeout := t.timeout
	if seconds, ok := args["timeout"].(float64); ok && seconds > 0 {
		timeout = time.Duration(seconds) * time.Second
	}
	cmdCtx := ctx
	cancel := func() {}
	if timeout > 0 {
		cmdCtx, cancel = context.WithTimeout(ctx, timeout)
	}
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, resolvedProgram, argv...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	prepareCommandForTermination(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := isolation.StartExec(cmd, isolation.ExecStartOptions{
		Workspace:    t.workingDir,
		AllowNetwork: t.allowNetwork,
		Mode:         t.isolationMode,
	}); err != nil {
		return ErrorResult(fmt.Sprintf("failed to start program: %v", err))
	}

	waitDone := make(chan error, 1)
	go func() { waitDone <- cmd.Wait() }()
	var waitErr error
	select {
	case waitErr = <-waitDone:
	case <-cmdCtx.Done():
		_ = terminateProcessTree(cmd)
		waitErr = <-waitDone
	}
	output := stdout.String()
	if stderr.Len() > 0 {
		output += "\nSTDERR:\n" + stderr.String()
	}
	if waitErr != nil {
		if errors.Is(cmdCtx.Err(), context.DeadlineExceeded) {
			return ErrorResult(fmt.Sprintf("program timed out after %v\n%s", timeout, output))
		}
		output += fmt.Sprintf("\n[Program failed: %v]", waitErr)
	}
	if output == "" {
		output = "(no output)"
	}
	const maxLen = 10000
	if len(output) > maxLen {
		output = output[:maxLen] + fmt.Sprintf("\n... (truncated, %d more chars)", len(output)-maxLen)
	}
	if waitErr != nil {
		return &ToolResult{ForLLM: output, ForUser: output, IsError: true}
	}
	return &ToolResult{ForLLM: output, ForUser: output}
}

func parseProgramArgs(raw any) ([]string, *ToolResult) {
	switch values := raw.(type) {
	case []string:
		return values, nil
	case []any:
		result := make([]string, 0, len(values))
		for i, value := range values {
			text, ok := value.(string)
			if !ok {
				return nil, ErrorResult(fmt.Sprintf("args[%d] must be a string", i))
			}
			result = append(result, text)
		}
		return result, nil
	default:
		return nil, ErrorResult("args must be an array of strings")
	}
}

func programArgsAllowed(args, allowed []string) bool {
	if len(args) == 0 {
		return len(allowed) == 0
	}
	subcommand := args[0]
	for _, value := range allowed {
		if value == "*" || value == subcommand {
			return true
		}
	}
	return false
}
