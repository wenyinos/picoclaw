package httpapi

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/providers/protocoltypes"
)

func TestGeminiStream_TruncatedWithoutCompletion(t *testing.T) {
	chunk := `{"candidates":[{"content":{"parts":[{"text":"partial"}]}}]}`
	stream := "data: " + chunk + "\n\n"

	resp, err := parseGeminiStreamResponse(t.Context(), strings.NewReader(stream), nil)
	var truncErr *protocoltypes.StreamTruncatedError
	if !errors.As(err, &truncErr) {
		t.Fatalf("error = %v, want StreamTruncatedError", err)
	}
	if resp == nil || !resp.Partial || resp.Content != "partial" {
		t.Fatalf("resp = %#v, want partial content retained", resp)
	}
	if resp.FinishReason == "stop" {
		t.Fatal("FinishReason = stop, want empty/non-stop for truncated stream")
	}
}

func TestGeminiStream_TruncatedToolCallNotReturned(t *testing.T) {
	chunk := `{"candidates":[{"content":{"parts":[{"functionCall":{"name":"search","args":{"q":"hi"}}}]}}]}`
	stream := "data: " + chunk + "\n\n"

	resp, err := parseGeminiStreamResponse(t.Context(), strings.NewReader(stream), nil)
	var truncErr *protocoltypes.StreamTruncatedError
	if !errors.As(err, &truncErr) {
		t.Fatalf("error = %v, want StreamTruncatedError", err)
	}
	if resp == nil || !resp.Partial {
		t.Fatalf("resp = %#v, want partial response", resp)
	}
	if len(resp.ToolCalls) != 0 {
		t.Fatalf("ToolCalls = %#v, want none before explicit completion", resp.ToolCalls)
	}
}

func TestGeminiStream_FinishReasonOnlyIsComplete(t *testing.T) {
	chunk := `{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}]}`
	stream := "data: " + chunk + "\n\n"

	resp, err := parseGeminiStreamResponse(t.Context(), strings.NewReader(stream), nil)
	if err != nil {
		t.Fatalf("parseGeminiStreamResponse() error = %v", err)
	}
	if resp.Partial || resp.Content != "ok" || resp.FinishReason != "stop" {
		t.Fatalf("resp = %#v, want complete stop/ok", resp)
	}
}

func TestGeminiStream_NormalDoneIsComplete(t *testing.T) {
	chunk := `{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`
	stream := "data: " + chunk + "\n\ndata: [DONE]\n\n"

	resp, err := parseGeminiStreamResponse(t.Context(), strings.NewReader(stream), nil)
	if err != nil {
		t.Fatalf("parseGeminiStreamResponse() error = %v", err)
	}
	if resp.Partial || resp.Content != "ok" || resp.FinishReason != "stop" {
		t.Fatalf("resp = %#v, want complete stop/ok", resp)
	}
}

func TestGeminiStream_ScannerErrorRetainsPartial(t *testing.T) {
	stream := "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"partial\"}]}}]}\n\n"
	reader := io.MultiReader(strings.NewReader(stream), errorReader{err: io.ErrUnexpectedEOF})

	resp, err := parseGeminiStreamResponse(t.Context(), reader, nil)
	if err == nil || !strings.Contains(err.Error(), "streaming read error") {
		t.Fatalf("error = %v, want streaming read error", err)
	}
	if resp == nil || !resp.Partial || resp.Content != "partial" {
		t.Fatalf("resp = %#v, want partial content retained", resp)
	}
}

func TestNormalizeGeminiFinishReason_EmptyStaysEmpty(t *testing.T) {
	if got := normalizeGeminiFinishReason("", 0); got != "" {
		t.Fatalf("normalizeGeminiFinishReason(\"\", 0) = %q, want empty", got)
	}
	if got := normalizeGeminiFinishReason("", 1); got != "tool_calls" {
		t.Fatalf("normalizeGeminiFinishReason(\"\", 1) = %q, want tool_calls", got)
	}
}

type errorReader struct{ err error }

func (r errorReader) Read([]byte) (int, error) { return 0, r.err }
