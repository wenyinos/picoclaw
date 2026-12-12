package matrix

import (
	"fmt"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func init() {
	channels.RegisterFactory(
		config.ChannelMatrix,
		func(channelName, _ string, cfg *config.Config, b *bus.MessageBus) (channels.Channel, error) {
			bc := cfg.Channels[channelName]
			if bc == nil {
				return nil, fmt.Errorf("matrix: channel %q config not found", channelName)
			}
			decoded, err := bc.GetDecoded()
			if err != nil {
				return nil, fmt.Errorf("matrix: decode settings: %w", err)
			}
			settings, ok := decoded.(*config.MatrixSettings)
			if !ok {
				return nil, fmt.Errorf("matrix: expected *MatrixSettings, got %T", decoded)
			}
			return NewMatrixChannel(bc, settings, b, cfg.WorkspacePath())
		},
	)
}
