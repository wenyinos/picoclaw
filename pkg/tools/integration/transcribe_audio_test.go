package integrationtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/audio/asr"
	"github.com/sipeed/picoclaw/pkg/config"
)

func newTestASRProvider(t *testing.T, queryText string) (*asr.TeleAIProvider, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/asr" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"output": map[string]any{"task_status": "PENDING", "task_id": "task-1"},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"output": map[string]any{
				"task_status": "SUCCEEDED",
				"code":        10000,
				"result": map[string]any{
					"sentences": []any{
						map[string]any{"speaker_id": -1, "text": queryText},
					},
				},
			},
		})
	}))
	profile := config.TranscribeAudioProviderConfig{
		BaseURL:             server.URL,
		FilePath:            "/asr",
		QueryPath:           "/query",
		TimeoutSeconds:      60,
		PollIntervalSeconds: 1,
		APIKey:              *config.NewSecureString("asr-key"),
	}
	provider, err := asr.NewTeleAIProvider(profile)
	if err != nil {
		server.Close()
		t.Fatalf("NewTeleAIProvider: %v", err)
	}
	return provider, server
}

func TestTranscribeAudioURL(t *testing.T) {
	provider, server := newTestASRProvider(t, "北京的天气。")
	defer server.Close()
	tool := NewTranscribeAudioTool(t.TempDir(), provider, nil)
	tool.SetChannelGate(func(string) error { return nil })

	ctx := WithToolContext(context.Background(), "pico", "chat-1")
	result := tool.Execute(ctx, map[string]any{
		"url":         "https://example.test/a.wav",
		"hotwords":    []any{"中国电信"},
		"prompt":      "客服通话录音",
		"smart_level": float64(1),
	})
	if result.IsError {
		t.Fatalf("Execute error: %s", result.ForLLM)
	}
	if result.ForLLM != "北京的天气。" {
		t.Fatalf("ForLLM = %q", result.ForLLM)
	}
}

func TestTranscribeAudioWorkspacePath(t *testing.T) {
	provider, server := newTestASRProvider(t, "本地音频转写")
	defer server.Close()
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "voice.wav"), []byte("RIFF"), 0o600); err != nil {
		t.Fatal(err)
	}
	resolverCalled := false
	resolver := func(_ context.Context, path string) (string, error) {
		resolverCalled = true
		if !strings.HasSuffix(path, "voice.wav") {
			return "", fmt.Errorf("unexpected path %q", path)
		}
		return "https://bridge.example.test/voice.wav", nil
	}
	tool := NewTranscribeAudioTool(workspace, provider, resolver)
	tool.SetChannelGate(func(string) error { return nil })

	ctx := WithToolContext(context.Background(), "pico", "chat-1")
	result := tool.Execute(ctx, map[string]any{"path": "voice.wav"})
	if result.IsError {
		t.Fatalf("Execute error: %s", result.ForLLM)
	}
	if !resolverCalled {
		t.Fatal("resolver was not called")
	}
}

func TestTranscribeAudioRejectsPathOutsideWorkspace(t *testing.T) {
	provider, server := newTestASRProvider(t, "x")
	defer server.Close()
	workspace := t.TempDir()
	tool := NewTranscribeAudioTool(workspace, provider, func(context.Context, string) (string, error) {
		return "https://bridge.example.test/x.wav", nil
	})
	tool.SetChannelGate(func(string) error { return nil })
	ctx := WithToolContext(context.Background(), "pico", "chat-1")

	result := tool.Execute(ctx, map[string]any{"path": "../outside.wav"})
	if !result.IsError || !strings.Contains(result.ForLLM, "inside the workspace") {
		t.Fatalf("result = isError:%v text:%q", result.IsError, result.ForLLM)
	}
}

func TestTranscribeAudioRequiresResolverForLocalPath(t *testing.T) {
	provider, server := newTestASRProvider(t, "x")
	defer server.Close()
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "voice.wav"), []byte("RIFF"), 0o600); err != nil {
		t.Fatal(err)
	}
	tool := NewTranscribeAudioTool(workspace, provider, nil)
	tool.SetChannelGate(func(string) error { return nil })
	ctx := WithToolContext(context.Background(), "pico", "chat-1")

	result := tool.Execute(ctx, map[string]any{"path": "voice.wav"})
	if !result.IsError || !strings.Contains(result.ForLLM, "public_base_url") {
		t.Fatalf("result = isError:%v text:%q", result.IsError, result.ForLLM)
	}
}

func TestTranscribeAudioParameterValidation(t *testing.T) {
	provider, server := newTestASRProvider(t, "x")
	defer server.Close()
	tool := NewTranscribeAudioTool(t.TempDir(), provider, nil)
	tool.SetChannelGate(func(string) error { return nil })
	ctx := WithToolContext(context.Background(), "pico", "chat-1")

	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"missing input", map[string]any{}, "url or path is required"},
		{"both inputs", map[string]any{"url": "https://x.test/a.wav", "path": "a.wav"}, "not both"},
		{"bad level", map[string]any{"url": "https://x.test/a.wav", "smart_level": float64(9)}, "smart_level"},
		{"hotwords type", map[string]any{"url": "https://x.test/a.wav", "hotwords": "x"}, "hotwords"},
	}
	for _, tc := range cases {
		result := tool.Execute(ctx, tc.args)
		if !result.IsError || !strings.Contains(result.ForLLM, tc.want) {
			t.Fatalf("%s: result = isError:%v text:%q, want %q", tc.name, result.IsError, result.ForLLM, tc.want)
		}
	}
}
