package discord

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func newDiscordTestChannel(t *testing.T, cfg *config.DiscordSettings) *DiscordChannel {
	t.Helper()
	session, err := discordgo.New("Bot test-token")
	if err != nil {
		t.Fatalf("discordgo.New() error = %v", err)
	}
	return &DiscordChannel{
		BaseChannel:      channels.NewBaseChannel("discord", cfg, bus.NewMessageBus(), nil),
		session:          session,
		config:           cfg,
		ctx:              context.Background(),
		typingStop:       make(map[string]chan struct{}),
		voiceSSRC:        make(map[string]map[uint32]string),
		autoThreads:      make(map[string]string),
		autoThreadStarts: make(map[string]string),
	}
}

func addDiscordStateChannel(t *testing.T, ch *DiscordChannel, channel *discordgo.Channel) {
	t.Helper()
	if _, err := ch.session.State.Guild(channel.GuildID); err != nil {
		if err := ch.session.State.GuildAdd(&discordgo.Guild{ID: channel.GuildID}); err != nil {
			t.Fatalf("GuildAdd() error = %v", err)
		}
	}
	if err := ch.session.State.ChannelAdd(channel); err != nil {
		t.Fatalf("ChannelAdd() error = %v", err)
	}
}

func TestDiscordChannelTypeSupportsAutoThread(t *testing.T) {
	tests := []struct {
		name        string
		channelType discordgo.ChannelType
		want        bool
	}{
		{name: "guild text", channelType: discordgo.ChannelTypeGuildText, want: true},
		{name: "guild announcement", channelType: discordgo.ChannelTypeGuildNews, want: true},
		{name: "public thread", channelType: discordgo.ChannelTypeGuildPublicThread},
		{name: "announcement thread", channelType: discordgo.ChannelTypeGuildNewsThread},
		{name: "forum", channelType: discordgo.ChannelTypeGuildForum},
		{name: "dm", channelType: discordgo.ChannelTypeDM},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := discordChannelTypeSupportsAutoThread(tc.channelType); got != tc.want {
				t.Fatalf("discordChannelTypeSupportsAutoThread(%v) = %v, want %v", tc.channelType, got, tc.want)
			}
		})
	}
}

func TestAutoThreadName(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{name: "empty", content: "   ", want: "PicoClaw"},
		{name: "collapse whitespace", content: "  hello   world  ", want: "hello world"},
		{name: "limit runes", content: strings.Repeat("a", 120), want: strings.Repeat("a", 80)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := autoThreadName(tc.content); got != tc.want {
				t.Fatalf("autoThreadName() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolveAutoThread_CreatesAndReusesThread(t *testing.T) {
	ch := newDiscordTestChannel(t, &config.DiscordSettings{AutoThread: true})
	addDiscordStateChannel(t, ch, &discordgo.Channel{
		ID:      "chan-1",
		GuildID: "guild-1",
		Type:    discordgo.ChannelTypeGuildText,
	})

	var (
		mu    sync.Mutex
		calls []struct {
			channelID    string
			messageID    string
			name         string
			announcement bool
		}
	)
	ch.createThreadFn = func(_ context.Context, channelID, messageID, name string, announcement bool) (string, error) {
		mu.Lock()
		calls = append(calls, struct {
			channelID    string
			messageID    string
			name         string
			announcement bool
		}{channelID: channelID, messageID: messageID, name: name, announcement: announcement})
		mu.Unlock()
		return "thread-1", nil
	}

	msg := &discordgo.MessageCreate{Message: &discordgo.Message{
		ID:        "msg-1",
		ChannelID: "chan-1",
		GuildID:   "guild-1",
		Content:   "hello world",
	}}

	chatID, isThread, mentioned := ch.resolveAutoThread(context.Background(), msg, true)
	if chatID != "thread-1" || !isThread || !mentioned {
		t.Fatalf("resolveAutoThread() = (%q,%v,%v), want (thread-1,true,true)", chatID, isThread, mentioned)
	}
	if _, ok := ch.autoThreads["thread-1"]; !ok {
		t.Fatal("expected thread mapping to be recorded")
	}

	// Re-delivery of the same source message must not create a second thread.
	chatID, _, _ = ch.resolveAutoThread(context.Background(), msg, true)
	if chatID != "thread-1" {
		t.Fatalf("duplicate resolve chatID = %q, want thread-1", chatID)
	}

	// A message inside the auto-created thread is treated as mentioned.
	threadMsg := &discordgo.Message{
		ID:        "msg-2",
		ChannelID: "thread-1",
		GuildID:   "guild-1",
	}
	addDiscordStateChannel(t, ch, &discordgo.Channel{
		ID:       "thread-1",
		GuildID:  "guild-1",
		ParentID: "chan-1",
		Type:     discordgo.ChannelTypeGuildPublicThread,
	})
	chatID, isThread, mentioned = ch.resolveAutoThread(
		context.Background(),
		&discordgo.MessageCreate{Message: threadMsg},
		false,
	)
	if chatID != "thread-1" || !isThread || !mentioned {
		t.Fatalf("thread resolve = (%q,%v,%v), want (thread-1,true,true)", chatID, isThread, mentioned)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(calls) != 1 {
		t.Fatalf("thread creation calls = %d, want 1", len(calls))
	}
	if calls[0].channelID != "chan-1" || calls[0].messageID != "msg-1" || calls[0].name != "hello world" {
		t.Fatalf("unexpected creation args: %+v", calls[0])
	}
	if calls[0].announcement {
		t.Fatal("text channel thread must not be announcement type")
	}
}

func TestResolveAutoThread_AnnouncementChannel(t *testing.T) {
	ch := newDiscordTestChannel(t, &config.DiscordSettings{AutoThread: true})
	addDiscordStateChannel(t, ch, &discordgo.Channel{
		ID:      "news-1",
		GuildID: "guild-1",
		Type:    discordgo.ChannelTypeGuildNews,
	})

	var announcement bool
	ch.createThreadFn = func(_ context.Context, _, _, _ string, isAnnouncement bool) (string, error) {
		announcement = isAnnouncement
		return "thread-news", nil
	}

	chatID, _, _ := ch.resolveAutoThread(context.Background(), &discordgo.MessageCreate{Message: &discordgo.Message{
		ID:        "msg-news",
		ChannelID: "news-1",
		GuildID:   "guild-1",
		Content:   "announce",
	}}, true)
	if chatID != "thread-news" {
		t.Fatalf("chatID = %q, want thread-news", chatID)
	}
	if !announcement {
		t.Fatal("expected announcement thread type")
	}
}

func TestResolveAutoThread_DoesNotRetryFailedCreation(t *testing.T) {
	ch := newDiscordTestChannel(t, &config.DiscordSettings{AutoThread: true})
	addDiscordStateChannel(t, ch, &discordgo.Channel{
		ID:      "chan-1",
		GuildID: "guild-1",
		Type:    discordgo.ChannelTypeGuildText,
	})

	calls := 0
	ch.createThreadFn = func(context.Context, string, string, string, bool) (string, error) {
		calls++
		return "", errors.New("timeout")
	}

	msg := &discordgo.MessageCreate{Message: &discordgo.Message{
		ID:        "msg-1",
		ChannelID: "chan-1",
		GuildID:   "guild-1",
		Content:   "hello",
	}}
	for i := 0; i < 2; i++ {
		chatID, isThread, _ := ch.resolveAutoThread(context.Background(), msg, true)
		if chatID != "chan-1" || isThread {
			t.Fatalf("attempt %d = (%q,%v), want (chan-1,false)", i, chatID, isThread)
		}
	}
	if calls != 1 {
		t.Fatalf("thread creation calls = %d, want 1", calls)
	}
}

func TestResolveAutoThread_Disabled(t *testing.T) {
	ch := newDiscordTestChannel(t, &config.DiscordSettings{})
	msg := &discordgo.MessageCreate{Message: &discordgo.Message{
		ID:        "msg-1",
		ChannelID: "chan-1",
		GuildID:   "guild-1",
	}}
	chatID, isThread, mentioned := ch.resolveAutoThread(context.Background(), msg, false)
	if chatID != "chan-1" || isThread || mentioned {
		t.Fatalf("resolveAutoThread() = (%q,%v,%v), want (chan-1,false,false)", chatID, isThread, mentioned)
	}
}

func TestDiscordCapabilities(t *testing.T) {
	ch := newDiscordTestChannel(t, &config.DiscordSettings{})
	caps := channels.DetectCapabilities(ch)

	for _, want := range []channels.Capability{
		channels.CapabilityStreaming,
		channels.CapabilityMessageEdit,
		channels.CapabilityTyping,
		channels.CapabilityPlaceholder,
		channels.CapabilityMedia,
		channels.CapabilityFile,
		channels.CapabilityImage,
		channels.CapabilityThread,
		channels.CapabilityGroupHistory,
		channels.CapabilityApprovalButtons,
	} {
		if !caps[want] {
			t.Errorf("capability %q = false, want true", want)
		}
	}
}

func TestBeginStream_FailsWhenPlaceholderCannotBeSent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer server.Close()

	origChannels := discordgo.EndpointChannels
	discordgo.EndpointChannels = server.URL + "/channels/"
	defer func() { discordgo.EndpointChannels = origChannels }()

	cfg := &config.DiscordSettings{}
	cfg.Streaming = config.StreamingConfig{Enabled: true}
	ch := newDiscordTestChannel(t, cfg)
	ch.session.Client = server.Client()

	if _, err := ch.BeginStream(context.Background(), "chat-1"); err == nil {
		t.Fatal("BeginStream() expected error when placeholder send fails")
	}
}

func TestDiscordStreamer_ThrottlesAndFinalizes(t *testing.T) {
	var (
		mu      sync.Mutex
		patches int
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/channels/chat-1/messages":
			_, _ = io.WriteString(w, `{"id":"stream-1"}`)
		case r.Method == http.MethodPatch && r.URL.Path == "/channels/chat-1/messages/stream-1":
			mu.Lock()
			patches++
			mu.Unlock()
			_, _ = io.WriteString(w, `{"id":"stream-1"}`)
		default:
			http.Error(w, "unexpected", http.StatusInternalServerError)
		}
	}))
	defer server.Close()

	origChannels := discordgo.EndpointChannels
	discordgo.EndpointChannels = server.URL + "/channels/"
	defer func() { discordgo.EndpointChannels = origChannels }()

	cfg := &config.DiscordSettings{}
	cfg.Streaming = config.StreamingConfig{Enabled: true}
	ch := newDiscordTestChannel(t, cfg)
	ch.session.Client = server.Client()

	streamer, err := ch.BeginStream(context.Background(), "chat-1")
	if err != nil {
		t.Fatalf("BeginStream() error = %v", err)
	}
	s := streamer.(*discordStreamer)
	current := time.Unix(1000, 0)
	s.now = func() time.Time { return current }

	if err := s.Update(context.Background(), "hello"); err != nil {
		t.Fatalf("first Update() error = %v", err)
	}
	// Same timestamp, growth below MinGrowthChars: throttled.
	if err := s.Update(context.Background(), "hello!"); err != nil {
		t.Fatalf("throttled Update() error = %v", err)
	}
	// Growth reaches MinGrowthChars: sent even in the same window.
	if err := s.Update(context.Background(), "hello "+strings.Repeat("x", 25)); err != nil {
		t.Fatalf("growth Update() error = %v", err)
	}
	// Time window elapsed: another small growth is sent.
	current = current.Add(2 * time.Second)
	if err := s.Update(context.Background(), "hello "+strings.Repeat("x", 26)); err != nil {
		t.Fatalf("time Update() error = %v", err)
	}
	if err := s.Finalize(context.Background(), "final text"); err != nil {
		t.Fatalf("Finalize() error = %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if patches != 4 {
		t.Fatalf("PATCH count = %d, want 4", patches)
	}
}

func TestDiscordStreamer_FallsBackToNormalSend(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/channels/chat-1/messages":
			_, _ = io.WriteString(w, `{"id":"stream-1"}`)
		case r.Method == http.MethodPatch:
			http.Error(w, "edit failed", http.StatusInternalServerError)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "unexpected", http.StatusInternalServerError)
		}
	}))
	defer server.Close()

	origChannels := discordgo.EndpointChannels
	discordgo.EndpointChannels = server.URL + "/channels/"
	defer func() { discordgo.EndpointChannels = origChannels }()

	cfg := &config.DiscordSettings{}
	cfg.Streaming = config.StreamingConfig{Enabled: true}
	ch := newDiscordTestChannel(t, cfg)
	ch.session.Client = server.Client()

	streamer, err := ch.BeginStream(context.Background(), "chat-1")
	if err != nil {
		t.Fatalf("BeginStream() error = %v", err)
	}
	s := streamer.(*discordStreamer)

	if err := s.Update(context.Background(), "partial"); err == nil {
		t.Fatal("Update() expected error from failing edit")
	}

	var fallbackContent string
	s.sendFallback = func(_ context.Context, channelID, content string) error {
		fallbackContent = channelID + "|" + content
		return nil
	}
	if err := s.Finalize(context.Background(), "final text"); err != nil {
		t.Fatalf("Finalize() error = %v", err)
	}
	if fallbackContent != "chat-1|final text" {
		t.Fatalf("fallback = %q, want chat-1|final text", fallbackContent)
	}
}

func TestTruncateDiscordStreamContent(t *testing.T) {
	short := "hello"
	if got := truncateDiscordStreamContent(short); got != short {
		t.Fatalf("short content changed: %q", got)
	}
	long := strings.Repeat("a", discordMaxMessageRunes+10)
	got := truncateDiscordStreamContent(long)
	if runes := []rune(got); len(runes) != discordMaxMessageRunes {
		t.Fatalf("truncated length = %d, want %d", len(runes), discordMaxMessageRunes)
	}
	if !reflect.DeepEqual([]rune(got)[discordMaxMessageRunes-1:], []rune("…")) {
		t.Fatalf("truncated content must end with ellipsis")
	}
}
