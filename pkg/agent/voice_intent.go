package agent

import (
	"strings"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/providers"
)

var voiceReplyPositivePhrases = []string{
	"用语音",
	"语音回复",
	"语音回答",
	"语音说",
	"发语音",
	"发条语音",
	"发个语音",
	"语音消息",
	"说给我听",
	"读给我听",
	"念给我听",
	"唱给我听",
	"播给我听",
	"讲个笑话",
	"说个笑话",
	"来个笑话",
	"讲个段子",
	"说个段子",
	"讲个故事",
	"说个故事",
	"讲段故事",
	"说段故事",
	"唱个歌",
	"唱首歌",
	"唱一段",
	"唱一首",
	"来首歌",
	"来一首歌",
	"给我唱首歌",
	"给我唱个歌",
	"给我唱一段",
	"voice reply",
	"reply with voice",
	"voice message",
	"send a voice",
	"send voice",
	"say it aloud",
	"read it aloud",
	"tell me a joke",
	"tell a joke",
	"sing a song",
	"sing something",
	"tell me a story",
}

var voiceReplyNegativePhrases = []string{
	"不要语音",
	"不用语音",
	"不需要语音",
	"不需要发语音",
	"无需语音",
	"别语音",
	"不要发语音",
	"不用发语音",
	"别发语音",
	"不要用语音",
	"文字回复",
	"用文字",
	"打字回复",
	"不要唱歌",
	"不用唱歌",
	"别唱歌",
	"不要讲笑话",
	"不用讲笑话",
	"不要讲故事",
	"不用讲故事",
	"no voice",
	"don't send voice",
	"do not send voice",
	"don't want a voice",
	"do not want a voice",
	"don't want voice",
	"text reply",
	"reply in text",
}

// voiceReplyRequested reports whether the current user message explicitly asks
// for a spoken reply. Negative instructions win over performance phrases such
// as "讲个笑话".
func voiceReplyRequested(message string) bool {
	text := strings.ToLower(strings.TrimSpace(message))
	if text == "" {
		return false
	}
	for _, phrase := range voiceReplyNegativePhrases {
		if strings.Contains(text, phrase) {
			return false
		}
	}
	for _, phrase := range voiceReplyPositivePhrases {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

func voiceReplyPromptPart() PromptPart {
	return PromptPart{
		ID:    "instruction.voice_reply",
		Layer: PromptLayerInstruction,
		Slot:  PromptSlotOutput,
		Source: PromptSource{
			ID:   PromptSourceVoiceReply,
			Name: "voice.reply",
		},
		Title: "Voice reply requested",
		Content: "The user's current message asks for a spoken or audio reply. " +
			"Call the `send_tts` tool with the complete content the user should hear. " +
			"Do not send a separate text reply; the voice message is the reply. " +
			"If `send_tts` reports that voice is unavailable for this channel, answer with text instead.",
		Stable: false,
		Cache:  PromptCacheNone,
	}
}

func agentHasTool(agent *AgentInstance, name string) bool {
	if agent == nil || agent.Tools == nil {
		return false
	}
	_, ok := agent.Tools.Get(name)
	return ok
}

func voiceReplyOverlays(agent *AgentInstance, message string) []PromptPart {
	if !agentHasTool(agent, "send_tts") || !voiceReplyRequested(message) {
		return nil
	}
	return []PromptPart{voiceReplyPromptPart()}
}

func autoVoiceReplyPromptPart() PromptPart {
	return PromptPart{
		ID:    "instruction.auto_voice_reply",
		Layer: PromptLayerInstruction,
		Slot:  PromptSlotOutput,
		Source: PromptSource{
			ID:   PromptSourceVoiceReply,
			Name: "voice.auto_reply",
		},
		Title: "Voice reply enabled for voice input",
		Content: "The user sent a voice message and this channel has voice replies enabled. " +
			"Call the `send_tts` tool with the complete content the user should hear. " +
			"Do not send a separate text reply; the voice message is the reply. " +
			"If `send_tts` reports that voice is unavailable, answer with text instead.",
		Stable: false,
		Cache:  PromptCacheNone,
	}
}

// autoVoiceReplyRequested reports whether voice replies are enabled for the
// current channel. Only Feishu is wired in 1.1.0.
func autoVoiceReplyRequested(cfg *config.Config, channel string) bool {
	if cfg == nil || strings.TrimSpace(channel) == "" {
		return false
	}
	bc := cfg.Channels.Get(channel)
	if bc == nil || !bc.VoiceEnabled {
		return false
	}
	return strings.EqualFold(bc.Type, config.ChannelFeishu)
}

// autoVoiceReplyOverlays requests a spoken reply when the inbound turn carried
// audio and the channel has voice replies enabled. It is independent from the
// explicit "reply with voice" intent.
func autoVoiceReplyOverlays(agent *AgentInstance, message string, cfg *config.Config, channel string) []PromptPart {
	if !agentHasTool(agent, "send_tts") || !audioAnnotationRe.MatchString(message) {
		return nil
	}
	if voiceReplyRequested(message) {
		return nil // the explicit overlay already covers this turn
	}
	if !autoVoiceReplyRequested(cfg, channel) {
		return nil
	}
	return []PromptPart{autoVoiceReplyPromptPart()}
}

func toolCallsIncludeVoiceReply(toolCalls []providers.ToolCall) bool {
	for _, toolCall := range toolCalls {
		if strings.EqualFold(strings.TrimSpace(toolCall.Name), "send_tts") {
			return true
		}
	}
	return false
}
