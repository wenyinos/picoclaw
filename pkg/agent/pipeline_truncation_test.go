package agent

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/providers"
	"github.com/sipeed/picoclaw/pkg/tools"
)

type partialLLMProvider struct {
	calls    int
	response *providers.LLMResponse
	err      error
}

func (p *partialLLMProvider) Chat(
	ctx context.Context,
	messages []providers.Message,
	tools []providers.ToolDefinition,
	model string,
	opts map[string]any,
) (*providers.LLMResponse, error) {
	p.calls++
	return p.response, p.err
}

func (p *partialLLMProvider) GetDefaultModel() string { return "mock-model" }

type countingTestTool struct {
	calls atomic.Int32
}

func (t *countingTestTool) Name() string { return "counting_test_tool" }
func (t *countingTestTool) Description() string {
	return "Counts tool executions in truncation regression tests"
}
func (t *countingTestTool) Parameters() map[string]any {
	return map[string]any{
		"type":       "object",
		"properties": map[string]any{"value": map[string]any{"type": "string"}},
	}
}
func (t *countingTestTool) Execute(ctx context.Context, args map[string]any) *tools.ToolResult {
	t.calls.Add(1)
	return tools.SilentResult("ok")
}

func TestCallLLM_PartialResponseDoesNotExecuteToolsOrFinalize(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, false, false, nil)
	msgBus := bus.NewMessageBus()
	tool := &countingTestTool{}
	provider := &partialLLMProvider{
		response: &providers.LLMResponse{
			Content:      "truncated answer",
			FinishReason: "truncated",
			Partial:      true,
			ToolCalls: []providers.ToolCall{{
				ID:        "call_1",
				Type:      "function",
				Name:      "counting_test_tool",
				Arguments: map[string]any{"value": "x"},
			}},
		},
	}
	al := NewAgentLoop(cfg, msgBus, provider)
	al.GetRegistry().GetDefaultAgent().Tools.Register(tool)

	got, err := al.runAgentLoop(
		context.Background(),
		al.GetRegistry().GetDefaultAgent(),
		configuredStreamingProcessOptions("pico"),
	)
	if err == nil {
		t.Fatal("expected partial response to return an error")
	}
	if got != "" {
		t.Fatalf("finalContent = %q, want empty for truncated response", got)
	}
	var truncErr *providers.StreamTruncatedError
	if !errors.As(err, &truncErr) {
		t.Fatalf("error = %v, want StreamTruncatedError in chain", err)
	}
	if tool.calls.Load() != 0 {
		t.Fatalf("tool executions = %d, want 0", tool.calls.Load())
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls = %d, want 1", provider.calls)
	}
	select {
	case outbound := <-msgBus.OutboundChan():
		t.Fatalf("unexpected outbound for truncated response: %#v", outbound)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestCallLLM_StreamTruncatedErrorDoesNotExecuteCollectedTools(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, false, false, nil)
	msgBus := bus.NewMessageBus()
	tool := &countingTestTool{}
	partial := &providers.LLMResponse{
		Content:      "truncated answer",
		FinishReason: "",
		Partial:      true,
		ToolCalls: []providers.ToolCall{{
			ID:        "call_1",
			Type:      "function",
			Name:      "counting_test_tool",
			Arguments: map[string]any{"value": "x"},
		}},
	}
	provider := &partialLLMProvider{
		response: partial,
		err: &providers.StreamTruncatedError{
			Provider: "test",
			Reason:   "stream ended before completion",
			Partial:  partial,
		},
	}
	al := NewAgentLoop(cfg, msgBus, provider)
	al.GetRegistry().GetDefaultAgent().Tools.Register(tool)

	got, err := al.runAgentLoop(
		context.Background(),
		al.GetRegistry().GetDefaultAgent(),
		configuredStreamingProcessOptions("pico"),
	)
	if err == nil {
		t.Fatal("expected stream truncation error")
	}
	if got != "" {
		t.Fatalf("finalContent = %q, want empty", got)
	}
	var truncErr *providers.StreamTruncatedError
	if !errors.As(err, &truncErr) {
		t.Fatalf("error = %v, want StreamTruncatedError in chain", err)
	}
	if tool.calls.Load() != 0 {
		t.Fatalf("tool executions = %d, want 0", tool.calls.Load())
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls = %d, want 1 (no automatic retry)", provider.calls)
	}
}
