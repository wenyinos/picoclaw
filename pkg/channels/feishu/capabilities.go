//go:build amd64 || arm64 || riscv64 || mips64 || ppc64

package feishu

import "github.com/sipeed/picoclaw/pkg/channels"

// Capabilities implements channels.CapabilityProvider.
func (c *FeishuChannel) Capabilities() channels.CapabilitySet {
	return channels.CapabilitySet{
		channels.CapabilityStreaming:    true,
		channels.CapabilityMessageEdit:  true,
		channels.CapabilityMedia:        true,
		channels.CapabilityFile:         true,
		channels.CapabilityImage:        true,
		channels.CapabilityGroupHistory: true,
		channels.CapabilityVoice:        true,
		channels.CapabilityCommands:     true,
	}
}
