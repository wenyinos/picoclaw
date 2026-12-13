package telegram

import (
	"context"
	"testing"

	"github.com/mymmrac/telego"
	"github.com/stretchr/testify/require"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func TestTelegramBaseAllowFrom(t *testing.T) {
	channel := &config.Channel{AllowFrom: config.FlexibleStringSlice{"100"}}

	got := telegramBaseAllowFrom(channel, &config.TelegramSettings{})
	require.Equal(t, []string{"100"}, []string(got))

	got = telegramBaseAllowFrom(channel, &config.TelegramSettings{
		DMAllowFrom:    config.FlexibleStringSlice{"200"},
		GroupAllowFrom: config.FlexibleStringSlice{"300", "200"},
	})
	require.Equal(t, []string{"200", "300"}, []string(got))

	// An empty scoped list falls back to the legacy allowlist, so both scopes
	// remain restricted and the base gate is their union.
	got = telegramBaseAllowFrom(channel, &config.TelegramSettings{
		DMAllowFrom: config.FlexibleStringSlice{"200"},
	})
	require.Equal(t, []string{"200", "100"}, []string(got))

	// Without a legacy allowlist the empty group scope is unrestricted, so the
	// base gate must not reject anyone; handleMessages enforces the DM scope.
	got = telegramBaseAllowFrom(&config.Channel{}, &config.TelegramSettings{
		DMAllowFrom: config.FlexibleStringSlice{"200"},
	})
	require.Nil(t, got)
}

func TestTelegramSenderAllowed(t *testing.T) {
	sender := bus.SenderInfo{
		Platform:    "telegram",
		PlatformID:  "123",
		CanonicalID: "telegram:123",
		Username:    "alice",
	}
	require.True(t, telegramSenderAllowed(sender, nil))
	require.True(t, telegramSenderAllowed(sender, []string{"*"}))
	require.True(t, telegramSenderAllowed(sender, []string{"123"}))
	require.True(t, telegramSenderAllowed(sender, []string{"telegram:123"}))
	require.True(t, telegramSenderAllowed(sender, []string{"@alice"}))
	require.False(t, telegramSenderAllowed(sender, []string{"456"}))
}

func TestHandleMessage_ScopedAllowlistsEnforced(t *testing.T) {
	channelConfig := &config.Channel{
		Type:      config.ChannelTelegram,
		AllowFrom: config.FlexibleStringSlice{"100"},
	}
	tgConfig := &config.TelegramSettings{
		DMAllowFrom:      config.FlexibleStringSlice{"200", "400"},
		GroupAllowFrom:   config.FlexibleStringSlice{"300"},
		CommandAllowFrom: config.FlexibleStringSlice{"400"},
	}
	messageBus := bus.NewMessageBus()
	ch := &TelegramChannel{
		BaseChannel: channels.NewBaseChannel("telegram", nil, messageBus, telegramBaseAllowFrom(channelConfig, tgConfig)),
		chatIDs:     make(map[string]int64),
		ctx:         context.Background(),
		bc:          channelConfig,
		tgCfg:       tgConfig,
	}

	newMessage := func(userID int64, chatType, text string) *telego.Message {
		return &telego.Message{
			Text:      text,
			MessageID: 1,
			Chat:      telego.Chat{ID: userID, Type: chatType},
			From:      &telego.User{ID: userID, FirstName: "User"},
		}
	}
	expectRejected := func(userID int64, chatType, text string) {
		t.Helper()
		require.NoError(t, ch.handleMessages(context.Background(), []*telego.Message{newMessage(userID, chatType, text)}))
		select {
		case inbound := <-messageBus.InboundChan():
			t.Fatalf("message from %d (%s) was published: %+v", userID, text, inbound)
		default:
		}
	}
	expectAccepted := func(userID int64, chatType, text string) bus.InboundMessage {
		t.Helper()
		require.NoError(t, ch.handleMessages(context.Background(), []*telego.Message{newMessage(userID, chatType, text)}))
		select {
		case inbound := <-messageBus.InboundChan():
			return inbound
		default:
			t.Fatalf("message from %d (%s) was not published", userID, text)
			return bus.InboundMessage{}
		}
	}

	// Legacy allow_from no longer grants DM access once a DM list exists.
	expectRejected(100, "private", "hello")
	// DM list grants DM access.
	require.Equal(t, "200", expectAccepted(200, "private", "hello").SenderID)
	// Group list grants group access; the DM-only sender is rejected there.
	expectAccepted(300, "group", "hello")
	expectRejected(200, "group", "hello")

	// Command permission is independent from chat permission.
	expectRejected(200, "private", "/status")
	expectAccepted(400, "private", "/status")

	// Without a command list the historical behaviour is kept.
	ch.tgCfg = &config.TelegramSettings{DMAllowFrom: config.FlexibleStringSlice{"200"}}
	expectAccepted(200, "private", "/status")
}
