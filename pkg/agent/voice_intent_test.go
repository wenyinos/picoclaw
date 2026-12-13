package agent

import (
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/providers"
	agenttools "github.com/sipeed/picoclaw/pkg/tools"
)

func TestVoiceReplyRequested(t *testing.T) {
	t.Parallel()

	tests := []struct {
		message string
		want    bool
	}{
		{message: "讲个笑话", want: true},
		{message: "给我唱个歌吧", want: true},
		{message: "用语音回复我", want: true},
		{message: "tell me a joke", want: true},
		{message: "sing a song", want: true},
		{message: "不要发语音，讲个笑话就行", want: false},
		{message: "请用文字回复，不要唱歌", want: false},
		{message: "I don't want a voice reply", want: false},
		{message: "今天天气怎么样", want: false},
	}
	for _, tt := range tests {
		if got := voiceReplyRequested(tt.message); got != tt.want {
			t.Errorf("voiceReplyRequested(%q) = %v, want %v", tt.message, got, tt.want)
		}
	}
}

func TestVoiceReplyOverlaysRequireSendTTSTool(t *testing.T) {
	t.Parallel()

	agent := &AgentInstance{Tools: agenttools.NewToolRegistry()}
	if got := voiceReplyOverlays(agent, "讲个笑话"); len(got) != 0 {
		t.Fatalf("overlays without send_tts = %#v", got)
	}

	agent.Tools.Register(&allowlistTestTool{name: "send_tts"})
	overlays := voiceReplyOverlays(agent, "讲个笑话")
	if len(overlays) != 1 {
		t.Fatalf("overlays = %#v", overlays)
	}
	if overlay := overlays[0]; !strings.Contains(overlay.Content, "send_tts") ||
		!strings.Contains(overlay.Content, "Do not send a separate text reply") {
		t.Fatalf("voice overlay = %#v", overlays[0])
	}
	if got := voiceReplyOverlays(agent, "今天天气怎么样"); len(got) != 0 {
		t.Fatalf("unexpected overlays for non-voice request: %#v", got)
	}
}

func TestToolCallsIncludeVoiceReply(t *testing.T) {
	t.Parallel()

	if !toolCallsIncludeVoiceReply([]providers.ToolCall{{Name: "send_tts"}}) {
		t.Fatal("expected send_tts to suppress interim text")
	}
	if toolCallsIncludeVoiceReply([]providers.ToolCall{{Name: "memory"}}) {
		t.Fatal("non-voice tool must not suppress interim text")
	}
}

func TestAutoVoiceReplyOverlays(t *testing.T) {
	t.Parallel()

	agent := &AgentInstance{Tools: agenttools.NewToolRegistry()}
	agent.Tools.Register(&allowlistTestTool{name: "send_tts"})
	cfg := config.DefaultConfig()
	cfg.Channels["feishu"] = &config.Channel{Type: config.ChannelFeishu, VoiceEnabled: true}

	overlays := autoVoiceReplyOverlays(agent, "[voice: hello]", cfg, "feishu")
	if len(overlays) != 1 {
		t.Fatalf("overlays = %#v", overlays)
	}
	if !strings.Contains(overlays[0].Content, "send_tts") {
		t.Fatalf("overlay content = %q", overlays[0].Content)
	}

	if got := autoVoiceReplyOverlays(agent, "hello", cfg, "feishu"); len(got) != 0 {
		t.Fatalf("text-only message gained auto voice overlay: %#v", got)
	}

	cfg.Channels["feishu"].VoiceEnabled = false
	if got := autoVoiceReplyOverlays(agent, "[voice: hello]", cfg, "feishu"); len(got) != 0 {
		t.Fatalf("disabled voice reply gained overlay: %#v", got)
	}

	cfg.Channels["telegram"] = &config.Channel{Type: config.ChannelTelegram, VoiceEnabled: true}
	if got := autoVoiceReplyOverlays(agent, "[voice: hello]", cfg, "telegram"); len(got) != 0 {
		t.Fatalf("non-feishu channel gained overlay: %#v", got)
	}

	// Explicit intent already injects the voice overlay.
	cfg.Channels["feishu"].VoiceEnabled = true
	if got := autoVoiceReplyOverlays(agent, "[voice: 用语音回复]", cfg, "feishu"); len(got) != 0 {
		t.Fatalf("explicit voice intent should not duplicate overlay: %#v", got)
	}
}
