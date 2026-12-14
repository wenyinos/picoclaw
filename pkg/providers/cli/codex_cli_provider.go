package cliprovider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/sipeed/picoclaw/pkg/isolation"
)

// CodexCliProvider implements LLMProvider by wrapping the codex CLI as a subprocess.
type CodexCliProvider struct {
	command   string
	workspace string
}

// NewCodexCliProvider creates a new Codex CLI provider.
func NewCodexCliProvider(workspace string) *CodexCliProvider {
	return &CodexCliProvider{
		command:   "codex",
		workspace: workspace,
	}
}

// Chat implements LLMProvider.Chat by executing the codex CLI in non-interactive mode.
func (p *CodexCliProvider) Chat(
	ctx context.Context, messages []Message, tools []ToolDefinition, model string, options map[string]any,
) (*LLMResponse, error) {
	if p.command == "" {
		return nil, fmt.Errorf("codex command not configured")
	}

	prompt := p.buildPrompt(messages, tools)

	args := []string{
		"exec",
		"--json",
		"--dangerously-bypass-approvals-and-sandbox",
		"--skip-git-repo-check",
		"--color", "never",
	}
	if model != "" && model != "codex-cli" {
		args = append(args, "-m", model)
	}
	if p.workspace != "" {
		args = append(args, "-C", p.workspace)
	}
	args = append(args, "-") // read prompt from stdin

	cmd := exec.CommandContext(ctx, p.command, args...)
	cmd.Stdin = bytes.NewReader([]byte(prompt))

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	// Execute the CLI through the shared isolation wrapper so external provider
	// processes honor the configured isolation policy.
	runErr := isolation.Run(cmd)
	stdoutStr := stdout.String()
	stderrStr := strings.TrimSpace(stderr.String())

	var resp *LLMResponse
	var parseErr error
	if strings.TrimSpace(stdoutStr) != "" {
		resp, parseErr = p.parseJSONLEvents(stdoutStr)
	}

	// Parent cancellation/deadline always takes precedence over any buffered
	// stdout; the process was terminated, not completed.
	if ctxErr := ctx.Err(); ctxErr != nil {
		if resp != nil {
			markCodexPartial(resp, "truncated")
		}
		return resp, ctxErr
	}

	if runErr != nil {
		var exitErr error
		if stderrStr != "" {
			exitErr = fmt.Errorf("codex cli error: %s: %w", stderrStr, runErr)
		} else {
			exitErr = fmt.Errorf("codex cli error: %w", runErr)
		}
		// Non-zero exit with buffered stdout is a partial result, not success.
		if resp != nil && (resp.Content != "" || len(resp.ToolCalls) > 0) {
			markCodexPartial(resp, "error")
			if parseErr != nil {
				return resp, errors.Join(exitErr, parseErr)
			}
			return resp, exitErr
		}
		if parseErr != nil {
			return resp, errors.Join(exitErr, parseErr)
		}
		return nil, exitErr
	}
	if parseErr != nil {
		return resp, parseErr
	}
	if resp == nil {
		return &LLMResponse{Content: "", FinishReason: ""}, nil
	}
	return resp, nil
}

func markCodexPartial(resp *LLMResponse, finishReason string) {
	if resp == nil {
		return
	}
	resp.Partial = true
	if resp.FinishReason == "" || resp.FinishReason == "stop" || resp.FinishReason == "tool_calls" {
		resp.FinishReason = finishReason
	}
}

// GetDefaultModel returns the default model identifier.
func (p *CodexCliProvider) GetDefaultModel() string {
	return "codex-cli"
}

// buildPrompt converts messages to a prompt string for the Codex CLI.
// System messages are prepended as instructions since Codex CLI has no --system-prompt flag.
func (p *CodexCliProvider) buildPrompt(messages []Message, tools []ToolDefinition) string {
	var systemParts []string
	var conversationParts []string

	for _, msg := range messages {
		switch msg.Role {
		case "system":
			systemParts = append(systemParts, msg.Content)
		case "user":
			conversationParts = append(conversationParts, msg.Content)
		case "assistant":
			conversationParts = append(conversationParts, "Assistant: "+msg.Content)
		case "tool":
			conversationParts = append(conversationParts,
				fmt.Sprintf("[Tool Result for %s]: %s", msg.ToolCallID, msg.Content))
		}
	}

	var sb strings.Builder

	if len(systemParts) > 0 {
		sb.WriteString("## System Instructions\n\n")
		sb.WriteString(strings.Join(systemParts, "\n\n"))
		sb.WriteString("\n\n## Task\n\n")
	}

	if len(tools) > 0 {
		sb.WriteString(buildCLIToolsPrompt(tools))
		sb.WriteString("\n\n")
	}

	// Simplify single user message (no prefix)
	if len(conversationParts) == 1 && len(systemParts) == 0 && len(tools) == 0 {
		return conversationParts[0]
	}

	sb.WriteString(strings.Join(conversationParts, "\n"))
	return sb.String()
}

// codexEvent represents a single JSONL event from `codex exec --json`.
type codexEvent struct {
	Type     string          `json:"type"`
	ThreadID string          `json:"thread_id,omitempty"`
	Message  string          `json:"message,omitempty"`
	Item     *codexEventItem `json:"item,omitempty"`
	Usage    *codexUsage     `json:"usage,omitempty"`
	Error    *codexEventErr  `json:"error,omitempty"`
}

type codexEventItem struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Command  string `json:"command,omitempty"`
	Status   string `json:"status,omitempty"`
	ExitCode *int   `json:"exit_code,omitempty"`
	Output   string `json:"output,omitempty"`
}

type codexUsage struct {
	InputTokens       int `json:"input_tokens"`
	CachedInputTokens int `json:"cached_input_tokens"`
	OutputTokens      int `json:"output_tokens"`
}

type codexEventErr struct {
	Message string `json:"message"`
}

// parseJSONLEvents processes the JSONL output from codex exec --json.
func (p *CodexCliProvider) parseJSONLEvents(output string) (*LLMResponse, error) {
	var contentParts []string
	var usage *UsageInfo
	var lastError string
	var (
		sawFailure        bool
		sawTurnCompleted  bool
		sawEvent          bool
		lastLineMalformed bool
		lastMalformedErr  string
	)

	scanner := bufio.NewScanner(strings.NewReader(output))
	scanner.Buffer(make([]byte, 0, 1024*1024), 10*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		sawEvent = true

		var event codexEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			lastLineMalformed = true
			lastMalformedErr = err.Error()
			continue
		}
		lastLineMalformed = false

		switch event.Type {
		case "item.completed":
			if event.Item != nil && event.Item.Type == "agent_message" && event.Item.Text != "" {
				contentParts = append(contentParts, event.Item.Text)
			}
		case "turn.completed":
			sawTurnCompleted = true
			if event.Usage != nil {
				promptTokens := event.Usage.InputTokens + event.Usage.CachedInputTokens
				usage = &UsageInfo{
					PromptTokens:     promptTokens,
					CompletionTokens: event.Usage.OutputTokens,
					TotalTokens:      promptTokens + event.Usage.OutputTokens,
				}
			}
		case "error":
			sawFailure = true
			if strings.TrimSpace(event.Message) != "" {
				lastError = event.Message
			}
		case "turn.failed":
			sawFailure = true
			if event.Error != nil && strings.TrimSpace(event.Error.Message) != "" {
				lastError = event.Error.Message
			} else if strings.TrimSpace(lastError) == "" {
				lastError = "turn failed"
			}
		}
	}
	scanErr := scanner.Err()

	content := strings.Join(contentParts, "\n")
	hasPartial := strings.TrimSpace(content) != "" || usage != nil
	partialResp := func(reason string) *LLMResponse {
		return &LLMResponse{
			Content:      strings.TrimSpace(content),
			FinishReason: reason,
			Usage:        usage,
			Partial:      true,
		}
	}

	if scanErr != nil {
		var resp *LLMResponse
		if hasPartial {
			resp = partialResp("truncated")
		}
		return resp, fmt.Errorf("codex cli: truncated JSONL output: %w", scanErr)
	}
	if lastLineMalformed {
		var resp *LLMResponse
		if hasPartial {
			resp = partialResp("truncated")
		}
		return resp, fmt.Errorf("codex cli: truncated JSONL output: %s", lastMalformedErr)
	}

	if sawFailure {
		if strings.TrimSpace(lastError) == "" {
			lastError = "turn failed"
		}
		if hasPartial {
			return partialResp("error"), fmt.Errorf("codex cli: %s", lastError)
		}
		return nil, fmt.Errorf("codex cli: %s", lastError)
	}

	if !sawTurnCompleted {
		if !sawEvent {
			// Empty output: preserve the existing "no events" behavior; callers
			// that care about process exit status still see it from Chat.
			return &LLMResponse{Content: "", FinishReason: ""}, nil
		}
		if hasPartial {
			return partialResp("truncated"), fmt.Errorf("codex cli: stream ended before turn.completed")
		}
		return nil, fmt.Errorf("codex cli: stream ended before turn.completed")
	}

	// Complete success: extract tool calls from response text (same pattern as
	// ClaudeCliProvider).
	toolCalls := extractToolCallsFromText(content)
	finishReason := "stop"
	if len(toolCalls) > 0 {
		finishReason = "tool_calls"
		content = stripToolCallsFromText(content)
	}

	return &LLMResponse{
		Content:      strings.TrimSpace(content),
		ToolCalls:    toolCalls,
		FinishReason: finishReason,
		Usage:        usage,
	}, nil
}
