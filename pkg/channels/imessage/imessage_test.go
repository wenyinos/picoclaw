package imessage

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func newTestChannel(t *testing.T, settings *config.IMessageSettings) (*IMessageChannel, *bus.MessageBus) {
	t.Helper()
	if settings == nil {
		settings = &config.IMessageSettings{}
	}
	messageBus := bus.NewMessageBus()
	ch, err := newIMessageChannel(nil, settings, messageBus, t.TempDir())
	if err != nil {
		t.Fatalf("newIMessageChannel() error = %v", err)
	}
	return ch, messageBus
}

func TestFactoryRegistered(t *testing.T) {
	found := false
	for _, name := range channels.GetRegisteredFactoryNames() {
		if name == config.ChannelIMessage {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("factory %q is not registered", config.ChannelIMessage)
	}
}

func TestUnavailableOnNonDarwin(t *testing.T) {
	ch, _ := newTestChannel(t, &config.IMessageSettings{})
	ch.probe = platformProbe{
		GOOS: "linux",
		LookPath: func(string) (string, error) {
			return "", os.ErrNotExist
		},
	}

	ctx := context.Background()
	if err := ch.Start(ctx); err != nil {
		t.Fatalf("Start() error = %v, want nil", err)
	}
	if ch.IsRunning() {
		t.Fatal("IsRunning() = true, want false for unavailable channel")
	}

	if _, err := ch.Send(ctx, bus.OutboundMessage{ChatID: "alice@example.com", Content: "hello"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Send() error = %v, want ErrUnavailable", err)
	} else if err.Error() != ErrUnavailable.Error() {
		t.Fatalf("Send() error = %q, want %q", err.Error(), ErrUnavailable.Error())
	}

	// Start/Stop stay idempotent for an unavailable channel.
	if err := ch.Start(ctx); err != nil {
		t.Fatalf("second Start() error = %v", err)
	}
	if err := ch.Stop(ctx); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if err := ch.Stop(ctx); err != nil {
		t.Fatalf("second Stop() error = %v", err)
	}
}

func TestCapabilitiesIncludeMediaAndFile(t *testing.T) {
	ch, _ := newTestChannel(t, nil)
	caps := ch.Capabilities()
	if !caps[channels.CapabilityMedia] {
		t.Error("CapabilityMedia = false, want true")
	}
	if !caps[channels.CapabilityFile] {
		t.Error("CapabilityFile = false, want true")
	}
	if !caps[channels.CapabilityImage] {
		t.Error("CapabilityImage = false, want true")
	}
}

func TestEscapeAppleScriptString(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{`plain`, `plain`},
		{`say "hi"`, `say \"hi\"`},
		{`C:\tmp`, `C:\\tmp`},
		{`a\b"c`, `a\\b\"c`},
	}
	for _, tt := range tests {
		if got := escapeAppleScriptString(tt.in); got != tt.want {
			t.Errorf("escapeAppleScriptString(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestBuildAppleScriptEscapesFields(t *testing.T) {
	got := buildAppleScript(`a"b`, `say "hi" and C:\x`, `iMessage`)
	want := `tell application "Messages" to send "say \"hi\" and C:\\x" to buddy "a\"b" of service "iMessage"`
	if got != want {
		t.Fatalf("buildAppleScript() = %q, want %q", got, want)
	}
}

func TestAppleScriptSendUsesInjectedCommandAndSplitsLongText(t *testing.T) {
	ch, _ := newTestChannel(t, &config.IMessageSettings{
		Service:      "iMessage",
		DatabasePath: filepath.Join(t.TempDir(), "missing.db"), // keep Start off the real chat.db
	})
	ch.probe = platformProbe{
		GOOS: "darwin",
		LookPath: func(string) (string, error) {
			return "/usr/bin/osascript", nil
		},
	}

	var calls [][]string
	ch.execCmd = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		calls = append(calls, append([]string{name}, args...))
		return exec.CommandContext(ctx, "true")
	}

	ctx := context.Background()
	if err := ch.Start(ctx); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if !ch.IsRunning() {
		t.Fatal("IsRunning() = false, want true on simulated darwin with osascript")
	}

	longText := strings.Repeat("x", maxMessageRunes+200)
	if _, err := ch.Send(ctx, bus.OutboundMessage{ChatID: `+1555"0`, Content: longText}); err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if len(calls) < 2 {
		t.Fatalf("osascript calls = %d, want at least 2 segments", len(calls))
	}
	first := calls[0]
	if len(first) != 3 || first[0] != "osascript" || first[1] != "-e" {
		t.Fatalf("first command = %#v, want [osascript -e <script>]", first)
	}
	if !strings.Contains(first[2], `to buddy "+1555\"0" of service "iMessage"`) {
		t.Fatalf("script did not escape the recipient: %s", first[2])
	}

	if err := ch.Stop(ctx); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
}

func TestStopBeforeStartIsNoop(t *testing.T) {
	ch, _ := newTestChannel(t, nil)
	if err := ch.Stop(context.Background()); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
}

func TestSplitCommandLine(t *testing.T) {
	tests := []struct {
		input string
		want  []string
	}{
		{`bridge --flag`, []string{"bridge", "--flag"}},
		{`'/path with space/bridge' --flag`, []string{"/path with space/bridge", "--flag"}},
		{`"quoted arg" plain`, []string{"quoted arg", "plain"}},
		{`escaped\ space`, []string{"escaped space"}},
	}
	for _, tt := range tests {
		got, err := splitCommandLine(tt.input)
		if err != nil {
			t.Fatalf("splitCommandLine(%q) error = %v", tt.input, err)
		}
		if len(got) != len(tt.want) {
			t.Fatalf("splitCommandLine(%q) = %#v, want %#v", tt.input, got, tt.want)
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Fatalf("splitCommandLine(%q) = %#v, want %#v", tt.input, got, tt.want)
			}
		}
	}

	if _, err := splitCommandLine(`"unterminated`); err == nil {
		t.Fatal("splitCommandLine() error = nil, want unterminated quote error")
	}
}

func TestAppleTimestamp(t *testing.T) {
	if got := appleTimestamp(0); !got.IsZero() {
		t.Errorf("appleTimestamp(0) = %v, want zero", got)
	}
	got := appleTimestamp(int64(time.Second))
	want := time.Date(2001, 1, 1, 0, 0, 1, 0, time.UTC)
	if !got.Equal(want) {
		t.Errorf("appleTimestamp(1e9) = %v, want %v", got, want)
	}
}
