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
		{message: "搜一下这张图", want: true},
		{message: "以图搜图", want: true},
		{message: "搜同款", want: true},
		{message: "不要以图搜图，用文字回复", want: false},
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

func TestImageGenerationRequested(t *testing.T) {
	t.Parallel()

	tests := []struct {
		message string
		want    bool
	}{
		{message: "画一张橘猫在窗台的图片", want: true},
		{message: "帮我生成一张赛博朋克风格的海报", want: true},
		{message: "绘制一幅雪山日出", want: true},
		{message: "generate an image of a cat", want: true},
		{message: "draw a futuristic city", want: true},
		{message: "不要生成图片", want: false},
		{message: "不要画图片", want: false},
		{message: "发个图片", want: false},
		{message: "找张猫图", want: false},
		{message: "今天天气怎么样", want: false},
	}
	for _, tt := range tests {
		if got := imageGenerationRequested(tt.message); got != tt.want {
			t.Errorf("imageGenerationRequested(%q) = %v, want %v", tt.message, got, tt.want)
		}
	}
}

func TestImageGenerateOverlayPrefersGenerateImage(t *testing.T) {
	t.Parallel()

	agent := &AgentInstance{Tools: agenttools.NewToolRegistry()}
	agent.Tools.Register(&allowlistTestTool{name: "generate_image"})
	agent.Tools.Register(&allowlistTestTool{name: "send_image"})
	overlays := imageReplyOverlays(agent, "画一张橘猫")
	if len(overlays) != 1 || !strings.Contains(overlays[0].Content, "generate_image") {
		t.Fatalf("overlays = %#v", overlays)
	}
	// Search intent still routes to send_image.
	overlays = imageReplyOverlays(agent, "找张猫图")
	if len(overlays) != 1 || !strings.Contains(overlays[0].Content, "send_image") {
		t.Fatalf("search overlays = %#v", overlays)
	}
}
