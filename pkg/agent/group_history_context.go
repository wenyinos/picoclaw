package agent

import (
	"context"
	"strings"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/grouphistory"
)

func (al *AgentLoop) supportsGroupHistory(channelName string) bool {
	if al == nil {
		return false
	}
	if al.channelManager != nil {
		if ch, ok := al.channelManager.GetChannel(channelName); ok && ch != nil {
			if _, hasProvider := ch.(channels.CapabilityProvider); hasProvider {
				return channels.SupportsCapability(ch, channels.CapabilityGroupHistory)
			}
		}
	}
	if al.cfg != nil {
		if bc := al.cfg.Channels.Get(channelName); bc != nil && strings.TrimSpace(bc.Type) != "" {
			return grouphistory.CaptureEnabled(bc.Type)
		}
	}
	return grouphistory.CaptureEnabled(channelName)
}

// injectGroupHistoryContext optionally prepends a bounded recent-message block
// to a group prompt. It is disabled unless tools.group_history.inject_into_context
// is explicitly enabled and the archive exists. The block is untrusted quoted
// data and is never treated as instructions.
func (al *AgentLoop) injectGroupHistoryContext(ctx context.Context, msg bus.InboundMessage) bus.InboundMessage {
	if al == nil || al.groupHistory == nil || al.cfg == nil {
		return msg
	}
	cfg := al.cfg.Tools.GroupHistory
	if !cfg.InjectIntoContext || !al.supportsGroupHistory(msg.Channel) {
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
