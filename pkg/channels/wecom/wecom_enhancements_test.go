package wecom

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
)

func TestWeComMenuCommandRespondsWithTextAndSkipsTurn(t *testing.T) {
	t.Parallel()

	messageBus := bus.NewMessageBus()
	ch := newTestWeComChannel(t, messageBus)

	var commands []wecomCommand
	ch.commandSend = func(cmd wecomCommand, _ time.Duration) (wecomEnvelope, error) {
		commands = append(commands, cmd)
		return wecomTestAck(nil), nil
	}

	msg := wecomIncomingMessage{
		MsgID:    "menu-1",
		ChatID:   "chat-1",
		ChatType: "direct",
		MsgType:  "text",
		Text: &struct {
			Content string `json:"content"`
		}{Content: "/menu"},
	}
	msg.From.UserID = "user-1"

	if err := ch.dispatchIncoming("req-menu", msg); err != nil {
		t.Fatalf("dispatchIncoming() error = %v", err)
	}

	select {
	case inbound := <-messageBus.InboundChan():
		t.Fatalf("menu command must not be dispatched to the agent: %+v", inbound)
	default:
	}
	if _, ok := ch.getTurn("chat-1"); ok {
		t.Fatal("menu command must not create a stream turn")
	}
	if len(commands) != 1 {
		t.Fatalf("commands = %d, want 1", len(commands))
	}
	body, ok := commands[0].Body.(wecomRespondMsgBody)
	if !ok || body.Stream == nil {
		t.Fatalf("body = %#v, want stream response", commands[0].Body)
	}
	if !body.Stream.Finish {
		t.Fatal("menu response should finish the stream")
	}
	if !strings.Contains(body.Stream.Content, "/new") || !strings.Contains(body.Stream.Content, "/menu") {
		t.Fatalf("menu content = %q", body.Stream.Content)
	}
}

func TestWeComMenuAlias(t *testing.T) {
	t.Parallel()

	messageBus := bus.NewMessageBus()
	ch := newTestWeComChannel(t, messageBus)
	var commands []wecomCommand
	ch.commandSend = func(cmd wecomCommand, _ time.Duration) (wecomEnvelope, error) {
		commands = append(commands, cmd)
		return wecomTestAck(nil), nil
	}

	msg := wecomIncomingMessage{
		MsgID:    "menu-2",
		ChatID:   "chat-1",
		ChatType: "direct",
		MsgType:  "text",
		Text: &struct {
			Content string `json:"content"`
		}{Content: "/m"},
	}
	msg.From.UserID = "user-1"

	if err := ch.dispatchIncoming("req-m", msg); err != nil {
		t.Fatalf("dispatchIncoming() error = %v", err)
	}
	if len(commands) != 1 {
		t.Fatalf("commands = %d, want 1", len(commands))
	}
}

func TestWeComStreamRotatesBeforePlatformTimeout(t *testing.T) {
	t.Parallel()

	ch := newTestWeComChannel(t, bus.NewMessageBus())
	ch.config.Streaming.Enabled = true
	ch.SetRunning(true)

	oldStreamID := "stream-old"
	ch.queueTurn("chat-1", wecomTurn{
		ReqID:     "req-1",
		ChatID:    "chat-1",
		ChatType:  1,
		StreamID:  oldStreamID,
		CreatedAt: time.Now().Add(-wecomStreamRotateInterval - time.Minute),
	})

	var commands []wecomCommand
	ch.commandSend = func(cmd wecomCommand, _ time.Duration) (wecomEnvelope, error) {
		commands = append(commands, cmd)
		return wecomTestAck(nil), nil
	}

	streamer, err := ch.BeginStream(context.Background(), "chat-1")
	if err != nil {
		t.Fatalf("BeginStream() error = %v", err)
	}
	if err := streamer.Update(context.Background(), "still working"); err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	if len(commands) != 2 {
		t.Fatalf("commands = %d, want rotate + update", len(commands))
	}
	first := commands[0].Body.(wecomRespondMsgBody)
	if first.Stream == nil || !first.Stream.Finish || first.Stream.ID != oldStreamID {
		t.Fatalf("first command = %#v, want finish of old stream", first)
	}
	second := commands[1].Body.(wecomRespondMsgBody)
	if second.Stream == nil || second.Stream.Finish || second.Stream.ID == oldStreamID {
		t.Fatalf("second command = %#v, want new stream", second)
	}
	if second.Stream.ID == "" || second.Stream.Content != "still working" {
		t.Fatalf("second stream = %#v", second.Stream)
	}

	turn, ok := ch.getTurn("chat-1")
	if !ok || turn.StreamID != second.Stream.ID {
		t.Fatalf("turn = %#v, want rotated stream id %q", turn, second.Stream.ID)
	}
}

func TestWeComReasoningIsThrottledAndDoesNotReplaceAnswer(t *testing.T) {
	t.Parallel()

	ch := newTestWeComChannel(t, bus.NewMessageBus())
	ch.config.Streaming.Enabled = true
	ch.SetRunning(true)
	ch.queueTurn("chat-1", wecomTurn{
		ReqID:     "req-1",
		ChatID:    "chat-1",
		ChatType:  1,
		StreamID:  "stream-1",
		CreatedAt: time.Now(),
	})

	var commands []wecomCommand
	ch.commandSend = func(cmd wecomCommand, _ time.Duration) (wecomEnvelope, error) {
		commands = append(commands, cmd)
		return wecomTestAck(nil), nil
	}

	streamer, err := ch.BeginStream(context.Background(), "chat-1")
	if err != nil {
		t.Fatalf("BeginStream() error = %v", err)
	}
	reasoning, ok := streamer.(bus.ReasoningStreamer)
	if !ok {
		t.Fatal("wecom streamer must implement bus.ReasoningStreamer")
	}
	if err := reasoning.UpdateReasoning(context.Background(), "🔧 `read_file`"); err != nil {
		t.Fatalf("UpdateReasoning() error = %v", err)
	}
	// Second update within the throttle window must be dropped.
	if err := reasoning.UpdateReasoning(context.Background(), "🔧 `write_file`"); err != nil {
		t.Fatalf("UpdateReasoning() error = %v", err)
	}
	if len(commands) != 1 {
		t.Fatalf("commands = %d, want 1 throttled progress frame", len(commands))
	}

	if err := streamer.Update(context.Background(), "final answer"); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if err := reasoning.UpdateReasoning(context.Background(), "latereasoning"); err != nil {
		t.Fatalf("UpdateReasoning() error = %v", err)
	}
	if len(commands) != 2 {
		t.Fatalf("commands = %d, reasoning must not overwrite a started answer", len(commands))
	}
	if err := streamer.Finalize(context.Background(), "final answer"); err != nil {
		t.Fatalf("Finalize() error = %v", err)
	}
}

func TestWeComCapabilities(t *testing.T) {
	t.Parallel()

	ch := newTestWeComChannel(t, bus.NewMessageBus())
	got := channels.DetectCapabilities(ch)
	for _, want := range []channels.Capability{
		channels.CapabilityStreaming,
		channels.CapabilityMedia,
		channels.CapabilityFile,
		channels.CapabilityImage,
		channels.CapabilityVoice,
		channels.CapabilityCommands,
	} {
		if !got[want] {
			t.Fatalf("capability %q missing from %v", want, got)
		}
	}
}
