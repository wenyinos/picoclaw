package tools

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/memstore"
	toolshared "github.com/sipeed/picoclaw/pkg/tools/shared"
)

func boundaryToolContext(channel, channelType string) context.Context {
	ctx := toolshared.WithToolContext(context.Background(), channel, "chat1")
	ctx = toolshared.WithToolChatKind(ctx, "private")
	return toolshared.WithToolChannelType(ctx, channelType)
}

func TestMemoryToolBoundaryProposalOnlyFromAllowedWebChat(t *testing.T) {
	workspace := t.TempDir()
	tool := NewMemoryTool(workspace, "memory/memory.db", false).
		WithChannels(nil, false).
		WithBoundaryProposalChannels([]string{"webchat"})

	res := tool.Execute(boundaryToolContext("webchat", "pico"), map[string]any{
		"action": "add", "text": "以后不要在公开渠道提亲密称呼", "layer": "boundary",
	})
	if res.IsError {
		t.Fatalf("web chat boundary proposal failed: %s", res.ForLLM)
	}
	if !strings.Contains(res.ForLLM, "boundary change proposed") {
		t.Fatalf("proposal response = %q", res.ForLLM)
	}

	res = tool.Execute(boundaryToolContext("qq", "qq"), map[string]any{
		"action": "add", "text": "IM 不能写边界", "layer": "boundary",
	})
	if !res.IsError || !strings.Contains(res.ForLLM, "allowed web chat") {
		t.Fatalf("IM boundary proposal = error=%v content=%q", res.IsError, res.ForLLM)
	}
}

func TestMemoryToolBoundaryCorrectionProposal(t *testing.T) {
	workspace := t.TempDir()
	store, err := memstore.Open(filepath.Join(workspace, "memory", "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	added, err := store.Add(context.Background(), memstore.AddInput{
		Text: "旧边界", Layer: memstore.LayerBoundary, Audience: "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	tool := NewMemoryTool(workspace, "memory/memory.db", false).
		WithChannels(nil, false).
		WithBoundaryProposalChannels([]string{"webchat"})

	res := tool.Execute(boundaryToolContext("webchat", "pico"), map[string]any{
		"action": "correct", "id": added.Entry.ID, "text": "新边界",
	})
	if res.IsError {
		t.Fatalf("web chat boundary correction proposal failed: %s", res.ForLLM)
	}
	if !strings.Contains(res.ForLLM, "boundary change proposed") {
		t.Fatalf("correction response = %q", res.ForLLM)
	}
	old, err := store.Get(context.Background(), added.Entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	if old.Status != memstore.StatusActive || old.Text != "旧边界" {
		t.Fatalf("proposal changed live boundary early: %+v", old)
	}
}
