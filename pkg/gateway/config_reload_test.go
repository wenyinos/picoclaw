package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/agent"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/providers"
)

type reloadFakeProvider struct{ model string }

func (p *reloadFakeProvider) Chat(
	context.Context,
	[]providers.Message,
	[]providers.ToolDefinition,
	string,
	map[string]any,
) (*providers.LLMResponse, error) {
	return &providers.LLMResponse{Content: "ok"}, nil
}

func (p *reloadFakeProvider) GetDefaultModel() string { return p.model }

func waitReloadSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for config watcher signal")
	}
}

func TestConfigWatcherObservesLatestConfigAndSecurityChanges(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.MaxParallelTurns = 1
	if err := config.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	state := newConfigReloadState(configPath)
	ch, stop := setupConfigWatcherPollingInterval(configPath, false, state, 10*time.Millisecond)
	defer stop()

	for i := 2; i <= 4; i++ {
		cfg.Agents.Defaults.MaxParallelTurns = i
		if err := config.SaveConfig(configPath, cfg); err != nil {
			t.Fatal(err)
		}
	}
	waitReloadSignal(t, ch)
	loaded, err := config.LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Agents.Defaults.MaxParallelTurns != 4 {
		t.Fatalf("latest config generation not loaded: got %d", loaded.Agents.Defaults.MaxParallelTurns)
	}
	// Not yet marked applied: watcher must keep signalling for retry.
	waitReloadSignal(t, ch)

	sig, err := computeConfigFileSignature(configPath)
	if err != nil {
		t.Fatal(err)
	}
	state.markApplied(sig)
	// Drain any stale signal queued between waitReloadSignal and markApplied.
	for {
		select {
		case <-ch:
		default:
			goto drained
		}
	}
drained:
	time.Sleep(40 * time.Millisecond)
	select {
	case <-ch:
		t.Fatal("watcher signalled after applied generation was acknowledged")
	default:
	}

	// Credential-only rotation in .security.yml must change the generation.
	secPath := config.SecurityPath(configPath)
	if err := os.WriteFile(secPath, []byte("model_list: []\n# rotated\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitReloadSignal(t, ch)
}

func TestHandleConfigReloadProviderFailureKeepsOldGeneration(t *testing.T) {
	workspace := t.TempDir()
	oldCfg := config.DefaultConfig()
	oldCfg.Agents.Defaults.Workspace = workspace
	oldProvider := &reloadFakeProvider{model: "old"}
	msgBus := bus.NewMessageBus()
	al := agent.NewAgentLoop(oldCfg, msgBus, oldProvider)
	defer al.Close()
	cm, err := channels.NewManager(oldCfg, msgBus, nil)
	if err != nil {
		t.Fatal(err)
	}
	services := &services{ChannelManager: cm}
	var providerRef providers.LLMProvider = oldProvider

	newCfg := config.DefaultConfig()
	newCfg.Agents.Defaults.Workspace = workspace
	err = handleConfigReload(context.Background(), al, newCfg, &providerRef, services, msgBus, false, true)
	if err == nil {
		t.Fatal("expected provider creation failure")
	}
	if providerRef != oldProvider {
		t.Fatal("provider was replaced despite candidate failure")
	}
	if al.GetConfig() != oldCfg {
		t.Fatal("agent config was replaced despite candidate failure")
	}
	if services.ChannelManager != cm {
		t.Fatal("channel manager changed despite candidate failure")
	}
}

var gatewayReloadTestFailFactorySeq int

func TestHandleConfigReloadChannelFailureKeepsOldGeneration(t *testing.T) {
	workspace := t.TempDir()
	oldCfg := config.DefaultConfig()
	oldCfg.Agents.Defaults.Workspace = workspace
	oldProvider := &reloadFakeProvider{model: "old"}
	msgBus := bus.NewMessageBus()
	al := agent.NewAgentLoop(oldCfg, msgBus, oldProvider)
	defer al.Close()
	cm, err := channels.NewManager(oldCfg, msgBus, nil)
	if err != nil {
		t.Fatal(err)
	}
	services := &services{ChannelManager: cm}
	var providerRef providers.LLMProvider = oldProvider

	gatewayReloadTestFailFactorySeq++
	factory := fmt.Sprintf("gateway_reload_fail_%d", gatewayReloadTestFailFactorySeq)
	channels.RegisterFactory(
		factory,
		func(name, _ string, _ *config.Config, _ *bus.MessageBus) (channels.Channel, error) {
			return &failingReloadChannel{}, nil
		},
	)
	newCfg := config.DefaultConfig()
	newCfg.Agents.Defaults.Workspace = workspace
	raw, _ := json.Marshal(map[string]any{"fail": true})
	newCfg.Channels["alias"] = &config.Channel{Enabled: true, Type: factory, Settings: config.RawNode(raw)}

	err = handleConfigReload(context.Background(), al, newCfg, &providerRef, services, msgBus, true, true)
	if err == nil {
		t.Fatal("expected channel candidate start failure")
	}
	if providerRef != oldProvider {
		t.Fatal("provider was replaced despite channel failure")
	}
	if al.GetConfig() != oldCfg {
		t.Fatal("agent config was replaced despite channel failure")
	}
}

type failingReloadChannel struct {
	channels.BaseChannel
}

func (c *failingReloadChannel) Start(context.Context) error {
	return fmt.Errorf("injected candidate start failure")
}

func (c *failingReloadChannel) Stop(context.Context) error { return nil }

func (c *failingReloadChannel) Send(context.Context, bus.OutboundMessage) ([]string, error) {
	return nil, nil
}
