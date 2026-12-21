package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/providers"
	"github.com/sipeed/picoclaw/pkg/session"
	"github.com/sipeed/picoclaw/pkg/tools"
)

func TestInferSkillNamesFromToolCall_ReadFileSkillMarkdown(t *testing.T) {
	workspace := t.TempDir()
	skillDir := filepath.Join(workspace, "skills", "three-one")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(skillDir, "SKILL.md"),
		[]byte("---\nname: three-one\ndescription: test\n---\n# Three One\n"),
		0o644,
	); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	cb := NewContextBuilder(workspace)
	ts := &turnState{
		workspace: workspace,
		agent: &AgentInstance{
			Workspace:      workspace,
			ContextBuilder: cb,
		},
	}

	got := inferSkillNamesFromToolCall(ts, "read_file", map[string]any{
		"path": filepath.Join(workspace, "skills", "three-one", "SKILL.md"),
	})
	if len(got) != 1 || got[0] != "three-one" {
		t.Fatalf("inferSkillNamesFromToolCall = %v, want [three-one]", got)
	}
}

func TestInferSkillNamesFromToolCall_NonSkillFileIgnored(t *testing.T) {
	workspace := t.TempDir()
	ts := &turnState{workspace: workspace}

	got := inferSkillNamesFromToolCall(ts, "read_file", map[string]any{
		"path": filepath.Join(workspace, "README.md"),
	})
	if len(got) != 0 {
		t.Fatalf("inferSkillNamesFromToolCall = %v, want empty", got)
	}
}

type respondWithUserTextHook struct {
	text string
}

func (h *respondWithUserTextHook) BeforeTool(
	_ context.Context,
	call *ToolCallHookRequest,
) (*ToolCallHookRequest, HookDecision, error) {
	next := call.Clone()
	next.HookResult = &tools.ToolResult{
		ForLLM:          "handled by hook",
		ForUser:         h.text,
		Silent:          false,
		ResponseHandled: true,
	}
	return next, HookDecision{Action: HookActionRespond}, nil
}

func (h *respondWithUserTextHook) AfterTool(
	_ context.Context,
	resp *ToolResultHookResponse,
) (*ToolResultHookResponse, HookDecision, error) {
	return resp, HookDecision{Action: HookActionContinue}, nil
}

func TestExecuteTools_HookActionRespondPreservesOutboundMetadata(t *testing.T) {
	workspace := t.TempDir()
	msgBus := bus.NewMessageBus()
	defer msgBus.Close()

	hm := NewHookManager(nil)
	if err := hm.Mount(HookRegistration{
		Name: "respond-user-text",
		Hook: &respondWithUserTextHook{text: "hook user reply"},
	}); err != nil {
		t.Fatalf("Mount: %v", err)
	}

	cfg := config.DefaultConfig()
	al := &AgentLoop{
		bus:   msgBus,
		cfg:   cfg,
		hooks: hm,
	}
	p := &Pipeline{
		al:  al,
		Cfg: cfg,
	}

	scope := &session.SessionScope{
		Version:    session.ScopeVersionV1,
		AgentID:    "agent-main",
		Channel:    "telegram",
		Account:    "bot-1",
		Dimensions: []string{"chat"},
		Values:     map[string]string{"chat": "chat-42"},
	}
	inboundCtx := &bus.InboundContext{
		Channel:          "telegram",
		ChatID:           "chat-42",
		ChatType:         "group",
		MessageID:        "msg-99",
		ReplyToMessageID: "msg-88",
	}
	ts := &turnState{
		workspace:  workspace,
		channel:    "telegram",
		chatID:     "chat-42",
		sessionKey: "agent:agent-main:telegram:group:chat-42",
		agent: &AgentInstance{
			ID:        "agent-main",
			Workspace: workspace,
			Tools:     tools.NewToolRegistry(),
		},
		opts: processOptions{
			Channel:      "telegram",
			ChatID:       "chat-42",
			SendResponse: true,
			NoHistory:    true,
			Dispatch: DispatchRequest{
				InboundContext: inboundCtx,
				SessionScope:   scope,
			},
		},
	}
	exec := &turnExecution{
		allResponsesHandled: true,
		normalizedToolCalls: []providers.ToolCall{
			{
				ID:        "call-1",
				Name:      "echo",
				Arguments: map[string]any{"text": "hi"},
			},
		},
	}

	ctrl := p.ExecuteTools(context.Background(), context.Background(), ts, exec, 1)
	if ctrl != ToolControlBreak {
		t.Fatalf("ExecuteTools control = %v, want %v", ctrl, ToolControlBreak)
	}

	var got bus.OutboundMessage
	select {
	case got = <-msgBus.OutboundChan():
	default:
		t.Fatal("expected outbound message from HookActionRespond")
	}

	if got.Content != "hook user reply" {
		t.Fatalf("Content = %q, want %q", got.Content, "hook user reply")
	}
	if got.Channel != "telegram" || got.ChatID != "chat-42" {
		t.Fatalf("Channel/ChatID = %q/%q, want telegram/chat-42", got.Channel, got.ChatID)
	}
	if got.Context.ChatType != "group" {
		t.Fatalf("ChatType = %q, want group", got.Context.ChatType)
	}
	if got.AgentID != "agent-main" {
		t.Fatalf("AgentID = %q, want agent-main", got.AgentID)
	}
	if got.SessionKey != ts.sessionKey {
		t.Fatalf("SessionKey = %q, want %q", got.SessionKey, ts.sessionKey)
	}
	if got.Scope == nil || got.Scope.AgentID != "agent-main" || got.Scope.Channel != "telegram" {
		t.Fatalf("Scope = %+v, want preserved session scope", got.Scope)
	}
	if got.Context.ReplyToMessageID != "msg-88" {
		t.Fatalf("ReplyToMessageID = %q, want msg-88", got.Context.ReplyToMessageID)
	}
	if got.Context.Raw["is_tool_call"] != "true" {
		t.Fatalf("Raw[is_tool_call] = %q, want true", got.Context.Raw["is_tool_call"])
	}
}
