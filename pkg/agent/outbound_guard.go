package agent

import (
	"regexp"
	"strings"

	"github.com/sipeed/picoclaw/pkg/bottext"
)

// toolMarkupPattern matches the textual tool protocol that providers
// occasionally leak into assistant prose. Incomplete opening tags are included
// on purpose: streaming previews can reach a chat before the closing tag.
var toolMarkupPattern = regexp.MustCompile(`(?i)</?(?:antml:|(?:run_code|function_calls|invoke|parameter|tool_calls?)\b)|\bantml:(?:function_calls|invoke|parameter)\b`)

// quotedToolTagPattern allows inline code that intentionally documents a tag.
var quotedToolTagPattern = regexp.MustCompile("`</?(?:run_code|function_calls|invoke|parameter|tool_calls?)>`")

// GuardAssistantText replaces assistant text containing raw tool-call markup
// with a localized notice. It deliberately does not echo the matched text,
// arguments, or a surrounding snippet.
func GuardAssistantText(text, language string) string {
	if strings.TrimSpace(text) == "" {
		return text
	}
	if !toolMarkupPattern.MatchString(text) {
		return text
	}
	if !toolMarkupPattern.MatchString(quotedToolTagPattern.ReplaceAllString(text, "")) {
		return text
	}
	return bottext.T(language, "guard.tool_markup")
}

func (al *AgentLoop) botLanguage() string {
	if al == nil {
		return bottext.DefaultLanguage
	}
	cfg := al.GetConfig()
	if cfg == nil {
		return bottext.DefaultLanguage
	}
	return bottext.Normalize(cfg.Agents.Defaults.BotLanguage)
}
