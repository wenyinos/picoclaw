package heartbeat

import (
	"context"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/tools"
)

func TestExecuteHeartbeat_ProactiveSectionInjected(t *testing.T) {
	tmpDir := t.TempDir()
	hs := NewHeartbeatService(tmpDir, 30, true)
	hs.stopChan = make(chan struct{}) // enable for testing

	var gotPrompt string
	hs.SetHandler(func(prompt, channel, chatID string) *tools.ToolResult {
		gotPrompt = prompt
		return &tools.ToolResult{Silent: true}
	})
	hs.SetProactiveProvider(func(ctx context.Context) (string, func(ProactiveOutcome)) {
		return "## proactive section", func(ProactiveOutcome) {}
	})

	// HEARTBEAT.md is missing, so the regular prompt is empty; the proactive
	// section alone must still reach the handler.
	hs.executeHeartbeat()

	if !strings.Contains(gotPrompt, "proactive section") {
		t.Fatalf("expected proactive section in prompt, got %q", gotPrompt)
	}
}

func TestExecuteHeartbeat_ProactiveSettledSilent(t *testing.T) {
	tmpDir := t.TempDir()
	hs := NewHeartbeatService(tmpDir, 30, true)
	hs.stopChan = make(chan struct{})

	var settled *ProactiveOutcome
	hs.SetProactiveProvider(func(ctx context.Context) (string, func(ProactiveOutcome)) {
		return "section", func(o ProactiveOutcome) {
			v := o
			settled = &v
		}
	})
	hs.SetHandler(func(prompt, channel, chatID string) *tools.ToolResult {
		return &tools.ToolResult{Silent: true}
	})

	hs.executeHeartbeat()

	if settled == nil || *settled != ProactiveSilent {
		t.Fatalf("expected ProactiveSilent, got %v", settled)
	}
}

func TestExecuteHeartbeat_ProactiveSettledSent(t *testing.T) {
	tmpDir := t.TempDir()
	hs := NewHeartbeatService(tmpDir, 30, true)
	hs.stopChan = make(chan struct{})
	msgBus := bus.NewMessageBus()
	hs.SetBus(msgBus)
	if err := hs.state.SetLastChannel("telegram:42"); err != nil {
		t.Fatalf("set last channel: %v", err)
	}
	if err := hs.state.SetLastChatType("direct"); err != nil {
		t.Fatalf("set last chat type: %v", err)
	}

	var settled *ProactiveOutcome
	hs.SetProactiveProvider(func(ctx context.Context) (string, func(ProactiveOutcome)) {
		return "section", func(o ProactiveOutcome) {
			v := o
			settled = &v
		}
	})
	hs.SetHandler(func(prompt, channel, chatID string) *tools.ToolResult {
		return &tools.ToolResult{ForUser: "hello", Silent: false}
	})

	hs.executeHeartbeat()

	if settled == nil || *settled != ProactiveUnknown {
		t.Fatalf("expected ProactiveUnknown for bus fallback without delivery receipt, got %v", settled)
	}
}

func TestExecuteHeartbeat_ProactiveNilResultFails(t *testing.T) {
	tmpDir := t.TempDir()
	hs := NewHeartbeatService(tmpDir, 30, true)
	hs.stopChan = make(chan struct{})

	var settled *ProactiveOutcome
	hs.SetProactiveProvider(func(ctx context.Context) (string, func(ProactiveOutcome)) {
		return "section", func(o ProactiveOutcome) {
			v := o
			settled = &v
		}
	})
	hs.SetHandler(func(prompt, channel, chatID string) *tools.ToolResult {
		return nil
	})

	hs.executeHeartbeat()

	if settled == nil || *settled != ProactiveFailed {
		t.Fatalf("expected ProactiveFailed, got %v", settled)
	}
}

func TestExecuteHeartbeat_NoPromptNoProactiveSkipsHandler(t *testing.T) {
	tmpDir := t.TempDir()
	hs := NewHeartbeatService(tmpDir, 30, true)
	hs.stopChan = make(chan struct{})
	hs.SetProactiveProvider(func(ctx context.Context) (string, func(ProactiveOutcome)) {
		return "", nil
	})
	called := false
	hs.SetHandler(func(prompt, channel, chatID string) *tools.ToolResult {
		called = true
		return &tools.ToolResult{Silent: true}
	})

	hs.executeHeartbeat()

	if called {
		t.Fatal("handler must not run without a prompt or proactive section")
	}
}

func TestCombineHeartbeatPrompt(t *testing.T) {
	if got := combineHeartbeatPrompt("", "p"); got != "p" {
		t.Fatalf("empty regular: got %q", got)
	}
	if got := combineHeartbeatPrompt("r", ""); got != "r" {
		t.Fatalf("empty proactive: got %q", got)
	}
	if got := combineHeartbeatPrompt("r", "p"); !strings.Contains(got, "r") || !strings.Contains(got, "p") {
		t.Fatalf("both parts missing: %q", got)
	}
}
