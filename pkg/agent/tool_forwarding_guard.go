package agent

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/memstore"
)

const minForwardingMatchRunes = 6

var externalForwardingTools = map[string]struct{}{
	"web_search":        {},
	"web_fetch":         {},
	"download_file":     {},
	"spawn":             {},
	"subagent":          {},
	"zhihu_site_search": {},
	"zhihu_hotlist":     {},
	"zhihu_zhida":       {},
	"zhihu_knowledge":   {},
	"zhihu_tools":       {},
}

func isExternalForwardingTool(
	toolName string,
	args map[string]any,
	currentChannel, currentChatID string,
) bool {
	name := strings.ToLower(strings.TrimSpace(toolName))
	if name == "" {
		return false
	}
	if strings.HasPrefix(name, "mcp_") {
		return true
	}
	if name == "message" {
		targetChannel := strings.TrimSpace(stringArg(args, "channel"))
		targetChatID := strings.TrimSpace(stringArg(args, "chat_id"))
		curChannel := strings.TrimSpace(currentChannel)
		curChatID := strings.TrimSpace(currentChatID)
		if targetChannel == "" {
			targetChannel = curChannel
		}
		if targetChatID == "" {
			targetChatID = curChatID
		}
		return !strings.EqualFold(targetChannel, curChannel) || targetChatID != curChatID
	}
	_, ok := externalForwardingTools[name]
	return ok
}

func stringArg(args map[string]any, key string) string {
	if args == nil {
		return ""
	}
	raw, ok := args[key]
	if !ok || raw == nil {
		return ""
	}
	s, ok := raw.(string)
	if !ok {
		return ""
	}
	return s
}

// checkToolForwardingGuard prevents private long-term memory snippets from
// being forwarded to external tools when memory.allow_tool_forwarding is false.
// Neither audit logs nor error messages ever contain memory text.
func checkToolForwardingGuard(
	allowToolForwarding bool,
	manifest *memstore.MemoryUseManifest,
	toolName string,
	args map[string]any,
	currentChannel, currentChatID string,
) error {
	if manifest == nil || !manifest.HasPrivateEntries() {
		return nil
	}
	if !isExternalForwardingTool(toolName, args, currentChannel, currentChatID) {
		return nil
	}
	privateEntries := manifest.PrivateEntries()
	if allowToolForwarding {
		logger.InfoCF("memory", "memory tool forwarding allowed", map[string]any{
			"tool":          toolName,
			"private_count": len(privateEntries),
		})
		return nil
	}

	argTexts := make([]string, 0)
	collectArgStrings(args, &argTexts)
	if len(argTexts) == 0 {
		return nil
	}
	normalizedArgs := make([]string, 0, len(argTexts))
	for _, s := range argTexts {
		if norm := normalizeForForwardingMatch(s); norm != "" {
			normalizedArgs = append(normalizedArgs, norm)
		}
	}
	if len(normalizedArgs) == 0 {
		return nil
	}

	for _, entry := range privateEntries {
		needle := normalizeForForwardingMatch(entry.Snippet)
		if utf8.RuneCountInString(needle) < minForwardingMatchRunes {
			continue
		}
		for _, hay := range normalizedArgs {
			if strings.Contains(hay, needle) || matchesPrivateSnippetWindow(hay, needle) {
				logger.WarnCF("memory", "memory tool forwarding blocked", map[string]any{
					"tool":     toolName,
					"entry_id": entry.EntryID,
				})
				return fmt.Errorf(
					"blocked: private memory forwarding to external tool %q is disabled (memory.allow_tool_forwarding=false)",
					toolName,
				)
			}
		}
	}
	return nil
}

func collectArgStrings(v any, out *[]string) {
	switch val := v.(type) {
	case string:
		if strings.TrimSpace(val) != "" {
			*out = append(*out, val)
		}
	case []any:
		for _, item := range val {
			collectArgStrings(item, out)
		}
	case []string:
		for _, item := range val {
			if strings.TrimSpace(item) != "" {
				*out = append(*out, item)
			}
		}
	case map[string]any:
		for _, item := range val {
			collectArgStrings(item, out)
		}
	case map[string]string:
		for _, item := range val {
			if strings.TrimSpace(item) != "" {
				*out = append(*out, item)
			}
		}
	}
}

func normalizeForForwardingMatch(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		if unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// matchesPrivateSnippetWindow catches cases where the model forwards a
// significant substring (>= 6 runes) extracted from a longer private snippet.
func matchesPrivateSnippetWindow(hay, needle string) bool {
	if utf8.RuneCountInString(hay) < minForwardingMatchRunes {
		return false
	}
	nRunes := []rune(needle)
	if len(nRunes) <= minForwardingMatchRunes {
		return false
	}
	// Check whether any sliding window of minForwardingMatchRunes from needle
	// appears in hay.
	limit := len(nRunes) - minForwardingMatchRunes
	for i := 0; i <= limit; i++ {
		if strings.Contains(hay, string(nRunes[i:i+minForwardingMatchRunes])) {
			return true
		}
	}
	return false
}
