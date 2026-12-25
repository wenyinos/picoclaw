package qq

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tencent-connect/botgo/dto"
	"github.com/tencent-connect/botgo/openapi/options"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

type scriptedGroupAPI struct {
	fakeQQAPI
	errs []error
	msgs []dto.APIMessage
}

func (f *scriptedGroupAPI) PostGroupMessage(
	_ context.Context,
	_ string,
	msg dto.APIMessage,
	_ ...options.Option,
) (*dto.Message, error) {
	f.msgs = append(f.msgs, msg)
	if len(f.errs) > 0 {
		err := f.errs[0]
		f.errs = f.errs[1:]
		if err != nil {
			return nil, err
		}
	}
	return &dto.Message{ID: "sent"}, nil
}

func sentTextMessage(t *testing.T, api dto.APIMessage) *dto.MessageToCreate {
	t.Helper()
	msg, ok := api.(*dto.MessageToCreate)
	if !ok {
		t.Fatalf("message type = %T, want *dto.MessageToCreate", api)
	}
	return msg
}

func TestQQMarkdownRejectionFallsBackToPlainText(t *testing.T) {
	ch, _ := newTestQQChannel(t, &config.QQSettings{SendMarkdown: true})
	api := &scriptedGroupAPI{errs: []error{errors.New("markdown not allowed")}}
	ch.api = api
	ch.SetRunning(true)
	ch.setChatKind("group-1", "group")

	if _, err := ch.Send(context.Background(), bus.OutboundMessage{
		ChatID:  "group-1",
		Content: "**hello**",
	}); err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	if len(api.msgs) != 2 {
		t.Fatalf("sent %d messages, want markdown + plain fallback", len(api.msgs))
	}
	first := sentTextMessage(t, api.msgs[0])
	second := sentTextMessage(t, api.msgs[1])
	if first.MsgType != dto.MarkdownMsg {
		t.Fatalf("first MsgType = %v, want markdown", first.MsgType)
	}
	if second.MsgType != dto.TextMsg {
		t.Fatalf("second MsgType = %v, want text", second.MsgType)
	}
	if second.Content != "**hello**" {
		t.Fatalf("fallback content = %q", second.Content)
	}
}

func TestQQMarkdownFallbackSplitsLongText(t *testing.T) {
	ch, _ := newTestQQChannel(t, &config.QQSettings{SendMarkdown: true, MaxMessageLength: 4})
	api := &scriptedGroupAPI{errs: []error{errors.New("rejected")}}
	ch.api = api
	ch.SetRunning(true)
	ch.setChatKind("group-1", "group")

	if _, err := ch.Send(context.Background(), bus.OutboundMessage{
		ChatID:  "group-1",
		Content: "abcdefghij",
	}); err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	// One markdown attempt plus three 4-rune plain chunks.
	if len(api.msgs) != 4 {
		t.Fatalf("sent %d messages, want 4", len(api.msgs))
	}
	for i, raw := range api.msgs[1:] {
		msg := sentTextMessage(t, raw)
		if msg.MsgType != dto.TextMsg {
			t.Fatalf("fallback[%d] MsgType = %v", i, msg.MsgType)
		}
	}
}

func TestQQToolProgressThrottle(t *testing.T) {
	prev := qqToolProgressEnabled
	qqToolProgressEnabled = true
	t.Cleanup(func() { qqToolProgressEnabled = prev })

	ch, _ := newTestQQChannel(t, &config.QQSettings{})
	api := &scriptedGroupAPI{}
	ch.api = api
	ch.SetRunning(true)
	ch.setChatKind("group-1", "group")

	feedback := func() bus.OutboundMessage {
		return bus.OutboundMessage{
			ChatID:  "group-1",
			Content: "🔧 `read_file`\n{\"path\":\"a\"}",
			Context: bus.InboundContext{Raw: map[string]string{"message_kind": "tool_feedback"}},
		}
	}

	if _, err := ch.Send(context.Background(), feedback()); err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if _, err := ch.Send(context.Background(), feedback()); err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if len(api.msgs) != 1 {
		t.Fatalf("sent %d progress messages, want 1 within throttle window", len(api.msgs))
	}
	if got := sentTextMessage(t, api.msgs[0]).Content; !strings.HasPrefix(got, "🔧") || strings.Contains(got, "\n") {
		t.Fatalf("progress content = %q, want single 🔧 line", got)
	}

	ch.toolProgressMu.Lock()
	ch.toolProgressAt["group-1"] = time.Now().Add(-2 * qqToolProgressInterval)
	ch.toolProgressMu.Unlock()

	if _, err := ch.Send(context.Background(), feedback()); err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if len(api.msgs) != 2 {
		t.Fatalf("sent %d progress messages, want 2 after window", len(api.msgs))
	}
}

func TestQQToolProgressDisabledByDefault(t *testing.T) {
	prev := qqToolProgressEnabled
	qqToolProgressEnabled = false
	t.Cleanup(func() { qqToolProgressEnabled = prev })

	ch, _ := newTestQQChannel(t, &config.QQSettings{})
	api := &scriptedGroupAPI{}
	ch.api = api
	ch.SetRunning(true)
	ch.setChatKind("group-1", "group")

	if _, err := ch.Send(context.Background(), bus.OutboundMessage{
		ChatID:  "group-1",
		Content: "🔧 tool",
		Context: bus.InboundContext{Raw: map[string]string{"message_kind": "tool_feedback"}},
	}); err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if len(api.msgs) != 0 {
		t.Fatalf("sent %d messages, want none when progress is disabled", len(api.msgs))
	}
}

func TestQQCapabilities(t *testing.T) {
	ch, _ := newTestQQChannel(t, &config.QQSettings{})
	got := channels.DetectCapabilities(ch)
	for _, want := range []channels.Capability{
		channels.CapabilityMedia,
		channels.CapabilityFile,
		channels.CapabilityImage,
		channels.CapabilityVoice,
		channels.CapabilityGroupHistory,
		channels.CapabilityTyping,
		channels.CapabilityApprovalButtons,
	} {
		if !got[want] {
			t.Fatalf("capability %q missing from %v", want, got)
		}
	}
}
