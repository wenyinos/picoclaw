package anthropicprovider

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"

	"github.com/sipeed/picoclaw/pkg/providers/protocoltypes"
)

func newAnthropicStreamingTestProvider(t *testing.T, events string) *Provider {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		_, _ = w.Write([]byte(events))
		if flusher != nil {
			flusher.Flush()
		}
	}))
	t.Cleanup(server.Close)
	return NewProviderWithTokenSourceAndBaseURL("stale-token", func() (string, error) {
		return "refreshed-token", nil
	}, server.URL)
}

func TestAnthropicStream_TruncatedTextWithoutMessageStop(t *testing.T) {
	events := strings.Join([]string{
		"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-sonnet-4-6\",\"stop_reason\":null,\"usage\":{\"input_tokens\":1,\"output_tokens\":0}}}\n\n",
		"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n",
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"partial\"}}\n\n",
	}, "")

	p := newAnthropicStreamingTestProvider(t, events)
	resp, err := p.Chat(t.Context(), []Message{{Role: "user", Content: "hi"}}, nil, "claude-sonnet-4.6", map[string]any{"max_tokens": 100})
	var truncErr *protocoltypes.StreamTruncatedError
	if !errors.As(err, &truncErr) {
		t.Fatalf("error = %v, want StreamTruncatedError", err)
	}
	if resp == nil || !resp.Partial || resp.Content != "partial" {
		t.Fatalf("resp = %#v, want partial content retained", resp)
	}
	if resp.FinishReason == "stop" {
		t.Fatal("FinishReason = stop, want non-stop for truncated stream")
	}
}

func TestAnthropicStream_TruncatedToolCallWithoutMessageStop(t *testing.T) {
	events := strings.Join([]string{
		"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_2\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-sonnet-4-6\",\"stop_reason\":null,\"usage\":{\"input_tokens\":1,\"output_tokens\":0}}}\n\n",
		"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"tool_use\",\"id\":\"toolu_1\",\"name\":\"search\",\"input\":{}}}\n\n",
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\\\"q\\\":\\\"hi\\\"}\"}}\n\n",
		"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n",
	}, "")

	p := newAnthropicStreamingTestProvider(t, events)
	resp, err := p.Chat(t.Context(), []Message{{Role: "user", Content: "hi"}}, nil, "claude-sonnet-4.6", map[string]any{"max_tokens": 100})
	var truncErr *protocoltypes.StreamTruncatedError
	if !errors.As(err, &truncErr) {
		t.Fatalf("error = %v, want StreamTruncatedError", err)
	}
	if resp == nil || !resp.Partial {
		t.Fatalf("resp = %#v, want partial response", resp)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "search" {
		t.Fatalf("ToolCalls = %#v, want one search call", resp.ToolCalls)
	}
}

func TestAnthropicStream_MessageDeltaOnlyWithoutMessageStopIsTruncated(t *testing.T) {
	events := strings.Join([]string{
		"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_3\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-sonnet-4-6\",\"stop_reason\":null,\"usage\":{\"input_tokens\":1,\"output_tokens\":0}}}\n\n",
		"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n",
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"ok\"}}\n\n",
		"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n",
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":1}}\n\n",
	}, "")

	p := newAnthropicStreamingTestProvider(t, events)
	resp, err := p.Chat(t.Context(), []Message{{Role: "user", Content: "hi"}}, nil, "claude-sonnet-4.6", map[string]any{"max_tokens": 100})
	var truncErr *protocoltypes.StreamTruncatedError
	if !errors.As(err, &truncErr) {
		t.Fatalf("error = %v, want StreamTruncatedError without message_stop", err)
	}
	if resp == nil || resp.Content != "ok" || !resp.Partial || resp.FinishReason == "stop" {
		t.Fatalf("resp = %#v, want partial content ok without stop", resp)
	}
}

func TestAnthropicStream_NormalMessageStopIsComplete(t *testing.T) {
	events := strings.Join([]string{
		"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_4\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-sonnet-4-6\",\"stop_reason\":null,\"usage\":{\"input_tokens\":1,\"output_tokens\":0}}}\n\n",
		"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n",
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"ok\"}}\n\n",
		"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n",
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":1}}\n\n",
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
	}, "")

	p := newAnthropicStreamingTestProvider(t, events)
	resp, err := p.Chat(t.Context(), []Message{{Role: "user", Content: "hi"}}, nil, "claude-sonnet-4.6", map[string]any{"max_tokens": 100})
	if err != nil {
		t.Fatalf("Chat() error = %v", err)
	}
	if resp.Partial || resp.Content != "ok" || resp.FinishReason != "stop" {
		t.Fatalf("resp = %#v, want complete stop/ok", resp)
	}
}

func TestAnthropicStream_ScannerErrorReturnsPartial(t *testing.T) {
	events := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_5\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-sonnet-4-6\",\"stop_reason\":null,\"usage\":{\"input_tokens\":1,\"output_tokens\":0}}}\n\n" +
		"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"partial\"}}\n\n" +
		"event: content_block_delta\ndata: {invalid-json\n\n"

	p := newAnthropicStreamingTestProvider(t, events)
	resp, err := p.Chat(t.Context(), []Message{{Role: "user", Content: "hi"}}, nil, "claude-sonnet-4.6", map[string]any{"max_tokens": 100})
	if err == nil {
		t.Fatal("expected stream decode error")
	}
	if resp == nil || !resp.Partial || resp.Content != "partial" {
		t.Fatalf("resp = %#v, want partial content retained", resp)
	}
}

func TestParseResponse_EmptyStopReasonIsRejected(t *testing.T) {
	resp, err := parseResponseWithError(&anthropic.Message{})
	if err == nil {
		t.Fatal("expected error for empty stop reason")
	}
	var truncErr *protocoltypes.StreamTruncatedError
	if !errors.As(err, &truncErr) {
		t.Fatalf("error = %v, want StreamTruncatedError", err)
	}
	if resp == nil || !resp.Partial || resp.FinishReason == "stop" {
		t.Fatalf("resp = %#v, want partial response not marked stop", resp)
	}
}
