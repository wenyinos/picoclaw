package wecomapp

import (
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func init() {
	channels.RegisterSafeFactory(
		config.ChannelWeComApp,
		func(bc *config.Channel, settings *config.WeComAppSettings, b *bus.MessageBus) (channels.Channel, error) {
			return NewWeComAppChannel(bc, settings, b)
		},
	)
}
