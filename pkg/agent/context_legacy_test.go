package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/sipeed/picoclaw/pkg/providers"
)

type funcMockProvider struct {
	mu   sync.Mutex
	chat func(ctx context.Context, messages []providers.Message, tools []providers.ToolDefinition, model string, opts map[string]any) (*providers.LLMResponse, error)
}

func (p *funcMockProvider) Chat(
	ctx context.Context,
	messages []providers.Message,
	tools []providers.ToolDefinition,
	model string,
	opts map[string]any,
) (*providers.LLMResponse, error) {
	p.mu.Lock()
	fn := p.chat
	p.mu.Unlock()
	if fn == nil {
		return &providers.LLMResponse{Content: "summary"}, nil
	}
	return fn(ctx, messages, tools, model, opts)
}

func (p *funcMockProvider) GetDefaultModel() string {
	return "mock-model"
}

func TestLegacyContextManager_RoutesToOwningAgentSession(t *testing.T) {
	al, cleanup := newMultiAgentLoop(t, &mockProvider{})
	defer cleanup()

	alpha, ok := al.registry.GetAgent("alpha")
	if !ok {
		t.Fatal("alpha agent not found")
	}
	beta, ok := al.registry.GetAgent("beta")
	if !ok {
		t.Fatal("beta agent not found")
	}

	sessionKey := "agent:beta:telegram:direct:user-1"
	alpha.Sessions.SetHistory(sessionKey, []providers.Message{
		{Role: "user", Content: "wrong-agent"},
	})
	betaHistory := []providers.Message{
		{Role: "user", Content: "b1"},
		{Role: "assistant", Content: "b2"},
		{Role: "user", Content: "b3"},
		{Role: "assistant", Content: "b4"},
	}
	beta.Sessions.SetHistory(sessionKey, betaHistory)

	mgr := &legacyContextManager{al: al}
	resp, err := mgr.Assemble(context.Background(), &AssembleRequest{SessionKey: sessionKey})
	if err != nil {
		t.Fatalf("Assemble failed: %v", err)
	}
	if len(resp.History) != len(betaHistory) || resp.History[0].Content != "b1" {
		t.Fatalf("Assemble read wrong session history: %+v", resp.History)
	}

	if _, compressed := mgr.forceCompression(sessionKey); !compressed {
		t.Fatal("expected forceCompression to compress beta session")
	}
	if got := alpha.Sessions.GetHistory(sessionKey); len(got) != 1 || got[0].Content != "wrong-agent" {
		t.Fatalf("alpha session should remain untouched, got %+v", got)
	}
	if got := beta.Sessions.GetHistory(sessionKey); len(got) >= len(betaHistory) {
		t.Fatalf("expected beta session to be compressed, got %d messages", len(got))
	}
}

func TestLegacyContextManager_SummarizePreservesConcurrentMessages(t *testing.T) {
	provider := &funcMockProvider{}
	al, cleanup := newMultiAgentLoop(t, provider)
	defer cleanup()

	agent := al.registry.GetDefaultAgent()
	if agent == nil {
		t.Fatal("default agent not found")
	}

	sessionKey := "summarize-concurrent"
	history := make([]providers.Message, 0, 10)
	for i := range 10 {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		history = append(history, providers.Message{
			Role:    role,
			Content: fmt.Sprintf("msg-%d", i),
		})
	}
	agent.Sessions.SetHistory(sessionKey, history)

	var once sync.Once
	provider.chat = func(
		_ context.Context,
		_ []providers.Message,
		_ []providers.ToolDefinition,
		_ string,
		_ map[string]any,
	) (*providers.LLMResponse, error) {
		once.Do(func() {
			cur := append([]providers.Message(nil), agent.Sessions.GetHistory(sessionKey)...)
			cur = append(cur, providers.Message{Role: "user", Content: "concurrent-new-msg"})
			agent.Sessions.SetHistory(sessionKey, cur)
		})
		return &providers.LLMResponse{Content: "compact summary"}, nil
	}

	mgr := &legacyContextManager{al: al}
	mgr.summarizeSession(agent, sessionKey)

	got := agent.Sessions.GetHistory(sessionKey)
	found := false
	for _, msg := range got {
		if msg.Content == "concurrent-new-msg" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("concurrent message was truncated during summarization: %+v", got)
	}
}

func TestLegacyContextManager_NilLLMResponseDoesNotPanic(t *testing.T) {
	provider := &funcMockProvider{
		chat: func(
			_ context.Context,
			_ []providers.Message,
			_ []providers.ToolDefinition,
			_ string,
			_ map[string]any,
		) (*providers.LLMResponse, error) {
			return nil, nil
		},
	}
	al, cleanup := newMultiAgentLoop(t, provider)
	defer cleanup()

	agent := al.registry.GetDefaultAgent()
	if agent == nil {
		t.Fatal("default agent not found")
	}

	// More than maxSummarizationMessages (10) so summarizeSession also exercises the merge call.
	history := make([]providers.Message, 0, 18)
	for i := range 18 {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		history = append(history, providers.Message{
			Role:    role,
			Content: fmt.Sprintf("turn-%d", i),
		})
	}
	sessionKey := "nil-resp-test"
	agent.Sessions.SetHistory(sessionKey, history)

	mgr := &legacyContextManager{al: al}
	mgr.summarizeSession(agent, sessionKey)

	if summary := agent.Sessions.GetSummary(sessionKey); !strings.Contains(summary, "Conversation summary:") {
		t.Fatalf("expected fallback summary after (nil, nil) response, got %q", summary)
	}
}
