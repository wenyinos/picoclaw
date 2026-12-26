package discord

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/sipeed/picoclaw/pkg/audio/tts"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/grouphistory"
	"github.com/sipeed/picoclaw/pkg/media"
)

type stubTTSProvider struct{}

func (stubTTSProvider) Name() string { return "stub-tts" }

func (stubTTSProvider) Synthesize(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(&noopReader{}), nil
}

type noopReader struct{}

func (*noopReader) Read(p []byte) (int, error) {
	return 0, io.EOF
}

func TestApplyDiscordProxy_CustomProxy(t *testing.T) {
	session, err := discordgo.New("Bot test-token")
	if err != nil {
		t.Fatalf("discordgo.New() error: %v", err)
	}

	if err = applyDiscordProxy(session, "http://127.0.0.1:7890"); err != nil {
		t.Fatalf("applyDiscordProxy() error: %v", err)
	}

	req, err := http.NewRequest("GET", "https://discord.com/api/v10/gateway", nil)
	if err != nil {
		t.Fatalf("http.NewRequest() error: %v", err)
	}

	restProxy := session.Client.Transport.(*http.Transport).Proxy
	restProxyURL, err := restProxy(req)
	if err != nil {
		t.Fatalf("rest proxy func error: %v", err)
	}
	if got, want := restProxyURL.String(), "http://127.0.0.1:7890"; got != want {
		t.Fatalf("REST proxy = %q, want %q", got, want)
	}

	wsProxyURL, err := session.Dialer.Proxy(req)
	if err != nil {
		t.Fatalf("ws proxy func error: %v", err)
	}
	if got, want := wsProxyURL.String(), "http://127.0.0.1:7890"; got != want {
		t.Fatalf("WS proxy = %q, want %q", got, want)
	}
}

func TestApplyDiscordProxy_FromEnvironment(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:8888")
	t.Setenv("http_proxy", "http://127.0.0.1:8888")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:8888")
	t.Setenv("https_proxy", "http://127.0.0.1:8888")
	t.Setenv("ALL_PROXY", "")
	t.Setenv("all_proxy", "")
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")

	session, err := discordgo.New("Bot test-token")
	if err != nil {
		t.Fatalf("discordgo.New() error: %v", err)
	}

	if err = applyDiscordProxy(session, ""); err != nil {
		t.Fatalf("applyDiscordProxy() error: %v", err)
	}

	req, err := http.NewRequest("GET", "https://discord.com/api/v10/gateway", nil)
	if err != nil {
		t.Fatalf("http.NewRequest() error: %v", err)
	}

	gotURL, err := session.Dialer.Proxy(req)
	if err != nil {
		t.Fatalf("ws proxy func error: %v", err)
	}

	wantURL, err := url.Parse("http://127.0.0.1:8888")
	if err != nil {
		t.Fatalf("url.Parse() error: %v", err)
	}
	if gotURL.String() != wantURL.String() {
		t.Fatalf("WS proxy = %q, want %q", gotURL.String(), wantURL.String())
	}
}

func TestApplyDiscordProxy_InvalidProxyURL(t *testing.T) {
	session, err := discordgo.New("Bot test-token")
	if err != nil {
		t.Fatalf("discordgo.New() error: %v", err)
	}

	if err = applyDiscordProxy(session, "://bad-proxy"); err == nil {
		t.Fatal("applyDiscordProxy() expected error for invalid proxy URL, got nil")
	}
}

func TestSend_NonToolFeedbackDeletesTrackedProgressMessage(t *testing.T) {
	var (
		mu       sync.Mutex
		requests []string
	)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.Method+" "+r.URL.Path)
		mu.Unlock()

		switch {
		case r.Method == http.MethodPatch && r.URL.Path == "/channels/chat-1/messages/prog-1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"prog-1"}`)
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	origChannels := discordgo.EndpointChannels
	discordgo.EndpointChannels = server.URL + "/channels/"
	defer func() {
		discordgo.EndpointChannels = origChannels
	}()

	session, err := discordgo.New("Bot test-token")
	if err != nil {
		t.Fatalf("discordgo.New() error: %v", err)
	}
	session.Client = server.Client()

	ch := &DiscordChannel{
		BaseChannel: channels.NewBaseChannel("discord", nil, bus.NewMessageBus(), nil),
		session:     session,
		ctx:         context.Background(),
		typingStop:  make(map[string]chan struct{}),
		voiceSSRC:   make(map[string]map[uint32]string),
	}
	ch.progress = channels.NewToolFeedbackAnimator(ch.EditMessage)
	ch.SetRunning(true)
	ch.RecordToolFeedbackMessage("chat-1", "prog-1", "🔧 `read_file`")

	ids, err := ch.Send(context.Background(), bus.OutboundMessage{
		ChatID:  "chat-1",
		Content: "final reply",
		Context: bus.InboundContext{
			Channel: "discord",
			ChatID:  "chat-1",
		},
	})
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if got, want := ids, []string{"prog-1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Send() ids = %v, want %v", got, want)
	}
	if _, ok := ch.currentToolFeedbackMessage("chat-1"); ok {
		t.Fatal("expected tracked tool feedback message to be cleared")
	}

	mu.Lock()
	defer mu.Unlock()
	wantRequests := []string{
		"PATCH /channels/chat-1/messages/prog-1",
	}
	if !reflect.DeepEqual(requests, wantRequests) {
		t.Fatalf("requests = %v, want %v", requests, wantRequests)
	}
}

func TestEditMessage_UsesContextCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(time.Second):
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"msg-1"}`)
		}
	}))
	defer server.Close()

	origChannels := discordgo.EndpointChannels
	discordgo.EndpointChannels = server.URL + "/channels/"
	defer func() {
		discordgo.EndpointChannels = origChannels
	}()

	session, err := discordgo.New("Bot test-token")
	if err != nil {
		t.Fatalf("discordgo.New() error: %v", err)
	}
	session.Client = server.Client()

	ch := &DiscordChannel{
		BaseChannel: channels.NewBaseChannel("discord", nil, bus.NewMessageBus(), nil),
		session:     session,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	err = ch.EditMessage(ctx, "chat-1", "msg-1", "still running")
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected EditMessage() to fail when context times out")
	}
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("EditMessage() ignored context timeout, elapsed=%v", elapsed)
	}
}

func TestFinalizeTrackedToolFeedbackMessage_StopsTrackingBeforeEdit(t *testing.T) {
	ch := &DiscordChannel{
		progress: channels.NewToolFeedbackAnimator(nil),
	}
	ch.RecordToolFeedbackMessage("chat-1", "msg-1", "🔧 `read_file`")

	msgIDs, handled := ch.finalizeTrackedToolFeedbackMessage(
		context.Background(),
		"chat-1",
		"final reply",
		func(_ context.Context, chatID, messageID, content string) error {
			if _, ok := ch.currentToolFeedbackMessage(chatID); ok {
				t.Fatal("expected tracked tool feedback to be stopped before edit")
			}
			if chatID != "chat-1" || messageID != "msg-1" || content != "final reply" {
				t.Fatalf("unexpected edit args: %s %s %s", chatID, messageID, content)
			}
			return nil
		},
	)
	if !handled {
		t.Fatal("expected finalizeTrackedToolFeedbackMessage to handle tracked message")
	}
	if got, want := msgIDs, []string{"msg-1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("finalizeTrackedToolFeedbackMessage() ids = %v, want %v", got, want)
	}
}

func TestSend_NonToolFeedbackFinalizerStillStartsTTS(t *testing.T) {
	var (
		mu       sync.Mutex
		requests []string
	)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.Method+" "+r.URL.Path)
		mu.Unlock()

		switch {
		case r.Method == http.MethodPatch && r.URL.Path == "/channels/chat-1/messages/prog-1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"prog-1"}`)
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	origChannels := discordgo.EndpointChannels
	discordgo.EndpointChannels = server.URL + "/channels/"
	defer func() {
		discordgo.EndpointChannels = origChannels
	}()

	session, err := discordgo.New("Bot test-token")
	if err != nil {
		t.Fatalf("discordgo.New() error: %v", err)
	}
	session.Client = server.Client()

	ttsStarted := make(chan string, 1)
	ch := &DiscordChannel{
		BaseChannel: channels.NewBaseChannel("discord", nil, bus.NewMessageBus(), nil),
		session:     session,
		ctx:         context.Background(),
		typingStop:  make(map[string]chan struct{}),
		voiceSSRC:   make(map[string]map[uint32]string),
		tts:         tts.TTSProvider(stubTTSProvider{}),
	}
	ch.ttsVoiceFn = func(string) (*discordgo.VoiceConnection, bool) {
		return &discordgo.VoiceConnection{}, true
	}
	ch.playTTSFn = func(_ context.Context, _ *discordgo.VoiceConnection, text string, _ uint64) {
		ttsStarted <- text
	}
	ch.progress = channels.NewToolFeedbackAnimator(ch.EditMessage)
	ch.SetRunning(true)
	ch.RecordToolFeedbackMessage("chat-1", "prog-1", "🔧 `read_file`")

	ids, err := ch.Send(context.Background(), bus.OutboundMessage{
		ChatID:  "chat-1",
		Content: "final reply",
		Context: bus.InboundContext{
			Channel: "discord",
			ChatID:  "chat-1",
		},
	})
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if got, want := ids, []string{"prog-1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Send() ids = %v, want %v", got, want)
	}

	select {
	case got := <-ttsStarted:
		if got != "final reply" {
			t.Fatalf("TTS content = %q, want final reply", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected TTS to start for finalized tracked tool feedback reply")
	}
}

func TestHandleMessage_GroupHistoryCapturesSkippedMessages(t *testing.T) {
	store, err := grouphistory.Open(grouphistory.Options{Root: t.TempDir()})
	if err != nil {
		t.Fatalf("grouphistory.Open() error = %v", err)
	}
	prev := grouphistory.Default()
	grouphistory.SetDefault(store)
	defer func() {
		grouphistory.SetDefault(prev)
		_ = store.Close()
	}()

	var downloadHits atomic.Int32
	dlServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		downloadHits.Add(1)
		http.Error(w, "must not download", http.StatusInternalServerError)
	}))
	defer dlServer.Close()

	session, err := discordgo.New("Bot test-token")
	if err != nil {
		t.Fatalf("discordgo.New() error = %v", err)
	}
	session.State.User = &discordgo.User{ID: "bot-1", Username: "picoclaw"}

	msgBus := bus.NewMessageBus()
	cfg := &config.DiscordSettings{}
	base := channels.NewBaseChannel(
		"discord",
		cfg,
		msgBus,
		nil,
		channels.WithGroupTrigger(config.GroupTriggerConfig{MentionOnly: true}),
	)
	ch := &DiscordChannel{
		BaseChannel:      base,
		session:          session,
		config:           cfg,
		ctx:              context.Background(),
		typingStop:       make(map[string]chan struct{}),
		bus:              msgBus,
		botUserID:        "bot-1",
		voiceSSRC:        make(map[string]map[uint32]string),
		autoThreads:      make(map[string]string),
		autoThreadStarts: make(map[string]string),
	}
	ch.SetOwner(ch)

	// 1. Plain unmentioned group message with reply reference.
	ch.handleMessage(session, &discordgo.MessageCreate{Message: &discordgo.Message{
		ID:               "msg-text",
		ChannelID:        "chan-1",
		GuildID:          "guild-1",
		Content:          "casual chat",
		Author:           &discordgo.User{ID: "user-1", Username: "alice"},
		MessageReference: &discordgo.MessageReference{MessageID: "msg-orig", ChannelID: "chan-1", GuildID: "guild-1"},
	}})

	// 2. Attachment-only unmentioned group message (must not download attachment).
	ch.handleMessage(session, &discordgo.MessageCreate{Message: &discordgo.Message{
		ID:        "msg-file",
		ChannelID: "chan-1",
		GuildID:   "guild-1",
		Content:   "",
		Author:    &discordgo.User{ID: "user-2", Username: "bob"},
		Attachments: []*discordgo.MessageAttachment{
			{Filename: "report.pdf", URL: dlServer.URL + "/report.pdf"},
		},
	}})

	// 3. Empty whitespace-only message without attachments (must be ignored).
	ch.handleMessage(session, &discordgo.MessageCreate{Message: &discordgo.Message{
		ID:        "msg-empty",
		ChannelID: "chan-1",
		GuildID:   "guild-1",
		Content:   "   ",
		Author:    &discordgo.User{ID: "user-3", Username: "carol"},
	}})

	select {
	case msg := <-msgBus.InboundChan():
		t.Fatalf("skipped group message was unexpectedly forwarded: %+v", msg)
	case <-time.After(50 * time.Millisecond):
	}

	if got := downloadHits.Load(); got != 0 {
		t.Fatalf("attachment download hits = %d, want 0", got)
	}

	history, err := store.RecentContext(ch.Name(), "", "chan-1", 10, 4000)
	if err != nil {
		t.Fatalf("RecentContext() error = %v", err)
	}
	if !strings.Contains(history, "casual chat") {
		t.Fatalf("group history missing skipped text message: %q", history)
	}
	if !strings.Contains(history, "[attachment: report.pdf]") {
		t.Fatalf("group history missing attachment placeholder: %q", history)
	}
}

func TestDiscordSendMediaResult(t *testing.T) {
	store := media.NewFileMediaStore()
	tmp := filepath.Join(t.TempDir(), "img.png")
	if err := os.WriteFile(tmp, []byte("png-data"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	ref, err := store.Store(tmp, media.MediaMeta{Filename: "img.png", ContentType: "image/png"}, "discord:c1:m1")
	if err != nil {
		t.Fatalf("store.Store: %v", err)
	}

	newCh := func(sendFn func(context.Context, string, *discordgo.MessageSend) (*discordgo.Message, error)) *DiscordChannel {
		ch := &DiscordChannel{
			BaseChannel:   channels.NewBaseChannel("discord", nil, bus.NewMessageBus(), nil),
			sendComplexFn: sendFn,
		}
		ch.SetRunning(true)
		ch.SetMediaStore(store)
		return ch
	}

	// 1. Confirmed sends all parts with message ID.
	chOK := newCh(func(context.Context, string, *discordgo.MessageSend) (*discordgo.Message, error) {
		return &discordgo.Message{ID: "dc-msg-1"}, nil
	})
	res := chOK.SendMediaResult(context.Background(), bus.OutboundMediaMessage{
		ChatID: "c1",
		Parts:  []bus.MediaPart{{Ref: ref, Type: "image", Filename: "img.png"}},
	})
	if res.State != channels.DeliveryConfirmed || len(res.MessageIDs) != 1 || res.MessageIDs[0] != "dc-msg-1" {
		t.Fatalf("confirmed res = %+v", res)
	}

	// 2. Timeout reports DeliveryUnknown.
	chTimeout := newCh(func(context.Context, string, *discordgo.MessageSend) (*discordgo.Message, error) {
		return nil, context.DeadlineExceeded
	})
	res = chTimeout.SendMediaResult(context.Background(), bus.OutboundMediaMessage{
		ChatID: "c1",
		Parts:  []bus.MediaPart{{Ref: ref, Type: "image", Filename: "img.png"}},
	})
	if res.State != channels.DeliveryUnknown {
		t.Fatalf("timeout state = %s, want unknown", res.State)
	}

	// 3. Regular error reports DeliveryFailed.
	chFail := newCh(func(context.Context, string, *discordgo.MessageSend) (*discordgo.Message, error) {
		return nil, errors.New("boom")
	})
	res = chFail.SendMediaResult(context.Background(), bus.OutboundMediaMessage{
		ChatID: "c1",
		Parts:  []bus.MediaPart{{Ref: ref, Type: "image", Filename: "img.png"}},
	})
	if res.State != channels.DeliveryFailed {
		t.Fatalf("fail state = %s, want failed", res.State)
	}

	// 4. Unresolvable ref is not silently skipped.
	res = chOK.SendMediaResult(context.Background(), bus.OutboundMediaMessage{
		ChatID: "c1",
		Parts:  []bus.MediaPart{{Ref: "media://missing-ref", Type: "image"}},
	})
	if res.State != channels.DeliveryFailed || res.FailedPart != 0 {
		t.Fatalf("missing ref res = %+v, want failed at part 0", res)
	}
}
