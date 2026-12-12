package agent

import (
	"context"
	"strings"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/grouphistory"
)

// injectGroupHistoryContext optionally prepends a bounded recent-message block
// to a group prompt. It is disabled unless tools.group_history.inject_into_context
// is explicitly enabled and the archive exists. The block is untrusted quoted
// data and is never treated as instructions.
func (al *AgentLoop) injectGroupHistoryContext(ctx context.Context, msg bus.InboundMessage) bus.InboundMessage {
	if al == nil || al.groupHistory == nil || al.cfg == nil {
		return msg
	}
	cfg := al.cfg.Tools.GroupHistory
	if !cfg.InjectIntoContext || !grouphistory.CaptureEnabled(msg.Channel) {
		return msg
	}
	chatType := strings.ToLower(strings.TrimSpace(msg.Context.ChatType))
	if chatType != "group" && chatType != "channel" {
		return msg
	}
	if strings.Contains(msg.Content, "<group_history_context>") {
		return msg
	}
	block, err := al.groupHistory.RecentContext(
		msg.Channel,
		"",
		msg.ChatID,
		cfg.EffectiveInjectRecentMessages(),
		cfg.EffectiveInjectMaxChars(),
	)
	if err != nil || block == "" {
		return msg
	}
	if strings.TrimSpace(msg.Content) == "" {
		msg.Content = block
	} else {
		msg.Content = block + "\n\n" + msg.Content
	}
	return msg
}
