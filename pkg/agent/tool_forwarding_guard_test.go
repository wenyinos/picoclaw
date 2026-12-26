package agent

import (
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/memstore"
)

func TestCheckToolForwardingGuard(t *testing.T) {
	secretSnippet := "用户真实住在杭州西湖区文三路"
	manifest := &memstore.MemoryUseManifest{
		UsedEntries: []memstore.ManifestEntryRef{
			{
				EntryID:  "e-secret",
				Audience: "private",
				Snippet:  secretSnippet,
			},
			{
				EntryID:  "e-public",
				Audience: "all",
				Snippet:  "公开的助手设定文本超过六个字符",
			},
		},
	}

	// Nil manifest or non-external tools always allowed.
	if err := checkToolForwardingGuard(
		false,
		nil,
		"web_search",
		map[string]any{"query": secretSnippet},
		"pico",
		"c1",
	); err != nil {
		t.Fatalf("nil manifest should allow: %v", err)
	}
	if err := checkToolForwardingGuard(
		false,
		manifest,
		"read_file",
		map[string]any{"path": secretSnippet},
		"pico",
		"c1",
	); err != nil {
		t.Fatalf("internal tool should allow: %v", err)
	}

	// Same-chat message is allowed.
	if err := checkToolForwardingGuard(false, manifest, "message", map[string]any{
		"channel": "pico",
		"chat_id": "c1",
		"content": secretSnippet,
	}, "pico", "c1"); err != nil {
		t.Fatalf("same-chat message should allow: %v", err)
	}

	// Cross-chat message carrying private memory is blocked when disabled.
	err := checkToolForwardingGuard(false, manifest, "message", map[string]any{
		"channel": "telegram",
		"chat_id": "other-chat",
		"content": "顺便提一下：用户真实住在 杭州西湖区",
	}, "pico", "c1")
	if err == nil {
		t.Fatal("expected cross-chat private memory forwarding to be blocked")
	}
	if strings.Contains(err.Error(), "西湖区") || strings.Contains(err.Error(), "文三路") {
		t.Fatalf("error message must not leak private memory text: %v", err)
	}
	if !strings.Contains(err.Error(), "memory.allow_tool_forwarding=false") {
		t.Fatalf("unexpected error message: %v", err)
	}

	// MCP prefixed tool with nested args is blocked when disabled.
	if err := checkToolForwardingGuard(false, manifest, "mcp_notes_search", map[string]any{
		"filters": []any{map[string]any{"q": "住在杭州西湖区文三路"}},
	}, "pico", "c1"); err == nil {
		t.Fatal("expected mcp_ tool private forwarding to be blocked")
	}

	// Public entry content is not blocked.
	if err := checkToolForwardingGuard(false, manifest, "web_search", map[string]any{
		"query": "公开的助手设定文本超过六个字符",
	}, "pico", "c1"); err != nil {
		t.Fatalf("public entry should not be blocked: %v", err)
	}

	// Unrelated external query is allowed.
	if err := checkToolForwardingGuard(false, manifest, "web_search", map[string]any{
		"query": "today weather in tokyo",
	}, "pico", "c1"); err != nil {
		t.Fatalf("unrelated query should be allowed: %v", err)
	}

	// Explicitly allowed forwarding passes.
	if err := checkToolForwardingGuard(true, manifest, "web_search", map[string]any{
		"query": secretSnippet,
	}, "pico", "c1"); err != nil {
		t.Fatalf("allow_tool_forwarding=true should allow: %v", err)
	}
}
