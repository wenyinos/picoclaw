// PicoClaw - Ultra-lightweight personal AI agent
// License: MIT
//
// Copyright (c) 2026 PicoClaw contributors

package anthropicmessages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/providers/protocoltypes"
)

func TestBuildRequestBodyWithConfig_SystemPartsAndDisablePromptCache(t *testing.T) {
	messages := []Message{
		{
			Role: "system",
			SystemParts: []protocoltypes.ContentBlock{
				{
					Type:         "text",
					Text:         "Static prefix",
					CacheControl: &protocoltypes.CacheControl{Type: "ephemeral"},
				},
				{
					Type: "text",
					Text: "Dynamic suffix",
				},
			},
		},
		{Role: "user", Content: "hi"},
	}
	opts := map[string]any{"max_tokens": 1024}

	// Prompt cache enabled: serialized as []map[string]any with cache_control.
	got, err := buildRequestBodyWithConfig(messages, nil, "claude-sonnet-4-6", opts, nil, false)
	if err != nil {
		t.Fatalf("buildRequestBodyWithConfig() error = %v", err)
	}
	blocks, ok := got["system"].([]map[string]any)
	if !ok {
		t.Fatalf("system = %T, want []map[string]any", got["system"])
	}
	if len(blocks) != 2 {
		t.Fatalf("len(system) = %d, want 2", len(blocks))
	}
	cc, ok := blocks[0]["cache_control"].(map[string]any)
	if !ok || cc["type"] != "ephemeral" {
		t.Fatalf("blocks[0].cache_control = %#v, want {type: ephemeral}", blocks[0]["cache_control"])
	}
	if _, hasCC := blocks[1]["cache_control"]; hasCC {
		t.Fatalf("blocks[1] should not have cache_control: %#v", blocks[1])
	}

	// Prompt cache disabled: merged into plain string without cache_control.
	gotDisabled, err := buildRequestBodyWithConfig(messages, nil, "claude-sonnet-4-6", opts, nil, true)
	if err != nil {
		t.Fatalf("buildRequestBodyWithConfig(disablePromptCache=true) error = %v", err)
	}
	sysStr, ok := gotDisabled["system"].(string)
	if !ok {
		t.Fatalf("system = %T, want string when cache disabled", gotDisabled["system"])
	}
	if sysStr != "Static prefix\n\nDynamic suffix" {
		t.Fatalf("system = %q, want %q", sysStr, "Static prefix\n\nDynamic suffix")
	}
}

func TestBuildRequestBodyWithConfig_UserMediaBase64AndURL(t *testing.T) {
	messages := []Message{
		{
			Role:    "user",
			Content: "describe these images",
			Media: []string{
				"data:image/png;base64,iVBORw0KGgo=",
				"https://example.com/cat.jpg",
			},
		},
	}
	got, err := buildRequestBodyWithConfig(
		messages,
		nil,
		"claude-sonnet-4-6",
		map[string]any{"max_tokens": 512},
		nil,
		false,
	)
	if err != nil {
		t.Fatalf("buildRequestBodyWithConfig() error = %v", err)
	}
	apiMessages, ok := got["messages"].([]any)
	if !ok || len(apiMessages) != 1 {
		t.Fatalf("messages = %#v, want 1 message", got["messages"])
	}
	msg := apiMessages[0].(map[string]any)
	content, ok := msg["content"].([]any)
	if !ok || len(content) != 3 {
		t.Fatalf("content = %#v, want 3 blocks (2 images + 1 text)", msg["content"])
	}

	img0 := content[0].(map[string]any)
	src0 := img0["source"].(map[string]any)
	if src0["type"] != "base64" || src0["media_type"] != "image/png" || src0["data"] != "iVBORw0KGgo=" {
		t.Fatalf("img0.source = %#v, want base64 png", src0)
	}

	img1 := content[1].(map[string]any)
	src1 := img1["source"].(map[string]any)
	if src1["type"] != "url" || src1["url"] != "https://example.com/cat.jpg" {
		t.Fatalf("img1.source = %#v, want url", src1)
	}

	txt := content[2].(map[string]any)
	if txt["type"] != "text" || txt["text"] != "describe these images" {
		t.Fatalf("txt = %#v, want text block", txt)
	}
}

func TestBuildRequestBodyWithConfig_ThinkingAndExtraBodySafety(t *testing.T) {
	messages := []Message{{Role: "user", Content: "think"}}
	extraBody := map[string]any{
		"model":    "override-forbidden",
		"messages": "override-forbidden",
		"stream":   true,
		"metadata": map[string]any{"user_id": "u1"},
	}
	got, err := buildRequestBodyWithConfig(
		messages,
		nil,
		"claude-sonnet-4-6",
		map[string]any{"max_tokens": 16000, "thinking_level": "high"},
		extraBody,
		false,
	)
	if err != nil {
		t.Fatalf("buildRequestBodyWithConfig() error = %v", err)
	}
	if got["model"] != "claude-sonnet-4-6" {
		t.Fatalf("model = %v, must not be overridden by extraBody", got["model"])
	}
	if _, hasStream := got["stream"]; hasStream {
		t.Fatalf("stream should not be overridden by extraBody")
	}
	if _, ok := got["messages"].([]any); !ok {
		t.Fatalf("messages type = %T, must not be overridden by extraBody", got["messages"])
	}
	thinking, ok := got["thinking"].(map[string]any)
	if !ok || thinking["type"] != "enabled" || thinking["budget_tokens"] != 8192 {
		t.Fatalf("thinking = %#v, want enabled with budget_tokens=8192", got["thinking"])
	}
	meta, ok := got["metadata"].(map[string]any)
	if !ok || meta["user_id"] != "u1" {
		t.Fatalf("metadata = %#v, want {user_id: u1}", got["metadata"])
	}
}

func TestParseResponseBody_CacheTokens(t *testing.T) {
	body := []byte(`{
		"id": "msg-cache",
		"type": "message",
		"role": "assistant",
		"content": [{"type": "text", "text": "cached answer"}],
		"stop_reason": "end_turn",
		"usage": {
			"input_tokens": 10,
			"output_tokens": 20,
			"cache_creation_input_tokens": 30,
			"cache_read_input_tokens": 40
		}
	}`)
	resp, err := parseResponseBody(body)
	if err != nil {
		t.Fatalf("parseResponseBody() error = %v", err)
	}
	if resp.Usage == nil {
		t.Fatal("Usage is nil")
	}
	if resp.Usage.PromptTokens != 80 {
		t.Fatalf("PromptTokens = %d, want 80", resp.Usage.PromptTokens)
	}
	if resp.Usage.CompletionTokens != 20 {
		t.Fatalf("CompletionTokens = %d, want 20", resp.Usage.CompletionTokens)
	}
	if resp.Usage.TotalTokens != 100 {
		t.Fatalf("TotalTokens = %d, want 100", resp.Usage.TotalTokens)
	}
	if resp.Usage.PromptTokensDetails == nil {
		t.Fatal("PromptTokensDetails is nil")
	}
	if resp.Usage.PromptTokensDetails.CachedTokens != 40 {
		t.Fatalf("CachedTokens = %d, want 40", resp.Usage.PromptTokensDetails.CachedTokens)
	}
	if resp.Usage.PromptTokensDetails.CacheCreationTokens != 30 {
		t.Fatalf("CacheCreationTokens = %d, want 30", resp.Usage.PromptTokensDetails.CacheCreationTokens)
	}
}

func TestChatStream_TextAndCacheUsage(t *testing.T) {
	var gotAccept string
	var gotStream bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAccept = r.Header.Get("Accept")
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		gotStream, _ = body["stream"].(bool)

		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		events := []string{
			"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":5,\"cache_creation_input_tokens\":10,\"cache_read_input_tokens\":15,\"output_tokens\":0}}}\n\n",
			"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n",
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Hello \"}}\n\n",
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"World\"}}\n\n",
			"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n",
			"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":7}}\n\n",
			"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
		}
		for _, ev := range events {
			_, _ = fmt.Fprint(w, ev)
			flusher.Flush()
		}
	}))
	defer server.Close()

	p := NewProviderWithConfig(ProviderOptions{
		APIKey:  "test-key",
		APIBase: server.URL,
	})
	var updates []string
	resp, err := p.ChatStream(
		context.Background(),
		[]Message{{Role: "user", Content: "hi"}},
		nil,
		"claude-sonnet-4-6",
		map[string]any{"max_tokens": 1024},
		func(accumulated string) {
			updates = append(updates, accumulated)
		},
	)
	if err != nil {
		t.Fatalf("ChatStream() error = %v", err)
	}
	if gotAccept != "text/event-stream" {
		t.Fatalf("Accept = %q, want text/event-stream", gotAccept)
	}
	if !gotStream {
		t.Fatal("request body stream = false, want true")
	}
	if resp.Content != "Hello World" {
		t.Fatalf("Content = %q, want %q", resp.Content, "Hello World")
	}
	if resp.FinishReason != "stop" {
		t.Fatalf("FinishReason = %q, want stop", resp.FinishReason)
	}
	if len(updates) != 2 || updates[0] != "Hello " || updates[1] != "Hello World" {
		t.Fatalf("updates = %#v, want [\"Hello \", \"Hello World\"]", updates)
	}
	if resp.Usage == nil || resp.Usage.PromptTokens != 30 || resp.Usage.CompletionTokens != 7 ||
		resp.Usage.TotalTokens != 37 {
		t.Fatalf("Usage = %#v, want prompt=30 completion=7 total=37", resp.Usage)
	}
	if resp.Usage.PromptTokensDetails == nil ||
		resp.Usage.PromptTokensDetails.CachedTokens != 15 ||
		resp.Usage.PromptTokensDetails.CacheCreationTokens != 10 {
		t.Fatalf("PromptTokensDetails = %#v, want cached=15 creation=10", resp.Usage.PromptTokensDetails)
	}
}

func TestParseStreamResponse_ThinkingAndToolUse(t *testing.T) {
	sse := strings.Join([]string{
		`event: message_start`,
		`data: {"type":"message_start","message":{"usage":{"input_tokens":12,"output_tokens":0}}}`,
		``,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"step 1 "}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"step 2"}}`,
		``,
		`event: content_block_stop`,
		`data: {"type":"content_block_stop","index":0}`,
		``,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"get_weather"}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"city\":"}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"Tokyo\"}"}}`,
		``,
		`event: content_block_stop`,
		`data: {"type":"content_block_stop","index":1}`,
		``,
		`event: message_delta`,
		`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":18}}`,
		``,
		`event: message_stop`,
		`data: {"type":"message_stop"}`,
		``,
		``,
	}, "\n")

	var reasoningUpdates []string
	resp, err := parseStreamResponse(
		context.Background(),
		strings.NewReader(sse),
		func(chunk protocoltypes.StreamChunk) {
			if chunk.ReasoningContent != "" {
				reasoningUpdates = append(reasoningUpdates, chunk.ReasoningContent)
			}
		},
	)
	if err != nil {
		t.Fatalf("parseStreamResponse() error = %v", err)
	}
	if resp.ReasoningContent != "step 1 step 2" {
		t.Fatalf("ReasoningContent = %q, want %q", resp.ReasoningContent, "step 1 step 2")
	}
	if len(reasoningUpdates) != 2 || reasoningUpdates[1] != "step 1 step 2" {
		t.Fatalf("reasoningUpdates = %#v, want cumulative updates", reasoningUpdates)
	}
	if resp.FinishReason != "tool_calls" {
		t.Fatalf("FinishReason = %q, want tool_calls", resp.FinishReason)
	}
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("len(ToolCalls) = %d, want 1", len(resp.ToolCalls))
	}
	tc := resp.ToolCalls[0]
	if tc.ID != "toolu_1" || tc.Name != "get_weather" || tc.Arguments["city"] != "Tokyo" {
		t.Fatalf("ToolCall = %#v, want toolu_1/get_weather/Tokyo", tc)
	}
}

func TestParseStreamResponse_Truncated(t *testing.T) {
	sse := strings.Join([]string{
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"partial"}}`,
		``,
		``,
	}, "\n")

	resp, err := parseStreamResponse(context.Background(), strings.NewReader(sse), nil)
	if err == nil {
		t.Fatal("expected StreamTruncatedError, got nil")
	}
	var truncErr *protocoltypes.StreamTruncatedError
	if !errors.As(err, &truncErr) {
		t.Fatalf("err = %T (%v), want *protocoltypes.StreamTruncatedError", err, err)
	}
	if truncErr.Provider != "anthropic-messages" {
		t.Fatalf("Provider = %q, want anthropic-messages", truncErr.Provider)
	}
	if resp == nil || !resp.Partial || resp.Content != "partial" {
		t.Fatalf("resp = %#v, want Partial=true and Content=partial", resp)
	}
}

func TestParseStreamResponse_ErrorEvent(t *testing.T) {
	sse := strings.Join([]string{
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"before"}}`,
		``,
		`event: error`,
		`data: {"type":"error","error":{"type":"overloaded_error","message":"overloaded"}}`,
		``,
		``,
	}, "\n")

	resp, err := parseStreamResponse(context.Background(), strings.NewReader(sse), nil)
	if err == nil || !strings.Contains(err.Error(), "overloaded") {
		t.Fatalf("err = %v, want overloaded error", err)
	}
	if resp == nil || !resp.Partial || resp.Content != "before" {
		t.Fatalf("resp = %#v, want Partial=true and Content=before", resp)
	}
}
