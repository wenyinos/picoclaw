// PicoClaw - Ultra-lightweight personal AI agent

package agent

import (
	"time"

	"github.com/sipeed/picoclaw/pkg/audio/asr"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
	"github.com/sipeed/picoclaw/pkg/tools"
)

func (al *AgentLoop) RegisterTool(tool tools.Tool) {
	registry := al.GetRegistry()
	for _, agentID := range registry.ListAgentIDs() {
		if agent, ok := registry.GetAgent(agentID); ok {
			agent.Tools.Register(tool)
		}
	}
}

func (al *AgentLoop) SetChannelManager(cm *channels.Manager) {
	al.channelManager = cm
	if cm != nil {
		cm.SetOutboundFailureResultHandler(func(msg bus.OutboundMessage, res channels.DeliveryResult) {
			if msg.Context.Raw != nil && msg.Context.Raw["outbox_replay"] == "1" {
				return
			}
			al.outboundOutbox.AddWithOutcome(msg, string(res.State))
		})
	}
}

func (al *AgentLoop) GetRegistry() *AgentRegistry {
	al.mu.RLock()
	defer al.mu.RUnlock()
	return al.registry
}

func (al *AgentLoop) GetConfig() *config.Config {
	al.mu.RLock()
	defer al.mu.RUnlock()
	return al.cfg
}

func (al *AgentLoop) SetMediaStore(s media.MediaStore) {
	al.mediaStore = s

	// Propagate store to all registered tools that can emit media.
	registry := al.GetRegistry()
	for _, agentID := range registry.ListAgentIDs() {
		if agent, ok := registry.GetAgent(agentID); ok {
			agent.Tools.SetMediaStore(s)
		}
	}
	registry.ForEachTool("send_tts", func(t tools.Tool) {
		if st, ok := t.(*tools.SendTTSTool); ok {
			st.SetMediaStore(s)
		}
	})
}

func (al *AgentLoop) SetTranscriber(t asr.Transcriber) {
	al.transcriber = t
}

// SetASRFileLinkResolver stores the gateway-provided resolver and propagates
// it to transcribe_audio tools so local workspace audio can be exposed as a
// temporary signed URL.
func (al *AgentLoop) SetASRFileLinkResolver(resolver asr.FileLinkResolver) {
	al.asrFileLinkResolver = resolver
	registry := al.GetRegistry()
	if registry == nil {
		return
	}
	registry.ForEachTool("transcribe_audio", func(t tools.Tool) {
		if tool, ok := t.(*tools.TranscribeAudioTool); ok {
			tool.SetFileLinkResolver(resolver)
		}
	})
}

func (al *AgentLoop) SetReloadFunc(fn func() error) {
	al.reloadFunc = fn
}

func (al *AgentLoop) RecordLastChannel(channel string) error {
	if al.state == nil {
		return nil
	}
	return al.state.SetLastChannel(channel)
}

func (al *AgentLoop) RecordLastChatID(chatID string) error {
	if al.state == nil {
		return nil
	}
	return al.state.SetLastChatID(chatID)
}

// RecordLastChatType records the chat type of the last active conversation so
// proactive delivery can skip shared (group/channel) chats.
func (al *AgentLoop) RecordLastChatType(chatType string) error {
	if al.state == nil || chatType == "" {
		return nil
	}
	return al.state.SetLastChatType(chatType)
}

// LastSeenAt returns the time of the last real inbound message. Zero means no
// activity has been recorded yet; callers must not treat it as "idle since the
// epoch".
func (al *AgentLoop) LastSeenAt() time.Time {
	if al.state == nil {
		return time.Time{}
	}
	return al.state.GetTimestamp()
}

// LastChatType returns the chat type of the last active conversation.
func (al *AgentLoop) LastChatType() string {
	if al.state == nil {
		return ""
	}
	return al.state.GetLastChatType()
}

func (al *AgentLoop) GetStartupInfo() map[string]any {
	info := make(map[string]any)

	registry := al.GetRegistry()
	agent := registry.GetDefaultAgent()
	if agent == nil {
		return info
	}

	// Tools info
	toolsList := agent.Tools.List()
	info["tools"] = map[string]any{
		"count": len(toolsList),
		"names": toolsList,
	}

	// Skills info
	info["skills"] = agent.ContextBuilder.GetSkillsInfo()

	// Agents info
	info["agents"] = map[string]any{
		"count": len(registry.ListAgentIDs()),
		"ids":   registry.ListAgentIDs(),
	}

	return info
}
