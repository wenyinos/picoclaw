package telegram

import (
	"github.com/sipeed/picoclaw/pkg/channels"
)

var _ channels.CapabilityProvider = (*TelegramChannel)(nil)

// Capabilities implements channels.CapabilityProvider. Streaming, edit, typing,
// placeholder, media and commands are also inferable from interfaces; file,
// image, voice and group-history capture need explicit declaration.
func (c *TelegramChannel) Capabilities() channels.CapabilitySet {
	return channels.CapabilitySet{
		channels.CapabilityStreaming:    true,
		channels.CapabilityMessageEdit:  true,
		channels.CapabilityTyping:       true,
		channels.CapabilityPlaceholder:  true,
		channels.CapabilityMedia:        true,
		channels.CapabilityFile:         true,
		channels.CapabilityImage:        true,
		channels.CapabilityVoice:        true,
		channels.CapabilityCommands:     true,
		channels.CapabilityGroupHistory: true,
	}
}
