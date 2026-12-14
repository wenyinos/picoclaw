package agent

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	linechannel "github.com/sipeed/picoclaw/pkg/channels/line"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
	"github.com/sipeed/picoclaw/pkg/tools"
)

type capabilityTestChannel struct {
	fakeChannel
	caps channels.CapabilitySet
}

func (c *capabilityTestChannel) SendMedia(context.Context, bus.OutboundMediaMessage) ([]string, error) {
	return nil, nil
}

func (c *capabilityTestChannel) Capabilities() channels.CapabilitySet {
	return c.caps
}

type gateTestChannelManager struct {
	recordingChannelManager
	channels map[string]channels.Channel
}

func (m *gateTestChannelManager) GetChannel(name string) (channels.Channel, bool) {
	ch, ok := m.channels[name]
	return ch, ok
}

func newGateTestAgentLoop(t *testing.T, channelMap map[string]channels.Channel) *AgentLoop {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.Channels = config.ChannelsConfig{
		"line": &config.Channel{
			Type:         config.ChannelLINE,
			Enabled:      true,
			VoiceEnabled: true,
		},
		"telegram": &config.Channel{
			Type:         config.ChannelTelegram,
			Enabled:      true,
			VoiceEnabled: true,
		},
		"mediaonly": &config.Channel{
			Type:         config.ChannelTelegram,
			Enabled:      true,
			VoiceEnabled: true,
		},
	}
	messageBus := bus.NewMessageBus()
	t.Cleanup(messageBus.Close)
	lineSettings := &config.LINESettings{}
	lineSettings.ChannelSecret.Set("secret")
	lineSettings.ChannelAccessToken.Set("token")
	lineCh, err := linechannel.NewLINEChannel(&config.Channel{Type: config.ChannelLINE}, lineSettings, messageBus)
	if err != nil {
		t.Fatalf("NewLINEChannel: %v", err)
	}
	channelMap["line"] = lineCh
	cm := &gateTestChannelManager{channels: channelMap}
	return &AgentLoop{cfg: cfg, channelManager: cm}
}

func TestMediaGatesRequirePerMediaCapabilities(t *testing.T) {
	telegramCh := &capabilityTestChannel{
		fakeChannel: fakeChannel{id: "telegram"},
		caps: channels.CapabilitySet{
			channels.CapabilityMedia: true,
			channels.CapabilityImage: true,
			channels.CapabilityVoice: true,
		},
	}
	mediaOnlyCh := &capabilityTestChannel{
		fakeChannel: fakeChannel{id: "mediaonly"},
		caps: channels.CapabilitySet{
			channels.CapabilityMedia: true,
		},
	}
	al := newGateTestAgentLoop(t, map[string]channels.Channel{
		"telegram":  telegramCh,
		"mediaonly": mediaOnlyCh,
	})

	if err := al.imageChannelGate("line"); err == nil {
		t.Fatal("LINE image gate should reject placeholder media")
	}
	if err := al.voiceChannelGate("line"); err == nil {
		t.Fatal("LINE voice gate should reject placeholder media")
	}
	if err := al.imageChannelGate("mediaonly"); err == nil {
		t.Fatal("media-only channel should not pass image gate")
	}
	if err := al.voiceChannelGate("mediaonly"); err == nil {
		t.Fatal("media-only channel should not pass voice gate")
	}
	if err := al.imageChannelGate("telegram"); err != nil {
		t.Fatalf("real image channel rejected: %v", err)
	}
	if err := al.voiceChannelGate("telegram"); err != nil {
		t.Fatalf("real voice channel rejected: %v", err)
	}
	if err := al.imageChannelGate("missing"); err == nil {
		t.Fatal("missing channel should fail closed")
	}
}

type countingTTSProvider struct {
	calls atomic.Int32
}

func (p *countingTTSProvider) Name() string { return "counting-tts" }

func (p *countingTTSProvider) Synthesize(context.Context, string) (io.ReadCloser, error) {
	p.calls.Add(1)
	return io.NopCloser(strings.NewReader("ID3audio")), nil
}

func TestLINEToolsRejectedBeforeExternalCalls(t *testing.T) {
	telegramCh := &capabilityTestChannel{
		fakeChannel: fakeChannel{id: "telegram"},
		caps: channels.CapabilitySet{
			channels.CapabilityMedia: true,
			channels.CapabilityImage: true,
			channels.CapabilityVoice: true,
		},
	}
	al := newGateTestAgentLoop(t, map[string]channels.Channel{
		"telegram": telegramCh,
	})

	var searchCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		searchCalls.Add(1)
		http.Error(w, "unexpected search", http.StatusInternalServerError)
	}))
	defer server.Close()

	store := media.NewFileMediaStore()
	imageTool, err := tools.NewSendImageTool(t.TempDir(), 1<<20, store, "")
	if err != nil {
		t.Fatalf("NewSendImageTool: %v", err)
	}
	imageTool.SetTavilySearch([]string{"key"}, server.URL, true)
	imageTool.SetChannelGate(al.imageChannelGate)
	result := imageTool.Execute(
		tools.WithToolContext(context.Background(), "line", "chat-1"),
		map[string]any{"query": "cat"},
	)
	if !result.IsError {
		t.Fatal("send_image on LINE should be rejected")
	}
	if calls := searchCalls.Load(); calls != 0 {
		t.Fatalf("LINE send_image triggered %d external requests, want 0", calls)
	}

	provider := &countingTTSProvider{}
	ttsTool := tools.NewSendTTSTool(provider, store)
	ttsTool.SetChannelGate(al.voiceChannelGate)
	result = ttsTool.Execute(
		tools.WithToolContext(context.Background(), "line", "chat-1"),
		map[string]any{"text": "hello"},
	)
	if !result.IsError {
		t.Fatal("send_tts on LINE should be rejected")
	}
	if calls := provider.calls.Load(); calls != 0 {
		t.Fatalf("LINE send_tts triggered %d synthesis calls, want 0", calls)
	}

	// A real media channel still gets through the same gates.
	result = ttsTool.Execute(
		tools.WithToolContext(context.Background(), "telegram", "chat-1"),
		map[string]any{"text": "hello"},
	)
	if result.IsError {
		t.Fatalf("telegram send_tts rejected: %v", result.Err)
	}
	if calls := provider.calls.Load(); calls != 1 {
		t.Fatalf("telegram send_tts synthesis calls = %d, want 1", calls)
	}
}
