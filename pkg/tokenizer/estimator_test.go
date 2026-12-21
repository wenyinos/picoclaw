package tokenizer

import (
	"encoding/json"
	"testing"

	"github.com/sipeed/picoclaw/pkg/providers"
)

func TestEstimateMessageTokens(t *testing.T) {
	t.Run("empty message", func(t *testing.T) {
		got := EstimateMessageTokens(providers.Message{})
		// messageOverhead = 12 => 12 * 2 / 5 = 4
		if got != 4 {
			t.Fatalf("EstimateMessageTokens(empty) = %d, want 4", got)
		}
	})

	t.Run("ascii content", func(t *testing.T) {
		msg := providers.Message{Content: "hello world"} // 11 runes
		// (11 + 12) * 2 / 5 = 9
		if got := EstimateMessageTokens(msg); got != 9 {
			t.Fatalf("got %d, want 9", got)
		}
	})

	t.Run("cjk and emoji counted by rune", func(t *testing.T) {
		// 4 CJK runes + 2 emoji runes = 6 runes (UTF-8 byte length is much larger)
		msg := providers.Message{Content: "你好世界😀🚀"}
		// (6 + 12) * 2 / 5 = 7
		if got := EstimateMessageTokens(msg); got != 7 {
			t.Fatalf("got %d, want 7", got)
		}
	})

	t.Run("system parts vs content uses larger with per-part overhead", func(t *testing.T) {
		msgPartsLarger := providers.Message{
			Content: "short", // 5 runes
			SystemParts: []providers.ContentBlock{
				{Text: "alpha"}, // 5 + 20
				{Text: "beta"},  // 4 + 20
			}, // total 49 > 5
		}
		// (49 + 12) * 2 / 5 = 24
		if got := EstimateMessageTokens(msgPartsLarger); got != 24 {
			t.Fatalf("parts larger: got %d, want 24", got)
		}

		msgContentLarger := providers.Message{
			Content: "this content string is longer than a single short part plus overhead", // 68 runes
			SystemParts: []providers.ContentBlock{
				{Text: "tiny"}, // 4 + 20 = 24 < 68
			},
		}
		// (68 + 12) * 2 / 5 = 32
		if got := EstimateMessageTokens(msgContentLarger); got != 32 {
			t.Fatalf("content larger: got %d, want 32", got)
		}
	})

	t.Run("reasoning content", func(t *testing.T) {
		msg := providers.Message{ReasoningContent: "思考过程"} // 4 runes
		// (4 + 12) * 2 / 5 = 6
		if got := EstimateMessageTokens(msg); got != 6 {
			t.Fatalf("got %d, want 6", got)
		}
	})

	t.Run("tool calls with and without function", func(t *testing.T) {
		msg := providers.Message{
			ToolCalls: []providers.ToolCall{
				{
					ID:   "call_1",   // 6
					Type: "function", // 8
					Name: "ignored_when_function_present",
					Function: &providers.FunctionCall{
						Name:      "search",         // 6
						Arguments: `{"q":"golang"}`, // 14
					},
				},
				{
					ID:   "call_2",   // 6
					Type: "function", // 8
					Name: "fallback", // 8
				},
			},
		}
		// chars = (6+8+6+14) + (6+8+8) + 12 = 34 + 22 + 12 = 68
		// 68 * 2 / 5 = 27
		if got := EstimateMessageTokens(msg); got != 27 {
			t.Fatalf("got %d, want 27", got)
		}
	})

	t.Run("tool call id", func(t *testing.T) {
		msg := providers.Message{ToolCallID: "tool_call_123"} // 13
		// (13 + 12) * 2 / 5 = 10
		if got := EstimateMessageTokens(msg); got != 10 {
			t.Fatalf("got %d, want 10", got)
		}
	})

	t.Run("media adds 256 tokens per item", func(t *testing.T) {
		msg := providers.Message{
			Media: []string{"img1.png", "img2.png"},
		}
		// (12 * 2 / 5) + 2 * 256 = 4 + 512 = 516
		if got := EstimateMessageTokens(msg); got != 516 {
			t.Fatalf("got %d, want 516", got)
		}
	})
}

func TestEstimateToolDefsTokens(t *testing.T) {
	t.Run("empty slice", func(t *testing.T) {
		if got := EstimateToolDefsTokens(nil); got != 0 {
			t.Fatalf("got %d, want 0", got)
		}
		if got := EstimateToolDefsTokens([]providers.ToolDefinition{}); got != 0 {
			t.Fatalf("got %d, want 0", got)
		}
	})

	t.Run("no parameters", func(t *testing.T) {
		defs := []providers.ToolDefinition{
			{
				Type: "function",
				Function: providers.ToolFunctionDefinition{
					Name:        "ping",      // 4
					Description: "ping host", // 9
				},
			},
		}
		// (4 + 9 + 20) * 2 / 5 = 33 * 2 / 5 = 13
		if got := EstimateToolDefsTokens(defs); got != 13 {
			t.Fatalf("got %d, want 13", got)
		}
	})

	t.Run("nested parameters and multiple tools", func(t *testing.T) {
		nestedParams := map[string]any{
			"type": "object",
			"properties": map[string]any{
				"filter": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"limit": map[string]any{"type": "integer"},
					},
				},
			},
		}
		rawParams, err := json.Marshal(nestedParams)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}

		defs := []providers.ToolDefinition{
			{
				Type: "function",
				Function: providers.ToolFunctionDefinition{
					Name:        "search",
					Description: "search items",
					Parameters:  nestedParams,
				},
			},
			{
				Type: "function",
				Function: providers.ToolFunctionDefinition{
					Name:        "get",
					Description: "get item",
				},
			},
		}
		totalChars := len("search") + len("search items") + len(rawParams) + 20 +
			len("get") + len("get item") + 20
		want := totalChars * 2 / 5
		if got := EstimateToolDefsTokens(defs); got != want {
			t.Fatalf("got %d, want %d", got, want)
		}
	})
}
