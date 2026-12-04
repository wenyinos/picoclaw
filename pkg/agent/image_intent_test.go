package agent

import (
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/providers"
	agenttools "github.com/sipeed/picoclaw/pkg/tools"
)

func TestImageReplyRequested(t *testing.T) {
	t.Parallel()

	tests := []struct {
		message string
		want    bool
	}{
		{message: "发个图片", want: true},
		{message: "给我发张猫的图片", want: true},
		{message: "来张风景照", want: true},
		{message: "发个表情包", want: true},
		{message: "来个搞笑表情包", want: true},
		{message: "斗图吗", want: true},
		{message: "send me a picture of a cat", want: true},
		{message: "send me some pictures", want: true},
		{message: "send a sticker", want: true},
		{message: "不要图片，用文字回复", want: false},
		{message: "不要发语音，发个图片", want: true},
		{message: "不用发表情包", want: false},
		{message: "这张图片是什么", want: false},
		{message: "描述一下这张图片", want: false},
		{message: "what is in the image", want: false},
		{message: "don't send pictures", want: false},
		{message: "今天天气怎么样", want: false},
	}
	for _, tt := range tests {
		if got := imageReplyRequested(tt.message); got != tt.want {
			t.Errorf("imageReplyRequested(%q) = %v, want %v", tt.message, got, tt.want)
		}
	}
}

func TestImageReplyOverlaysRequireSendImageTool(t *testing.T) {
	t.Parallel()

	agent := &AgentInstance{Tools: agenttools.NewToolRegistry()}
	if got := imageReplyOverlays(agent, "发个图片"); len(got) != 0 {
		t.Fatalf("overlays without send_image = %#v", got)
	}

	agent.Tools.Register(&allowlistTestTool{name: "send_image"})
	overlays := imageReplyOverlays(agent, "发个图片")
	if len(overlays) != 1 {
		t.Fatalf("overlays = %#v", overlays)
	}
	if overlay := overlays[0]; !strings.Contains(overlay.Content, "send_image") ||
		!strings.Contains(overlay.Content, "do not send a separate text reply") {
		t.Fatalf("image overlay = %#v", overlays[0])
	}
	if got := imageReplyOverlays(agent, "今天天气怎么样"); len(got) != 0 {
		t.Fatalf("unexpected overlays for non-image request: %#v", got)
	}
}

func TestToolCallsIncludeImageReply(t *testing.T) {
	t.Parallel()

	if !toolCallsIncludeImageReply([]providers.ToolCall{{Name: "send_image"}}) {
		t.Fatal("expected send_image to suppress interim text")
	}
	if toolCallsIncludeImageReply([]providers.ToolCall{{Name: "send_file"}}) {
		t.Fatal("send_file must not suppress interim text")
	}
}
