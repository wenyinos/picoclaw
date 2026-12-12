package weixin

import "github.com/sipeed/picoclaw/pkg/channels"

// Capabilities declares Weixin-specific support that cannot be inferred from Go
// interfaces.
func (c *WeixinChannel) Capabilities() channels.CapabilitySet {
	return channels.CapabilitySet{
		channels.CapabilityMedia:        true,
		channels.CapabilityFile:         true,
		channels.CapabilityImage:        true,
		channels.CapabilityVoice:        true,
		channels.CapabilityTyping:       true,
		channels.CapabilityGroupHistory: true,
	}
}
