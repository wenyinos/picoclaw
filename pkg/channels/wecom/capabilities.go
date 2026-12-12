package wecom

import "github.com/sipeed/picoclaw/pkg/channels"

// Capabilities declares WeCom-specific support that cannot be inferred from Go
// interfaces (media subtypes and platform command menus).
func (c *WeComChannel) Capabilities() channels.CapabilitySet {
	return channels.CapabilitySet{
		channels.CapabilityStreaming: true,
		channels.CapabilityMedia:     true,
		channels.CapabilityFile:      true,
		channels.CapabilityImage:     true,
		channels.CapabilityVoice:     true,
		channels.CapabilityCommands:  true,
	}
}
