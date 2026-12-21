package tools

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestSummarizeToolArgsForLog(t *testing.T) {
	t.Run("non-memory tool hides all values and sorts keys", func(t *testing.T) {
		args := map[string]any{
			"command":  "curl -H 'Authorization: Bearer secret-tok'",
			"password": "my-password",
			"content":  "private user diary",
			"token":    "api-token-123",
			"query":    "sensitive search",
		}

		got := summarizeToolArgsForLog("exec", args)
		serialized := fmt.Sprintf("%v", got)
		for _, leaked := range []string{"secret-tok", "my-password", "private user diary", "api-token-123", "sensitive search"} {
			if strings.Contains(serialized, leaked) {
				t.Fatalf("summarizeToolArgsForLog leaked %q in %v", leaked, got)
			}
		}

		wantKeys := []string{"command", "content", "password", "query", "token"}
		if !reflect.DeepEqual(got["arg_keys"], wantKeys) {
			t.Fatalf("arg_keys = %v, want %v", got["arg_keys"], wantKeys)
		}
		if got["arg_count"] != len(args) {
			t.Fatalf("arg_count = %v, want %d", got["arg_count"], len(args))
		}
		if got["tool"] != "exec" {
			t.Fatalf("tool = %v, want exec", got["tool"])
		}
	})

	t.Run("memory tool keeps only safe metadata fields", func(t *testing.T) {
		args := map[string]any{
			"action":    "correct",
			"id":        "mem-1",
			"target_id": "mem-2",
			"content":   "very private fact",
			"text":      "more private text",
			"query":     "private query",
		}

		got := summarizeToolArgsForLog("memory", args)
		if got["action"] != "correct" || got["id"] != "mem-1" || got["target_id"] != "mem-2" {
			t.Fatalf("unexpected memory metadata fields: %v", got)
		}
		serialized := fmt.Sprintf("%v", got)
		for _, leaked := range []string{"very private fact", "more private text", "private query"} {
			if strings.Contains(serialized, leaked) {
				t.Fatalf("summarizeToolArgsForLog leaked %q in %v", leaked, got)
			}
		}
	})

	t.Run("nil args", func(t *testing.T) {
		got := summarizeToolArgsForLog("noop", nil)
		if got["arg_count"] != 0 {
			t.Fatalf("arg_count = %v, want 0", got["arg_count"])
		}
	})
}
