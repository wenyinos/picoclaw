package channels

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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

func TestDynamicServeMux_ConcurrentServeAndRegister(t *testing.T) {
	mux := newDynamicServeMux()
	entered := make(chan struct{})
	release := make(chan struct{})

	mux.Handle("/slow/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-entered:
		default:
			close(entered)
		}
		<-release
		w.WriteHeader(http.StatusOK)
	}))

	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		req := httptest.NewRequest(http.MethodGet, "/slow/test", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("slow handler status = %d, want 200", rec.Code)
		}
	}()

	<-entered

	// While /slow/test is executing, Handle must not block on dm.mu.RLock.
	registerDone := make(chan struct{})
	go func() {
		defer close(registerDone)
		mux.Handle("/fast", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusAccepted)
		}))
	}()

	select {
	case <-registerDone:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("dynamicServeMux.Handle blocked while another handler was serving")
	}

	reqFast := httptest.NewRequest(http.MethodGet, "/fast", nil)
	recFast := httptest.NewRecorder()
	mux.ServeHTTP(recFast, reqFast)
	if recFast.Code != http.StatusAccepted {
		close(release)
		t.Fatalf("fast handler status = %d, want 202", recFast.Code)
	}

	close(release)
	<-serveDone

	// Concurrent stress test for ServeHTTP, Handle, and Unhandle under -race.
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			pattern := fmt.Sprintf("/dyn/%d", id%4)
			for j := 0; j < 100; j++ {
				mux.Handle(pattern, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusOK)
				}))
				req := httptest.NewRequest(http.MethodGet, pattern, nil)
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, req)
				if j%3 == 0 {
					mux.Unhandle(pattern)
				}
			}
		}(i)
	}
	wg.Wait()

	reqMiss := httptest.NewRequest(http.MethodGet, "/nonexistent", nil)
	recMiss := httptest.NewRecorder()
	mux.ServeHTTP(recMiss, reqMiss)
	if recMiss.Code != http.StatusNotFound {
		t.Fatalf("missing handler status = %d, want 404", recMiss.Code)
	}
}
