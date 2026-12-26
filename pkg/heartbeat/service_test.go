package heartbeat

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/tools"
)

func TestExecuteHeartbeat_Async(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "heartbeat-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	hs := NewHeartbeatService(tmpDir, 30, true)
	hs.stopChan = make(chan struct{}) // Enable for testing

	asyncCalled := false
	asyncResult := &tools.ToolResult{
		ForLLM:  "Background task started",
		ForUser: "Task started in background",
		Silent:  false,
		IsError: false,
		Async:   true,
	}

	hs.SetHandler(func(prompt, channel, chatID string) *tools.ToolResult {
		asyncCalled = true
		if prompt == "" {
			t.Error("Expected non-empty prompt")
		}
		return asyncResult
	})

	// Create HEARTBEAT.md
	os.WriteFile(filepath.Join(tmpDir, "HEARTBEAT.md"), []byte("Test task"), 0o644)

	// Execute heartbeat directly (internal method for testing)
	hs.executeHeartbeat()

	if !asyncCalled {
		t.Error("Expected handler to be called")
	}
}

func TestExecuteHeartbeat_ResultLogging(t *testing.T) {
	tests := []struct {
		name    string
		result  *tools.ToolResult
		wantLog string
	}{
		{
			name: "error result",
			result: &tools.ToolResult{
				ForLLM:  "Heartbeat failed: connection error",
				ForUser: "",
				Silent:  false,
				IsError: true,
				Async:   false,
			},
			wantLog: "error message",
		},
		{
			name: "silent result",
			result: &tools.ToolResult{
				ForLLM:  "Heartbeat completed successfully",
				ForUser: "",
				Silent:  true,
				IsError: false,
				Async:   false,
			},
			wantLog: "completion message",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir, err := os.MkdirTemp("", "heartbeat-test-*")
			if err != nil {
				t.Fatalf("Failed to create temp dir: %v", err)
			}
			defer os.RemoveAll(tmpDir)

			hs := NewHeartbeatService(tmpDir, 30, true)
			hs.stopChan = make(chan struct{}) // Enable for testing

			hs.SetHandler(func(prompt, channel, chatID string) *tools.ToolResult {
				return tt.result
			})

			os.WriteFile(filepath.Join(tmpDir, "HEARTBEAT.md"), []byte("Test task"), 0o644)
			hs.executeHeartbeat()

			logFile := filepath.Join(tmpDir, "heartbeat.log")
			data, err := os.ReadFile(logFile)
			if err != nil {
				t.Fatalf("Failed to read log file: %v", err)
			}
			if string(data) == "" {
				t.Errorf("Expected log file to contain %s", tt.wantLog)
			}
		})
	}
}

func TestHeartbeatService_StartStop(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "heartbeat-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	hs := NewHeartbeatService(tmpDir, 1, true)

	err = hs.Start()
	if err != nil {
		t.Fatalf("Failed to start heartbeat service: %v", err)
	}

	hs.Stop()

	time.Sleep(100 * time.Millisecond)
}

func TestHeartbeatService_Disabled(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "heartbeat-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	hs := NewHeartbeatService(tmpDir, 1, false)

	if hs.enabled != false {
		t.Error("Expected service to be disabled")
	}

	err = hs.Start()
	_ = err // Disabled service returns nil
}

func TestExecuteHeartbeat_NilResult(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "heartbeat-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	hs := NewHeartbeatService(tmpDir, 30, true)
	hs.stopChan = make(chan struct{}) // Enable for testing

	hs.SetHandler(func(prompt, channel, chatID string) *tools.ToolResult {
		return nil
	})

	// Create HEARTBEAT.md
	os.WriteFile(filepath.Join(tmpDir, "HEARTBEAT.md"), []byte("Test task"), 0o644)

	// Should not panic with nil result
	hs.executeHeartbeat()
}

// TestLogPath verifies heartbeat log is written to workspace directory
func TestLogPath(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "heartbeat-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	hs := NewHeartbeatService(tmpDir, 30, true)

	// Write a log entry
	hs.logf("INFO", "Test log entry")

	// Verify log file exists at workspace root
	expectedLogPath := filepath.Join(tmpDir, "heartbeat.log")
	if _, err := os.Stat(expectedLogPath); os.IsNotExist(err) {
		t.Errorf("Expected log file at %s, but it doesn't exist", expectedLogPath)
	}
}

// TestHeartbeatFilePath verifies HEARTBEAT.md is at workspace root
func TestHeartbeatFilePath(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "heartbeat-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	hs := NewHeartbeatService(tmpDir, 30, true)

	// Trigger default template creation
	hs.buildPrompt()

	// Verify HEARTBEAT.md exists at workspace root
	expectedPath := filepath.Join(tmpDir, "HEARTBEAT.md")
	if _, err := os.Stat(expectedPath); os.IsNotExist(err) {
		t.Errorf("Expected HEARTBEAT.md at %s, but it doesn't exist", expectedPath)
	}
}

func TestBuildPrompt_DefaultTemplateStaysIdle(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "heartbeat-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	hs := NewHeartbeatService(tmpDir, 30, true)
	hs.createDefaultHeartbeatTemplate()

	if prompt := hs.buildPrompt(); prompt != "" {
		t.Fatalf("buildPrompt() = %q, want empty prompt for untouched default template", prompt)
	}
}

func TestBuildPrompt_UserTasksAfterMarkerProducePrompt(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "heartbeat-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	hs := NewHeartbeatService(tmpDir, 30, true)
	hs.createDefaultHeartbeatTemplate()

	path := filepath.Join(tmpDir, "HEARTBEAT.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Failed to read HEARTBEAT.md: %v", err)
	}
	updated := string(data) + "\n- Check unread Feishu messages\n"
	if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
		t.Fatalf("Failed to update HEARTBEAT.md: %v", err)
	}

	prompt := hs.buildPrompt()
	if prompt == "" {
		t.Fatal("buildPrompt() = empty, want non-empty prompt when user tasks are present")
	}
	if !strings.Contains(prompt, "Check unread Feishu messages") {
		t.Fatalf("prompt = %q, want user task content", prompt)
	}
}

func TestExecuteHeartbeatSkipsNonPrivateOrUnknownDestination(t *testing.T) {
	for _, tc := range []struct {
		name     string
		channel  string
		chatType string
	}{
		{"group", "telegram:group-1", "group"},
		{"unknown-type", "telegram:42", ""},
		{"channel", "telegram:channel-1", "channel"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			hs := NewHeartbeatService(tmpDir, 30, true)
			hs.stopChan = make(chan struct{})
			if err := hs.state.SetLastChannel(tc.channel); err != nil {
				t.Fatal(err)
			}
			if err := hs.state.SetLastChatType(tc.chatType); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(tmpDir, "HEARTBEAT.md"), []byte("Test task"), 0o644); err != nil {
				t.Fatal(err)
			}
			called := false
			hs.SetHandler(func(prompt, channel, chatID string) *tools.ToolResult {
				called = true
				return &tools.ToolResult{Silent: true}
			})
			hs.executeHeartbeat()
			if called {
				t.Fatalf("handler ran for %s destination", tc.name)
			}
		})
	}
}

func TestExecuteHeartbeatUsesPrivateDestinationSnapshot(t *testing.T) {
	tmpDir := t.TempDir()
	hs := NewHeartbeatService(tmpDir, 30, true)
	hs.stopChan = make(chan struct{})
	msgBus := bus.NewMessageBus()
	hs.SetBus(msgBus)
	if err := hs.state.SetLastChannel("telegram:42"); err != nil {
		t.Fatal(err)
	}
	if err := hs.state.SetLastChatType("direct"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "HEARTBEAT.md"), []byte("Test task"), 0o644); err != nil {
		t.Fatal(err)
	}
	var gotDest Destination
	hs.SetMetaHandler(func(prompt string, dest Destination) *tools.ToolResult {
		gotDest = dest
		return &tools.ToolResult{ForUser: "hello"}
	})
	hs.executeHeartbeat()
	if gotDest.Channel != "telegram" || gotDest.ChatID != "42" || gotDest.ChatType != "direct" {
		t.Fatalf("destination = %+v", gotDest)
	}
	select {
	case msg := <-msgBus.OutboundChan():
		if msg.Context.Channel != "telegram" || msg.Context.ChatID != "42" || msg.Context.ChatType != "direct" ||
			msg.Content != "hello" {
			t.Fatalf("outbound = %+v", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("heartbeat response was not published")
	}
}

func TestExecuteHeartbeatBusFallbackReturnsUnknownAndPreservesChatType(t *testing.T) {
	tmpDir := t.TempDir()
	hs := NewHeartbeatService(tmpDir, 30, true)
	hs.stopChan = make(chan struct{})
	msgBus := bus.NewMessageBus()
	hs.SetBus(msgBus)
	if err := hs.state.SetLastChannel("telegram:42"); err != nil {
		t.Fatal(err)
	}
	if err := hs.state.SetLastChatType("direct"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "HEARTBEAT.md"), []byte("Test task"), 0o644); err != nil {
		t.Fatal(err)
	}
	hs.SetMetaHandler(func(prompt string, dest Destination) *tools.ToolResult {
		return &tools.ToolResult{ForUser: "fallback reply"}
	})
	var settled *ProactiveOutcome
	hs.SetProactiveProvider(func(ctx context.Context) (string, func(ProactiveOutcome)) {
		return "section", func(o ProactiveOutcome) { v := o; settled = &v }
	})

	hs.executeHeartbeat()

	if settled == nil || *settled != ProactiveUnknown {
		t.Fatalf("settled = %v, want %v", settled, ProactiveUnknown)
	}
	select {
	case msg := <-msgBus.OutboundChan():
		if msg.Context.Channel != "telegram" || msg.Context.ChatID != "42" || msg.Context.ChatType != "direct" {
			t.Fatalf("outbound context = %+v", msg.Context)
		}
		if msg.Content != "fallback reply" {
			t.Fatalf("outbound content = %q, want %q", msg.Content, "fallback reply")
		}
	case <-time.After(time.Second):
		t.Fatal("heartbeat fallback response was not published")
	}
}

func TestExecuteHeartbeatResponseSenderOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name string
		send ProactiveOutcome
		want ProactiveOutcome
	}{
		{"sent", ProactiveSent, ProactiveSent},
		{"unknown", ProactiveUnknown, ProactiveUnknown},
		{"failed", ProactiveFailed, ProactiveFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			hs := NewHeartbeatService(tmpDir, 30, true)
			hs.stopChan = make(chan struct{})
			msgBus := bus.NewMessageBus()
			hs.SetBus(msgBus)
			if err := hs.state.SetLastChannel("telegram:42"); err != nil {
				t.Fatal(err)
			}
			if err := hs.state.SetLastChatType("direct"); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(tmpDir, "HEARTBEAT.md"), []byte("Test task"), 0o644); err != nil {
				t.Fatal(err)
			}
			calls := 0
			hs.SetResponseSender(func(ctx context.Context, dest Destination, content string) ProactiveOutcome {
				calls++
				return tc.send
			})
			hs.SetMetaHandler(func(prompt string, dest Destination) *tools.ToolResult {
				return &tools.ToolResult{ForUser: "normal reply"}
			})
			var settled *ProactiveOutcome
			hs.SetProactiveProvider(func(ctx context.Context) (string, func(ProactiveOutcome)) {
				return "section", func(o ProactiveOutcome) { v := o; settled = &v }
			})
			hs.executeHeartbeat()
			if calls != 1 {
				t.Fatalf("response sender calls = %d, want 1", calls)
			}
			if settled == nil || *settled != tc.want {
				t.Fatalf("settled = %v, want %v", settled, tc.want)
			}
			select {
			case msg := <-msgBus.OutboundChan():
				t.Fatalf("synchronous sender also published via bus: %+v", msg)
			case <-time.After(20 * time.Millisecond):
			}
		})
	}
}

func TestExecuteHeartbeatSilentDoesNotSend(t *testing.T) {
	tmpDir := t.TempDir()
	hs := NewHeartbeatService(tmpDir, 30, true)
	hs.stopChan = make(chan struct{})
	if err := hs.state.SetLastChannel("telegram:42"); err != nil {
		t.Fatal(err)
	}
	if err := hs.state.SetLastChatType("direct"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "HEARTBEAT.md"), []byte("Test task"), 0o644); err != nil {
		t.Fatal(err)
	}
	called := false
	hs.SetResponseSender(func(ctx context.Context, dest Destination, content string) ProactiveOutcome {
		called = true
		return ProactiveSent
	})
	hs.SetMetaHandler(func(prompt string, dest Destination) *tools.ToolResult {
		return &tools.ToolResult{Silent: true}
	})
	var settled *ProactiveOutcome
	hs.SetProactiveProvider(func(ctx context.Context) (string, func(ProactiveOutcome)) {
		return "section", func(o ProactiveOutcome) { v := o; settled = &v }
	})
	hs.executeHeartbeat()
	if called {
		t.Fatal("silent heartbeat must not call the response sender")
	}
	if settled == nil || *settled != ProactiveSilent {
		t.Fatalf("settled = %v, want silent", settled)
	}
}

func TestExecuteHeartbeatSkipsDuringQuietHours(t *testing.T) {
	tmpDir := t.TempDir()
	hs := NewHeartbeatService(tmpDir, 30, true)
	hs.stopChan = make(chan struct{})
	hs.SetQuietHours(&config.QuietHoursConfig{
		Enabled:  true,
		Start:    "23:00",
		End:      "07:00",
		Timezone: "UTC",
	})
	hs.nowFunc = func() time.Time {
		return time.Date(2026, 6, 15, 2, 30, 0, 0, time.UTC)
	}
	if err := hs.state.SetLastChannel("telegram:42"); err != nil {
		t.Fatal(err)
	}
	if err := hs.state.SetLastChatType("direct"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "HEARTBEAT.md"), []byte("Test task"), 0o644); err != nil {
		t.Fatal(err)
	}
	called := false
	hs.SetMetaHandler(func(prompt string, dest Destination) *tools.ToolResult {
		called = true
		return &tools.ToolResult{ForUser: "should not send"}
	})
	hs.executeHeartbeat()
	if called {
		t.Fatal("heartbeat must not run during quiet hours")
	}
}

func TestExecuteHeartbeatMultiTargetFiltersGroupsAndRunsOne(t *testing.T) {
	tmpDir := t.TempDir()
	hs := NewHeartbeatService(tmpDir, 30, true)
	hs.stopChan = make(chan struct{})
	if err := hs.state.SetLastChannel("telegram:100"); err != nil {
		t.Fatal(err)
	}
	if err := hs.state.SetLastChatType("direct"); err != nil {
		t.Fatal(err)
	}

	hs.SetProactiveTargetProvider(func(ctx context.Context) []Destination {
		return []Destination{
			{Channel: "telegram", ChatID: "100", ChatType: "direct"},    // duplicate of last
			{Channel: "telegram", ChatID: "group-1", ChatType: "group"}, // must be filtered
			{Channel: "discord", ChatID: "200", ChatType: "direct"},     // first with content
			{Channel: "slack", ChatID: "300", ChatType: "private"},      // must not run same tick
		}
	})

	var evaluated []string
	var settled *ProactiveOutcome
	hs.SetProactiveDestProvider(func(ctx context.Context, dest Destination) (string, func(ProactiveOutcome)) {
		evaluated = append(evaluated, dest.Channel+":"+dest.ChatID)
		if dest.Channel == "discord" && dest.ChatID == "200" {
			return "discord proactive section", func(o ProactiveOutcome) { v := o; settled = &v }
		}
		if dest.Channel == "slack" && dest.ChatID == "300" {
			return "slack proactive section", nil
		}
		return "", nil
	})

	var gotDest Destination
	handlerCalls := 0
	hs.SetMetaHandler(func(prompt string, dest Destination) *tools.ToolResult {
		handlerCalls++
		gotDest = dest
		return &tools.ToolResult{ForUser: "hello discord"}
	})
	hs.SetResponseSender(func(ctx context.Context, dest Destination, content string) ProactiveOutcome {
		if dest.Channel != "discord" || dest.ChatID != "200" {
			t.Errorf("unexpected response dest: %+v", dest)
		}
		return ProactiveSent
	})

	hs.executeHeartbeat()

	if handlerCalls != 1 {
		t.Fatalf("handlerCalls = %d, want 1", handlerCalls)
	}
	if gotDest.Channel != "discord" || gotDest.ChatID != "200" {
		t.Fatalf("gotDest = %+v, want discord:200", gotDest)
	}
	if len(evaluated) != 2 || evaluated[0] != "telegram:100" || evaluated[1] != "discord:200" {
		t.Fatalf("evaluated = %v, want [telegram:100 discord:200]", evaluated)
	}
	if settled == nil || *settled != ProactiveSent {
		t.Fatalf("settled = %v, want sent", settled)
	}
}
