package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/heartbeat"
	"github.com/sipeed/picoclaw/pkg/memstore"
	"github.com/sipeed/picoclaw/pkg/state"
)

func TestProactiveChatAllowed(t *testing.T) {
	allowed := []string{"", "direct", "private", "c2c"}
	for _, ct := range allowed {
		if !proactiveChatAllowed(ct) {
			t.Errorf("chat type %q must be allowed", ct)
		}
	}
	blocked := []string{"group", "Group", "guild", "channel", "room", "public"}
	for _, ct := range blocked {
		if proactiveChatAllowed(ct) {
			t.Errorf("chat type %q must be blocked", ct)
		}
	}
}

func TestRecallStatusForOutcome(t *testing.T) {
	cases := map[heartbeat.ProactiveOutcome]string{
		heartbeat.ProactiveSent:    memstore.RecallSent,
		heartbeat.ProactiveSilent:  memstore.RecallCancelled,
		heartbeat.ProactiveUnknown: memstore.RecallUnknown,
		heartbeat.ProactiveFailed:  memstore.RecallFailed,
	}
	for outcome, want := range cases {
		if got := recallStatusForOutcome(outcome); got != want {
			t.Errorf("outcome %d: got %q want %q", outcome, got, want)
		}
	}
}

func TestBuildSilencePromptSection(t *testing.T) {
	section := buildSilencePromptSection(72)
	if !strings.Contains(section, "72 hours") {
		t.Fatalf("section must mention idle hours: %q", section)
	}
	if !strings.Contains(section, "HEARTBEAT_OK") {
		t.Fatalf("section must allow a silent answer: %q", section)
	}
}

func TestSilenceProactiveProvider_Disabled(t *testing.T) {
	al, _, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()

	section, settle := al.SilenceProactiveProvider()(context.Background())
	if section != "" || settle != nil {
		t.Fatalf("disabled provider must return nothing, got %q", section)
	}
}

func TestSilenceProactiveProvider_SharedChatSkipped(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{Enabled: true, ProactiveRecallEnabled: true, ProactiveSilenceHours: 1}
	seedState(t, al, cfg.Agents.Defaults.Workspace, "telegram:42", "group", time.Now().Add(-3*time.Hour))

	section, _ := al.SilenceProactiveProvider()(context.Background())
	if section != "" {
		t.Fatalf("shared chat must not receive proactive section, got %q", section)
	}
}

func TestSilenceProactiveProvider_NotYetIdle(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{Enabled: true, ProactiveRecallEnabled: true, ProactiveSilenceHours: 72}
	seedState(t, al, cfg.Agents.Defaults.Workspace, "telegram:42", "direct", time.Now().Add(-time.Hour))

	section, _ := al.SilenceProactiveProvider()(context.Background())
	if section != "" {
		t.Fatalf("recent activity must not trigger, got %q", section)
	}
}

func TestSilenceProactiveProvider_DueCreatesOnceAndSettles(t *testing.T) {
	al, cfg, _, _, cleanup := newTestAgentLoop(t)
	defer cleanup()
	cfg.Memory = config.MemoryConfig{Enabled: true, ProactiveRecallEnabled: true, ProactiveSilenceHours: 1}
	seedState(t, al, cfg.Agents.Defaults.Workspace, "telegram:42", "direct", time.Now().Add(-3*time.Hour))

	provider := al.SilenceProactiveProvider()
	section, settle := provider(context.Background())
	if section == "" || settle == nil {
		t.Fatal("expected a proactive section and settle callback")
	}

	// Same-day second evaluation must be deduplicated.
	if section2, _ := provider(context.Background()); section2 != "" {
		t.Fatalf("duplicate recall must not produce a section, got %q", section2)
	}

	settle(heartbeat.ProactiveSent)

	store, err := memstore.OpenForWorkspace(cfg.Agents.Defaults.Workspace, memstore.Config{Enabled: true})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	recalls, err := store.ListRecalls(context.Background(), memstore.DomainLegacyUnassigned, 10)
	if err != nil {
		t.Fatalf("list recalls: %v", err)
	}
	if len(recalls) != 1 {
		t.Fatalf("expected 1 recall, got %d", len(recalls))
	}
	if recalls[0].Status != memstore.RecallSent {
		t.Fatalf("expected sent status, got %q", recalls[0].Status)
	}
	if recalls[0].TriggerKind != "silence" {
		t.Fatalf("expected silence trigger, got %q", recalls[0].TriggerKind)
	}
}

// seedState writes a state.json with an old timestamp and reloads the loop's
// state manager so silence thresholds can be tested deterministically.
func seedState(t *testing.T, al *AgentLoop, workspace, lastChannel, chatType string, seen time.Time) {
	t.Helper()
	dir := filepath.Join(workspace, "state")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir state: %v", err)
	}
	data, err := json.Marshal(state.State{
		LastChannel:  lastChannel,
		LastChatType: chatType,
		Timestamp:    seen,
	})
	if err != nil {
		t.Fatalf("marshal state: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state.json"), data, 0o600); err != nil {
		t.Fatalf("write state: %v", err)
	}
	al.state = state.NewManager(workspace)
}