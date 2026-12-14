package dingtalk

import "github.com/sipeed/picoclaw/pkg/channels"

var (
	_ channels.StreamingCapable   = (*DingTalkChannel)(nil)
	_ channels.MediaSender        = (*DingTalkChannel)(nil)
	_ channels.CapabilityProvider = (*DingTalkChannel)(nil)
)

// Capabilities declares media/file/image and group-history support for every
// DingTalk channel. Streaming is only advertised when an AI Card template and
// robot code are configured; otherwise BeginStream falls back to plain text.
func (c *DingTalkChannel) Capabilities() channels.CapabilitySet {
	caps := channels.CapabilitySet{
		channels.CapabilityMedia:        true,
		channels.CapabilityFile:         true,
		channels.CapabilityImage:        true,
		channels.CapabilityVoice:        true,
		channels.CapabilityGroupHistory: true,
	}
	if c.cardStreamingEnabled() {
		caps[channels.CapabilityStreaming] = true
	}
	return caps
}
