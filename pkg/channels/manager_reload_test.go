package channels

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

type reloadTestChannel struct {
	BaseChannel
	value    string
	fail     bool
	stopped  atomic.Bool
	mu       sync.Mutex
	text     []string
	mediaIDs []string
}

func (c *reloadTestChannel) Start(context.Context) error {
	if c.fail {
		return fmt.Errorf("candidate start failed")
	}
	return nil
}

func (c *reloadTestChannel) Stop(context.Context) error {
	c.stopped.Store(true)
	return nil
}

func (c *reloadTestChannel) Send(_ context.Context, msg bus.OutboundMessage) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.text = append(c.text, c.value+":"+msg.Content)
	return []string{"text-" + c.value}, nil
}

func (c *reloadTestChannel) SendMedia(_ context.Context, msg bus.OutboundMediaMessage) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mediaIDs = append(c.mediaIDs, c.value)
	return []string{"media-" + c.value}, nil
}

var reloadFactorySeq atomic.Int64

func registerReloadTestFactory(t *testing.T) (string, func() []*reloadTestChannel) {
	t.Helper()
	factoryName := fmt.Sprintf("reload_test_%d", reloadFactorySeq.Add(1))
	var mu sync.Mutex
	var created []*reloadTestChannel
	RegisterFactory(factoryName, func(channelName, _ string, cfg *config.Config, _ *bus.MessageBus) (Channel, error) {
		var settings struct {
			Value string `json:"value"`
			Fail  bool   `json:"fail_start"`
		}
		if bc := cfg.Channels.Get(channelName); bc != nil {
			_ = json.Unmarshal(bc.Settings, &settings)
		}
		ch := &reloadTestChannel{value: settings.Value, fail: settings.Fail}
		mu.Lock()
		created = append(created, ch)
		mu.Unlock()
		return ch, nil
	})
	return factoryName, func() []*reloadTestChannel {
		mu.Lock()
		defer mu.Unlock()
		return append([]*reloadTestChannel(nil), created...)
	}
}

func reloadTestConfig(factoryName, value string, fail bool) *config.Config {
	cfg := config.DefaultConfig()
	failJSON := "false"
	if fail {
		failJSON = "true"
	}
	cfg.Channels["alias"] = &config.Channel{
		Enabled:  true,
		Type:     factoryName,
		Settings: config.RawNode(fmt.Sprintf(`{"value":%q,"fail_start":%s}`, value, failJSON)),
	}
	return cfg
}

func waitForInstance(t *testing.T, instances func() []*reloadTestChannel, want int) []*reloadTestChannel {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		got := instances()
		if len(got) >= want {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("instances = %d, want %d", len(got), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestReloadSameNameSwapsWorkerGenerationAndDeliversMedia(t *testing.T) {
	ctx := context.Background()
	factoryName, instances := registerReloadTestFactory(t)
	cfg := reloadTestConfig(factoryName, "v1", false)
	m, err := NewManager(cfg, bus.NewMessageBus(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.StartAll(ctx); err != nil {
		t.Fatal(err)
	}
	defer m.StopAll(ctx)
	oldCh := waitForInstance(t, instances, 1)[0]
	msg := testOutboundMessage(bus.OutboundMessage{Channel: "alias", ChatID: "1", Content: "hello"})
	if res := m.SendMessageResult(ctx, msg); res.State != DeliveryConfirmed || len(oldCh.text) != 1 {
		t.Fatalf("initial send result=%+v old=%+v", res, oldCh.text)
	}

	cfg2 := reloadTestConfig(factoryName, "v2", false)
	if err := m.Reload(ctx, cfg2); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	all := waitForInstance(t, instances, 2)
	newCh := all[1]
	if !oldCh.stopped.Load() {
		t.Fatal("old channel was not stopped")
	}
	res := m.SendMessageResult(ctx, testOutboundMessage(bus.OutboundMessage{
		Channel: "alias", ChatID: "1", Content: "after",
	}))
	if res.State != DeliveryConfirmed || len(newCh.text) != 1 || strings.HasPrefix(newCh.text[0], "v1") {
		t.Fatalf("text after reload result=%+v new=%+v old=%+v", res, newCh.text, oldCh.text)
	}
	mediaMsg := testOutboundMediaMessage(bus.OutboundMediaMessage{
		Context: bus.NewOutboundContext("alias", "1", ""),
		Parts:   []bus.MediaPart{{Type: "image", Ref: "media://1"}},
	})
	if err := m.SendMedia(ctx, mediaMsg); err != nil {
		t.Fatalf("media after reload: %v", err)
	}
	if len(newCh.mediaIDs) != 1 || len(oldCh.mediaIDs) != 0 {
		t.Fatalf("media routing new=%+v old=%+v", newCh.mediaIDs, oldCh.mediaIDs)
	}
}

func TestReloadCandidateStartFailureKeepsOldGeneration(t *testing.T) {
	ctx := context.Background()
	factoryName, instances := registerReloadTestFactory(t)
	cfg := reloadTestConfig(factoryName, "v1", false)
	m, err := NewManager(cfg, bus.NewMessageBus(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.StartAll(ctx); err != nil {
		t.Fatal(err)
	}
	defer m.StopAll(ctx)
	oldCh := waitForInstance(t, instances, 1)[0]

	cfg2 := reloadTestConfig(factoryName, "v2", true)
	if err := m.Reload(ctx, cfg2); err == nil {
		t.Fatal("Reload must fail when the candidate cannot start")
	}
	all := waitForInstance(t, instances, 2)
	if !all[1].fail {
		t.Fatalf("candidate = %+v", all[1])
	}
	if oldCh.stopped.Load() {
		t.Fatal("old channel must remain running after candidate failure")
	}
	res := m.SendMessageResult(ctx, testOutboundMessage(bus.OutboundMessage{
		Channel: "alias", ChatID: "1", Content: "still-old",
	}))
	if res.State != DeliveryConfirmed || len(oldCh.text) != 1 {
		t.Fatalf("old generation unusable: res=%+v old=%+v", res, oldCh.text)
	}
}

func TestAliasChannelFingerprintTracksDeclaredTypeCredential(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Channels["my_tg"] = &config.Channel{
		Enabled:  true,
		Type:     config.ChannelTelegram,
		Settings: config.RawNode(`{"enabled":true,"token":"secret-one"}`),
	}
	h1 := toChannelHashes(cfg)
	if len(h1) != 1 || strings.Contains(h1["my_tg"], "secret-one") {
		t.Fatalf("hash leaked secret or missing: %+v", h1)
	}
	cfg2 := config.DefaultConfig()
	cfg2.Channels["my_tg"] = &config.Channel{
		Enabled:  true,
		Type:     config.ChannelTelegram,
		Settings: config.RawNode(`{"enabled":true,"token":"secret-two"}`),
	}
	h2 := toChannelHashes(cfg2)
	if h1["my_tg"] == h2["my_tg"] {
		t.Fatal("alias credential change must change fingerprint")
	}
	added, removed, changed := compareChannels(h1, h2)
	if len(added) != 0 || len(removed) != 0 || len(changed) != 1 || changed[0] != "my_tg" {
		t.Fatalf("diff added=%v removed=%v changed=%v", added, removed, changed)
	}
}
