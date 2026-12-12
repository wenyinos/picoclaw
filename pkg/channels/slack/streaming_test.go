package slack

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	slacksdk "github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func newSlackTestAPI(t *testing.T, handler http.HandlerFunc) *slacksdk.Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return slacksdk.New(
		"xoxb-test",
		slacksdk.OptionAPIURL(server.URL+"/"),
		slacksdk.OptionHTTPClient(server.Client()),
	)
}

func newSlackTestChannel(api *slacksdk.Client, cfg *config.SlackSettings) *SlackChannel {
	if cfg == nil {
		cfg = &config.SlackSettings{}
	}
	return &SlackChannel{
		BaseChannel: channels.NewBaseChannel("slack", cfg, nil, nil),
		config:      cfg,
		api:         api,
	}
}

func TestSlackBotMessageAllowed(t *testing.T) {
	botEvent := &slackevents.MessageEvent{
		Channel: "C_ALLOWED",
		BotID:   "B123",
		SubType: "bot_message",
	}
	appEvent := &slackevents.MessageEvent{
		Channel: "C_ALLOWED",
		Message: &slacksdk.Msg{
			SubType: "bot_message",
			BotProfile: &slacksdk.BotProfile{
				AppID: "A123",
			},
		},
	}

	tests := []struct {
		name     string
		ev       *slackevents.MessageEvent
		channel  string
		channels []string
		senders  []string
		want     bool
	}{
		{
			name:    "default filter drops bot messages",
			ev:      botEvent,
			channel: "C_ALLOWED",
		},
		{
			name:     "channel only is not enough",
			ev:       botEvent,
			channel:  "C_ALLOWED",
			channels: []string{"C_ALLOWED"},
		},
		{
			name:    "sender only is not enough",
			ev:      botEvent,
			channel: "C_ALLOWED",
			senders: []string{"B123"},
		},
		{
			name:     "both match",
			ev:       botEvent,
			channel:  "C_ALLOWED",
			channels: []string{"C_OTHER", "C_ALLOWED"},
			senders:  []string{"B999", "B123"},
			want:     true,
		},
		{
			name:     "wrong channel",
			ev:       botEvent,
			channel:  "C_DENIED",
			channels: []string{"C_ALLOWED"},
			senders:  []string{"B123"},
		},
		{
			name:     "wrong sender",
			ev:       botEvent,
			channel:  "C_ALLOWED",
			channels: []string{"C_ALLOWED"},
			senders:  []string{"B999"},
		},
		{
			name:     "app id matches sender list",
			ev:       appEvent,
			channel:  "C_ALLOWED",
			channels: []string{"C_ALLOWED"},
			senders:  []string{"A123"},
			want:     true,
		},
		{
			name:     "case insensitive",
			ev:       botEvent,
			channel:  "c_allowed",
			channels: []string{"C_ALLOWED"},
			senders:  []string{"b123"},
			want:     true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := slackBotMessageAllowed(tc.ev, tc.channel, tc.channels, tc.senders)
			if got != tc.want {
				t.Fatalf("slackBotMessageAllowed() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHandleMessageEvent_BotAllowlist(t *testing.T) {
	newEvent := func() *slackevents.MessageEvent {
		return &slackevents.MessageEvent{
			Type:        "message",
			Channel:     "C_ALLOWED",
			ChannelType: "channel",
			BotID:       "B123",
			SubType:     "bot_message",
			Text:        "hello from bot",
			TimeStamp:   "1.1",
			Message: &slacksdk.Msg{
				SubType: "bot_message",
				BotID:   "B123",
				Text:    "hello from bot",
			},
		}
	}

	t.Run("allowlisted bot message is published", func(t *testing.T) {
		messageBus := bus.NewMessageBus()
		cfg := &config.SlackSettings{
			BotMessageChannels: config.FlexibleStringSlice{"C_ALLOWED"},
			BotMessageSenders:  config.FlexibleStringSlice{"B123"},
		}
		ch := &SlackChannel{
			BaseChannel: channels.NewBaseChannel("slack", cfg, messageBus, nil),
			config:      cfg,
			botUserID:   "UBOT",
			teamID:      "T1",
			ctx:         context.Background(),
		}

		ch.handleMessageEvent(newEvent())

		select {
		case inbound := <-messageBus.InboundChan():
			if inbound.Content != "hello from bot" {
				t.Fatalf("content = %q, want %q", inbound.Content, "hello from bot")
			}
		case <-time.After(500 * time.Millisecond):
			t.Fatal("expected allowlisted bot message to be published")
		}
	})

	t.Run("empty allowlists keep default drop", func(t *testing.T) {
		messageBus := bus.NewMessageBus()
		cfg := &config.SlackSettings{}
		ch := &SlackChannel{
			BaseChannel: channels.NewBaseChannel("slack", cfg, messageBus, nil),
			config:      cfg,
			botUserID:   "UBOT",
			teamID:      "T1",
			ctx:         context.Background(),
		}

		ch.handleMessageEvent(newEvent())

		select {
		case inbound := <-messageBus.InboundChan():
			t.Fatalf("unexpected inbound bot message: %+v", inbound)
		case <-time.After(100 * time.Millisecond):
		}
	})
}

func TestSlackCapabilities(t *testing.T) {
	ch := newSlackTestChannel(nil, nil)
	caps := channels.DetectCapabilities(ch)

	for _, want := range []channels.Capability{
		channels.CapabilityStreaming,
		channels.CapabilityMessageEdit,
		channels.CapabilityMedia,
		channels.CapabilityFile,
		channels.CapabilityImage,
		channels.CapabilityGroupHistory,
		channels.CapabilityCommands,
	} {
		if !caps[want] {
			t.Errorf("capability %q = false, want true", want)
		}
	}
}

func TestEditMessage_UsesChatUpdate(t *testing.T) {
	var (
		mu     sync.Mutex
		path   string
		params map[string][]string
	)
	api := newSlackTestAPI(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		path = r.URL.Path
		params = r.PostForm
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true,"channel":"C1","ts":"111.222","text":"ok"}`))
	})
	ch := newSlackTestChannel(api, nil)

	if err := ch.EditMessage(context.Background(), "C1/thread-1", "111.222", "updated"); err != nil {
		t.Fatalf("EditMessage() error = %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if !strings.HasSuffix(path, "/chat.update") {
		t.Fatalf("path = %q, want chat.update", path)
	}
	if got := params["ts"]; len(got) != 1 || got[0] != "111.222" {
		t.Fatalf("ts params = %v, want 111.222", got)
	}
}

func TestSlackBeginStream_UsesNativeStreamingAPI(t *testing.T) {
	var (
		mu    sync.Mutex
		paths []string
	)
	api := newSlackTestAPI(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true,"channel":"C1","ts":"111.222","text":"ok"}`))
	})
	cfg := &config.SlackSettings{}
	cfg.Streaming = config.StreamingConfig{Enabled: true}
	ch := newSlackTestChannel(api, cfg)

	streamer, err := ch.BeginStream(context.Background(), "C1")
	if err != nil {
		t.Fatalf("BeginStream() error = %v", err)
	}
	if err := streamer.Update(context.Background(), "hello"); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if err := streamer.Finalize(context.Background(), "hello world"); err != nil {
		t.Fatalf("Finalize() error = %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	want := []string{"/chat.startStream", "/chat.appendStream", "/chat.appendStream", "/chat.stopStream"}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("paths = %v, want %v", paths, want)
	}
}

func TestSlackBeginStream_FallsBackToChatUpdate(t *testing.T) {
	var (
		mu    sync.Mutex
		paths []string
	)
	api := newSlackTestAPI(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/chat.startStream"):
			_, _ = w.Write([]byte(`{"ok":false,"error":"unknown_method"}`))
		case strings.HasSuffix(r.URL.Path, "/chat.postMessage"):
			_, _ = w.Write([]byte(`{"ok":true,"channel":"C1","ts":"222.333","text":"ok"}`))
		case strings.HasSuffix(r.URL.Path, "/chat.update"):
			_, _ = w.Write([]byte(`{"ok":true,"channel":"C1","ts":"222.333","text":"ok"}`))
		default:
			http.Error(w, "unexpected", http.StatusInternalServerError)
		}
	})
	cfg := &config.SlackSettings{}
	cfg.Streaming = config.StreamingConfig{Enabled: true}
	ch := newSlackTestChannel(api, cfg)

	streamer, err := ch.BeginStream(context.Background(), "C1")
	if err != nil {
		t.Fatalf("BeginStream() error = %v", err)
	}
	if err := streamer.Update(context.Background(), "hello"); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if err := streamer.Finalize(context.Background(), "hello world"); err != nil {
		t.Fatalf("Finalize() error = %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	want := []string{"/chat.startStream", "/chat.postMessage", "/chat.update", "/chat.update"}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("paths = %v, want %v", paths, want)
	}
}

func TestSlackStreamer_ThrottlesByTimeAndGrowth(t *testing.T) {
	var (
		mu    sync.Mutex
		paths []string
	)
	api := newSlackTestAPI(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true,"channel":"C1","ts":"111.222","text":"ok"}`))
	})

	current := time.Unix(1000, 0)
	streamer := &slackStreamer{
		api:       api,
		channelID: "C1",
		messageTS: "111.222",
		streaming: true,
		sentText:  "",
		throttle:  time.Second,
		minGrowth: 20,
		now:       func() time.Time { return current },
	}

	if err := streamer.Update(context.Background(), "abc"); err != nil {
		t.Fatalf("first Update() error = %v", err)
	}
	// Same timestamp and only one extra rune: throttled.
	if err := streamer.Update(context.Background(), "abcd"); err != nil {
		t.Fatalf("throttled Update() error = %v", err)
	}
	// Growth reaches MinGrowthChars: sent even within the throttle window.
	if err := streamer.Update(context.Background(), "abcdefghijklmnopqrstuvwxyz"); err != nil {
		t.Fatalf("growth Update() error = %v", err)
	}
	// Time window elapsed: one more rune is sent.
	current = current.Add(2 * time.Second)
	if err := streamer.Update(context.Background(), "abcdefghijklmnopqrstuvwxyz!"); err != nil {
		t.Fatalf("time Update() error = %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(paths) != 3 {
		t.Fatalf("append calls = %v, want 3", paths)
	}
	for _, path := range paths {
		if !strings.HasSuffix(path, "/chat.appendStream") {
			t.Fatalf("path = %q, want chat.appendStream", path)
		}
	}
}
