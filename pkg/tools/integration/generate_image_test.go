package integrationtools

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/imagegen"
	"github.com/sipeed/picoclaw/pkg/media"
)

type fakeImageGenProvider struct {
	refs       []string
	err        error
	got        imagegen.Request
	onGenerate func()
}

func (f *fakeImageGenProvider) Name() string { return "fake-image" }

func (f *fakeImageGenProvider) Generate(_ context.Context, req imagegen.Request) ([]string, error) {
	if f.onGenerate != nil {
		f.onGenerate()
	}
	f.got = req
	if f.err != nil {
		return nil, f.err
	}
	return f.refs, nil
}

func newGenerateImageTestTool(t *testing.T, provider imagegen.Provider) (*GenerateImageTool, media.MediaStore) {
	t.Helper()
	workspace := t.TempDir()
	store := media.NewFileMediaStore()
	tool, err := NewGenerateImageTool(workspace, 0, store, "", provider)
	if err != nil {
		t.Fatalf("NewGenerateImageTool: %v", err)
	}
	tool.SetChannelGate(func(channel string) error { return nil })
	return tool, store
}

func TestGenerateImageSendsMultipleDataURIs(t *testing.T) {
	img := encodeTestImage(t, "png")
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(img)
	provider := &fakeImageGenProvider{refs: []string{dataURI, dataURI}}
	tool, store := newGenerateImageTestTool(t, provider)

	ctx := WithToolContext(context.Background(), "pico", "chat-1")
	result := tool.Execute(ctx, map[string]any{
		"prompt":       "一只橘猫",
		"aspect_ratio": "16:9",
		"count":        float64(2),
		"quality":      "highres",
	})
	if result.IsError {
		t.Fatalf("Execute error: %s", result.ForLLM)
	}
	if len(result.Media) != 2 {
		t.Fatalf("media refs = %d, want 2", len(result.Media))
	}
	if !result.ResponseHandled {
		t.Fatal("ResponseHandled should be true")
	}
	if provider.got.Count != 2 || provider.got.AspectRatio != "16:9" || provider.got.Quality != "highres" {
		t.Fatalf("provider request mismatch: %+v", provider.got)
	}
	for _, ref := range result.Media {
		path, meta, err := store.ResolveWithMeta(ref)
		if err != nil {
			t.Fatalf("ResolveWithMeta(%q): %v", ref, err)
		}
		if meta.Source != "tool:generate_image" {
			t.Fatalf("meta.Source = %q", meta.Source)
		}
		if strings.HasPrefix(path, "data:") {
			t.Fatalf("media path should be a local file, got %q", path)
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("stored file missing: %v", err)
		}
	}
}

func TestGenerateImageDownloadsHTTPResult(t *testing.T) {
	img := encodeTestImage(t, "png")
	imageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(img)
	}))
	defer imageServer.Close()

	// ValidateSafeHTTPURL blocks loopback; use a custom transport that maps the
	// public-looking host to the local test server.
	publicURL := "https://images.example.test/out.png"
	transport := &rewriteTransport{
		target: imageServer.URL,
		base:   http.DefaultTransport,
	}
	provider := &fakeImageGenProvider{refs: []string{publicURL}}
	workspace := t.TempDir()
	store := media.NewFileMediaStore()
	tool, err := NewGenerateImageTool(workspace, 0, store, "", provider)
	if err != nil {
		t.Fatalf("NewGenerateImageTool: %v", err)
	}
	tool.client.Transport = transport
	tool.SetChannelGate(func(string) error { return nil })

	ctx := WithToolContext(context.Background(), "pico", "chat-1")
	result := tool.Execute(ctx, map[string]any{"prompt": "cat"})
	if result.IsError {
		t.Fatalf("Execute error: %s", result.ForLLM)
	}
	if len(result.Media) != 1 {
		t.Fatalf("media refs = %d, want 1", len(result.Media))
	}
}

func TestGenerateImageValidationAndGate(t *testing.T) {
	provider := &fakeImageGenProvider{}
	tool, _ := newGenerateImageTestTool(t, provider)
	ctx := WithToolContext(context.Background(), "pico", "chat-1")

	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"empty prompt", map[string]any{"prompt": "  "}, "prompt is required"},
		{"bad ratio", map[string]any{"prompt": "x", "aspect_ratio": "5:4"}, "aspect_ratio"},
		{"bad count", map[string]any{"prompt": "x", "count": float64(5)}, "count"},
		{"bad quality", map[string]any{"prompt": "x", "quality": "ultra"}, "quality"},
	}
	for _, tc := range cases {
		result := tool.Execute(ctx, tc.args)
		if !result.IsError || !strings.Contains(result.ForLLM, tc.want) {
			t.Fatalf("%s: result = isError:%v text:%q, want %q", tc.name, result.IsError, result.ForLLM, tc.want)
		}
	}

	tool.SetChannelGate(func(string) error { return fmt.Errorf("images disabled") })
	result := tool.Execute(ctx, map[string]any{"prompt": "cat"})
	if !result.IsError || !strings.Contains(result.ForLLM, "images disabled") {
		t.Fatalf("gate result = %v %q", result.IsError, result.ForLLM)
	}
}

func TestGenerateImageProviderError(t *testing.T) {
	provider := &fakeImageGenProvider{err: fmt.Errorf("provider down")}
	tool, _ := newGenerateImageTestTool(t, provider)
	ctx := WithToolContext(context.Background(), "pico", "chat-1")
	result := tool.Execute(ctx, map[string]any{"prompt": "cat"})
	if !result.IsError || !strings.Contains(result.ForLLM, "provider down") {
		t.Fatalf("result = %v %q", result.IsError, result.ForLLM)
	}
}

func TestGenerateImageRejectsNonImageURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>not an image</html>"))
	}))
	defer server.Close()

	provider := &fakeImageGenProvider{refs: []string{"https://images.example.test/page"}}
	workspace := t.TempDir()
	store := media.NewFileMediaStore()
	tool, err := NewGenerateImageTool(workspace, 0, store, "", provider)
	if err != nil {
		t.Fatalf("NewGenerateImageTool: %v", err)
	}
	tool.client.Transport = &rewriteTransport{target: server.URL, base: http.DefaultTransport}
	tool.SetChannelGate(func(string) error { return nil })
	ctx := WithToolContext(context.Background(), "pico", "chat-1")
	result := tool.Execute(ctx, map[string]any{"prompt": "cat"})
	if !result.IsError {
		t.Fatal("non-image response must fail")
	}
}

// rewriteTransport maps requests for a public-looking host to a local test
// server while preserving the original URL path.
type rewriteTransport struct {
	target string
	base   http.RoundTripper
}

func (rt *rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme = "http"
	clone.URL.Host = strings.TrimPrefix(strings.TrimPrefix(rt.target, "http://"), "https://")
	if rt.base == nil {
		rt.base = http.DefaultTransport
	}
	return rt.base.RoundTrip(clone)
}

var _ = filepath.Join

func TestGenerateImageRefinesPromptBeforeProviderCall(t *testing.T) {
	img := encodeTestImage(t, "png")
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(img)
	provider := &fakeImageGenProvider{refs: []string{dataURI}}
	tool, _ := newGenerateImageTestTool(t, provider)
	var gotRefine string
	tool.SetPromptRefiner(func(_ context.Context, prompt string) (string, error) {
		gotRefine = prompt
		return "  一只白色大鹈鹕背着穿黑色龙袍、头戴冕旒的秦始皇，电影级写实，广角构图  ", nil
	})

	ctx := WithToolContext(context.Background(), "pico", "chat-1")
	result := tool.Execute(ctx, map[string]any{"prompt": "画鹈鹕骑秦始皇"})
	if result.IsError {
		t.Fatalf("Execute error: %s", result.ForLLM)
	}
	if gotRefine != "画鹈鹕骑秦始皇" {
		t.Fatalf("refiner input = %q", gotRefine)
	}
	if provider.got.Prompt != "一只白色大鹈鹕背着穿黑色龙袍、头戴冕旒的秦始皇，电影级写实，广角构图" {
		t.Fatalf("provider prompt = %q", provider.got.Prompt)
	}
}

func TestGenerateImageFallsBackToOriginalPromptOnRefineFailure(t *testing.T) {
	img := encodeTestImage(t, "png")
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(img)
	provider := &fakeImageGenProvider{refs: []string{dataURI}}
	tool, _ := newGenerateImageTestTool(t, provider)
	tool.SetPromptRefiner(func(context.Context, string) (string, error) {
		return "", fmt.Errorf("refiner unavailable")
	})

	ctx := WithToolContext(context.Background(), "pico", "chat-1")
	result := tool.Execute(ctx, map[string]any{"prompt": "画一只橘猫"})
	if result.IsError {
		t.Fatalf("Execute error: %s", result.ForLLM)
	}
	if provider.got.Prompt != "画一只橘猫" {
		t.Fatalf("provider prompt = %q, want original prompt", provider.got.Prompt)
	}
}

func TestGenerateImageNormalizesRefinedPrompt(t *testing.T) {
	img := encodeTestImage(t, "png")
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(img)
	provider := &fakeImageGenProvider{refs: []string{dataURI}}
	tool, _ := newGenerateImageTestTool(t, provider)
	tool.SetPromptRefiner(func(context.Context, string) (string, error) {
		return "  \n 第一行   第二行\n\n" + strings.Repeat("猫", 2500) + "  ", nil
	})

	ctx := WithToolContext(context.Background(), "pico", "chat-1")
	result := tool.Execute(ctx, map[string]any{"prompt": "画猫"})
	if result.IsError {
		t.Fatalf("Execute error: %s", result.ForLLM)
	}
	if strings.Contains(provider.got.Prompt, "\n") {
		t.Fatalf("prompt still contains newlines: %q", provider.got.Prompt[:40])
	}
	if runes := []rune(provider.got.Prompt); len(runes) > generateImagePromptMaxRunes {
		t.Fatalf("prompt runes = %d, want <= %d", len(runes), generateImagePromptMaxRunes)
	}
}

func TestGenerateImageNotifiesRefinedPromptBeforeGeneration(t *testing.T) {
	img := encodeTestImage(t, "png")
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(img)
	var events []string
	var gotChannel, gotChatID, gotContent string
	provider := &fakeImageGenProvider{
		refs: []string{dataURI},
		onGenerate: func() {
			events = append(events, "generate")
		},
	}
	tool, _ := newGenerateImageTestTool(t, provider)
	tool.SetPromptRefiner(func(context.Context, string) (string, error) {
		return "  一只白色大鹈鹕背着秦始皇\n电影级写实  ", nil
	})
	tool.SetPromptNotifier(func(_ context.Context, channel, chatID, content string) error {
		events = append(events, "notify")
		gotChannel = channel
		gotChatID = chatID
		gotContent = content
		return nil
	})

	ctx := WithToolContext(context.Background(), "pico", "chat-1")
	result := tool.Execute(ctx, map[string]any{"prompt": "画鹈鹕骑秦始皇"})
	if result.IsError {
		t.Fatalf("Execute error: %s", result.ForLLM)
	}
	if !result.ResponseHandled || len(result.Media) != 1 {
		t.Fatalf("unexpected result: handled=%v media=%d", result.ResponseHandled, len(result.Media))
	}
	if len(events) != 2 || events[0] != "notify" || events[1] != "generate" {
		t.Fatalf("events = %v, want [notify generate]", events)
	}
	if gotChannel != "pico" || gotChatID != "chat-1" {
		t.Fatalf("notify target = %s:%s, want pico:chat-1", gotChannel, gotChatID)
	}
	wantContent := "正在生成图片，提示词：\n一只白色大鹈鹕背着秦始皇 电影级写实"
	if gotContent != wantContent {
		t.Fatalf("notify content = %q, want %q", gotContent, wantContent)
	}
}

func TestGenerateImageNotifiesOriginalPromptOnRefineFailure(t *testing.T) {
	img := encodeTestImage(t, "png")
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(img)
	provider := &fakeImageGenProvider{refs: []string{dataURI}}
	tool, _ := newGenerateImageTestTool(t, provider)
	tool.SetPromptRefiner(func(context.Context, string) (string, error) {
		return "", fmt.Errorf("refiner unavailable")
	})
	var gotContent string
	tool.SetPromptNotifier(func(_ context.Context, _, _, content string) error {
		gotContent = content
		return nil
	})

	ctx := WithToolContext(context.Background(), "pico", "chat-1")
	result := tool.Execute(ctx, map[string]any{"prompt": "画一只橘猫"})
	if result.IsError {
		t.Fatalf("Execute error: %s", result.ForLLM)
	}
	wantContent := "正在生成图片，提示词：\n画一只橘猫"
	if gotContent != wantContent {
		t.Fatalf("notify content = %q, want %q", gotContent, wantContent)
	}
	if provider.got.Prompt != "画一只橘猫" {
		t.Fatalf("provider prompt = %q, want original prompt", provider.got.Prompt)
	}
}

func TestGenerateImageContinuesWhenPromptNotifyFails(t *testing.T) {
	img := encodeTestImage(t, "png")
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(img)
	provider := &fakeImageGenProvider{refs: []string{dataURI}}
	tool, _ := newGenerateImageTestTool(t, provider)
	tool.SetPromptNotifier(func(context.Context, string, string, string) error {
		return fmt.Errorf("channel busy")
	})

	ctx := WithToolContext(context.Background(), "pico", "chat-1")
	result := tool.Execute(ctx, map[string]any{"prompt": "画一只橘猫"})
	if result.IsError {
		t.Fatalf("Execute should succeed despite notify failure, got: %s", result.ForLLM)
	}
	if len(result.Media) != 1 {
		t.Fatalf("media refs = %d, want 1", len(result.Media))
	}
	if provider.got.Prompt != "画一只橘猫" {
		t.Fatalf("provider prompt = %q, want 画一只橘猫", provider.got.Prompt)
	}
}
