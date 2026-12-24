package integrationtools

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/audio/asr"
)

type fakeFileTranscriber struct {
	gotPath string
	gotOpts asr.TranscribeOptions
	text    string
	err     error
}

func (f *fakeFileTranscriber) Name() string { return "fake-asr" }

func (f *fakeFileTranscriber) TranscribeFile(
	ctx context.Context,
	audioFilePath string,
	opts asr.TranscribeOptions,
) (*asr.TranscriptionResponse, error) {
	f.gotPath = audioFilePath
	f.gotOpts = opts
	if f.err != nil {
		return nil, f.err
	}
	return &asr.TranscriptionResponse{Text: f.text}, nil
}

func newTranscribeTool(t *testing.T, provider asr.FileTranscriber) (*TranscribeAudioTool, string) {
	t.Helper()
	workspace := t.TempDir()
	tool := NewTranscribeAudioTool(workspace, provider)
	tool.SetChannelGate(func(string) error { return nil })
	return tool, workspace
}

func TestTranscribeAudioWorkspacePath(t *testing.T) {
	provider := &fakeFileTranscriber{text: "本地音频转写"}
	tool, workspace := newTranscribeTool(t, provider)
	audioPath := filepath.Join(workspace, "voice.wav")
	if err := os.WriteFile(audioPath, []byte("RIFF"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := WithToolContext(context.Background(), "pico", "chat-1")
	result := tool.Execute(ctx, map[string]any{
		"path":        "voice.wav",
		"hotwords":    []any{"中国电信"},
		"enable_itn":  true,
		"enable_punc": true,
	})
	if result.IsError {
		t.Fatalf("Execute error: %s", result.ForLLM)
	}
	if result.ForLLM != "本地音频转写" {
		t.Fatalf("ForLLM = %q", result.ForLLM)
	}
	if provider.gotPath != audioPath {
		t.Fatalf("provider path = %q, want %q", provider.gotPath, audioPath)
	}
	if len(provider.gotOpts.Hotwords) != 1 || provider.gotOpts.Hotwords[0] != "中国电信" {
		t.Fatalf("hotwords = %v", provider.gotOpts.Hotwords)
	}
	if provider.gotOpts.EnableITN == nil || !*provider.gotOpts.EnableITN {
		t.Fatal("enable_itn not passed")
	}
}

func TestTranscribeAudioURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write([]byte("RIFFdata"))
	}))
	defer server.Close()

	provider := &fakeFileTranscriber{text: "URL 音频转写"}
	tool, _ := newTranscribeTool(t, provider)
	tool.client.Transport = &rewriteTransport{target: server.URL, base: http.DefaultTransport}

	ctx := WithToolContext(context.Background(), "pico", "chat-1")
	result := tool.Execute(ctx, map[string]any{"url": "https://audio.example.test/a.wav"})
	if result.IsError {
		t.Fatalf("Execute error: %s", result.ForLLM)
	}
	if result.ForLLM != "URL 音频转写" {
		t.Fatalf("ForLLM = %q", result.ForLLM)
	}
	if !strings.HasSuffix(provider.gotPath, ".wav") {
		t.Fatalf("downloaded path = %q, want .wav suffix", provider.gotPath)
	}
	if _, err := os.Stat(provider.gotPath); !os.IsNotExist(err) {
		t.Fatalf("temporary audio file should be removed, stat err = %v", err)
	}
}

func TestTranscribeAudioRejectsPathOutsideWorkspace(t *testing.T) {
	provider := &fakeFileTranscriber{text: "x"}
	tool, _ := newTranscribeTool(t, provider)
	ctx := WithToolContext(context.Background(), "pico", "chat-1")
	result := tool.Execute(ctx, map[string]any{"path": "../outside.wav"})
	if !result.IsError || !strings.Contains(result.ForLLM, "inside the workspace") {
		t.Fatalf("result = isError:%v text:%q", result.IsError, result.ForLLM)
	}
}

func TestTranscribeAudioParameterValidation(t *testing.T) {
	provider := &fakeFileTranscriber{text: "x"}
	tool, _ := newTranscribeTool(t, provider)
	ctx := WithToolContext(context.Background(), "pico", "chat-1")
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"missing input", map[string]any{}, "url or path is required"},
		{"both inputs", map[string]any{"url": "https://x.test/a.wav", "path": "a.wav"}, "not both"},
		{"hotwords type", map[string]any{"url": "https://x.test/a.wav", "hotwords": "x"}, "hotwords"},
		{"bool type", map[string]any{"url": "https://x.test/a.wav", "enable_itn": "yes"}, "enable_itn"},
	}
	for _, tc := range cases {
		result := tool.Execute(ctx, tc.args)
		if !result.IsError || !strings.Contains(result.ForLLM, tc.want) {
			t.Fatalf("%s: result = isError:%v text:%q, want %q", tc.name, result.IsError, result.ForLLM, tc.want)
		}
	}
}

func TestTranscribeAudioProviderError(t *testing.T) {
	provider := &fakeFileTranscriber{err: fmt.Errorf("provider down")}
	tool, workspace := newTranscribeTool(t, provider)
	if err := os.WriteFile(filepath.Join(workspace, "voice.wav"), []byte("RIFF"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := WithToolContext(context.Background(), "pico", "chat-1")
	result := tool.Execute(ctx, map[string]any{"path": "voice.wav"})
	if !result.IsError || !strings.Contains(result.ForLLM, "provider down") {
		t.Fatalf("result = %v %q", result.IsError, result.ForLLM)
	}
}
