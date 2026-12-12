package qq

import "github.com/sipeed/picoclaw/pkg/channels"

// Capabilities declares QQ-specific support that cannot be inferred from Go
// interfaces.
func (c *QQChannel) Capabilities() channels.CapabilitySet {
	return channels.CapabilitySet{
		channels.CapabilityMedia:        true,
		channels.CapabilityFile:         true,
		channels.CapabilityImage:        true,
		channels.CapabilityVoice:        true,
		channels.CapabilityGroupHistory: true,
		channels.CapabilityTyping:       true,
	}
}
