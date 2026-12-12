package email

import (
	"fmt"
	"strings"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func init() {
	channels.RegisterSafeFactory(config.ChannelEmail, NewEmailChannel)
}

// NewEmailChannel constructs the email channel. It returns channels.Channel so
// the constructor can be passed directly to channels.RegisterSafeFactory.
func NewEmailChannel(
	bc *config.Channel,
	settings *config.EmailSettings,
	messageBus *bus.MessageBus,
) (channels.Channel, error) {
	return newEmailChannel(bc, settings, messageBus)
}

func newEmailChannel(
	bc *config.Channel,
	settings *config.EmailSettings,
	messageBus *bus.MessageBus,
) (*EmailChannel, error) {
	if settings == nil {
		return nil, fmt.Errorf("email: settings are required")
	}
	if strings.TrimSpace(settings.IMAPHost) == "" {
		return nil, fmt.Errorf("email: imap_host is required")
	}
	if strings.TrimSpace(settings.SMTPHost) == "" {
		return nil, fmt.Errorf("email: smtp_host is required")
	}
	if strings.TrimSpace(settings.From) == "" && strings.TrimSpace(settings.Username) == "" {
		return nil, fmt.Errorf("email: from or username is required")
	}

	var allowFrom []string
	if bc != nil {
		allowFrom = bc.AllowFrom
	}
	base := channels.NewBaseChannel("email", settings, messageBus, allowFrom,
		channels.WithMaxMessageLength(50000),
	)
	ch := &EmailChannel{
		BaseChannel: base,
		settings:    settings,
	}
	base.SetOwner(ch)
	return ch, nil
}
