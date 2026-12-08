package integrationtools

import (
	"context"
	"strings"
	"testing"
)

func TestPrivateOnlyToolsRejectGroupChats(t *testing.T) {
	ctx := WithToolChatKind(context.Background(), "group")
	tools := map[string]Tool{
		"find_skills":   &FindSkillsTool{},
		"install_skill": &InstallSkillTool{},
		"mcp":           &MCPTool{},
	}
	for name, tool := range tools {
		result := tool.Execute(ctx, map[string]any{"query": "q", "slug": "s"})
		if !result.IsError || !strings.Contains(result.ForLLM, "private-chat only") {
			t.Fatalf("%s group result = %+v, want private-chat denial", name, result)
		}
	}
}
