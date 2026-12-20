package integrationtools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/gif"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/media"
)

func encodeTestImage(t *testing.T, format string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	var buf bytes.Buffer
	var err error
	switch format {
	case "gif":
		err = gif.Encode(&buf, img, nil)
	default:
		err = png.Encode(&buf, img)
	}
	if err != nil {
		t.Fatalf("encode test image: %v", err)
	}
	return buf.Bytes()
}

func newSendImageTestTool(t *testing.T, workspace string, maxSize int) (*SendImageTool, *media.FileMediaStore) {
	t.Helper()
	store := media.NewFileMediaStore()
	tool, err := NewSendImageTool(workspace, maxSize, store, "")
	if err != nil {
		t.Fatalf("NewSendImageTool: %v", err)
	}
	tool.allowPrivate = true
	// The tool returns after the first successful download and lets a
	// background goroutine drain/remove the remaining candidates. Wait for
	// that activity to settle before t.TempDir removes the workspace.
	t.Cleanup(func() { waitForSendImageCacheSettled(t, workspace) })
	return tool, store
}

func waitForSendImageCacheSettled(t *testing.T, workspace string) {
	t.Helper()
	deadline := time.Now().Add(12 * time.Second)
	lastCount := -1
	quietSince := time.Now()
	for {
		files, err := filepath.Glob(filepath.Join(media.WorkspaceMediaDir(workspace), media.ImageCachePrefix+"*"))
		if err != nil {
			return
		}
		if len(files) != lastCount {
			lastCount = len(files)
			quietSince = time.Now()
		}
		if time.Since(quietSince) >= 300*time.Millisecond {
			return
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func waitForCacheFiles(t *testing.T, workspace string, want int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		files, err := filepath.Glob(filepath.Join(media.WorkspaceMediaDir(workspace), media.ImageCachePrefix+"*"))
		if err != nil {
			t.Fatalf("Glob: %v", err)
		}
		if len(files) == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("cache files = %#v, want %d", files, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSendImageToolSearchesDownloadsAndCaches(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	pngData := encodeTestImage(t, "png")

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cat.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngData)
			return
		}
		fmt.Fprintf(w, `{"images":[{"url":"%s/cat.png","description":"cat"}]}`, server.URL)
	}))
	defer server.Close()

	tool, store := newSendImageTestTool(t, workspace, 1<<20)
	tool.client = server.Client()
	tool.SetTavilySearch([]string{"key-1"}, server.URL, true)

	result := tool.Execute(
		WithToolContext(context.Background(), "telegram", "chat-1"),
		map[string]any{"query": "cat", "filename": "../unsafe.png"},
	)
	if result.IsError {
		t.Fatalf("Execute() error = %v", result.Err)
	}
	if !result.ResponseHandled {
		t.Fatal("expected ResponseHandled")
	}
	if len(result.Media) != 1 {
		t.Fatalf("media refs = %#v", result.Media)
	}

	localPath, meta, err := store.ResolveWithMeta(result.Media[0])
	if err != nil {
		t.Fatalf("ResolveWithMeta: %v", err)
	}
	if meta.ContentType != "image/png" {
		t.Fatalf("content type = %q, want image/png", meta.ContentType)
	}
	if meta.CleanupPolicy != media.CleanupPolicyDeleteOnCleanup {
		t.Fatalf("cleanup policy = %q", meta.CleanupPolicy)
	}
	if meta.Filename != "unsafe.png" {
		t.Fatalf("display filename = %q, want unsafe.png", meta.Filename)
	}
	if !strings.HasPrefix(filepath.Base(localPath), media.ImageCachePrefix) {
		t.Fatalf("cache file = %q, want %s prefix", localPath, media.ImageCachePrefix)
	}
	if filepath.Dir(localPath) != media.WorkspaceMediaDir(workspace) {
		t.Fatalf("cache dir = %q", filepath.Dir(localPath))
	}
	if _, err := os.Stat(localPath); err != nil {
		t.Fatalf("cached image missing: %v", err)
	}
}

func TestSendImageToolStickerSendsImage(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	pngData := encodeTestImage(t, "png")
	gifData := encodeTestImage(t, "gif")

	var server *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode payload: %v", err)
		}
		if query, _ := payload["query"].(string); !strings.Contains(query, "表情包") {
			t.Errorf("sticker query = %q, want 表情包", query)
		}
		fmt.Fprintf(
			w,
			`{"images":[{"url":"%s/static.png"},{"url":"%s/happy.gif"}]}`,
			server.URL,
			server.URL,
		)
	})
	mux.HandleFunc("/static.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngData)
	})
	mux.HandleFunc("/happy.gif", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/gif")
		_, _ = w.Write(gifData)
	})
	server = httptest.NewServer(mux)
	defer server.Close()

	tool, store := newSendImageTestTool(t, workspace, 1<<20)
	tool.client = server.Client()
	tool.SetTavilySearch([]string{"key-1"}, server.URL+"/search", true)

	result := tool.Execute(
		WithToolContext(context.Background(), "qq", "group-1"),
		map[string]any{"query": "开心", "kind": "sticker"},
	)
	if result.IsError {
		t.Fatalf("Execute() error = %v", result.Err)
	}
	waitForCacheFiles(t, workspace, 1)
	_, meta, err := store.ResolveWithMeta(result.Media[0])
	if err != nil {
		t.Fatalf("ResolveWithMeta: %v", err)
	}
	if meta.ContentType != "image/gif" && meta.ContentType != "image/png" {
		t.Fatalf("content type = %q, want a downloaded image", meta.ContentType)
	}
}

func TestSendImageToolDownloadsCandidatesConcurrently(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	pngData := encodeTestImage(t, "png")

	var server *httptest.Server
	slowStarted := make(chan struct{})
	fastStarted := make(chan struct{})
	var slowOnce, fastOnce sync.Once

	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(
			w,
			`{"images":[{"url":"%s/slow.png"},{"url":"%s/fast.png"}]}`,
			server.URL,
			server.URL,
		)
	})
	mux.HandleFunc("/slow.png", func(w http.ResponseWriter, r *http.Request) {
		slowOnce.Do(func() { close(slowStarted) })
		select {
		case <-fastStarted:
		case <-r.Context().Done():
			return
		case <-time.After(2 * time.Second):
			t.Error("fast image download did not start concurrently")
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngData)
	})
	mux.HandleFunc("/fast.png", func(w http.ResponseWriter, _ *http.Request) {
		fastOnce.Do(func() { close(fastStarted) })
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngData)
	})
	server = httptest.NewServer(mux)
	defer server.Close()

	tool, store := newSendImageTestTool(t, workspace, 1<<20)
	tool.client = server.Client()
	tool.SetTavilySearch([]string{"key-1"}, server.URL+"/search", true)

	result := tool.Execute(
		WithToolContext(context.Background(), "telegram", "chat-1"),
		map[string]any{"query": "cat"},
	)
	if result.IsError {
		t.Fatalf("Execute() error = %v", result.Err)
	}
	if len(result.Media) != 1 {
		t.Fatalf("media refs = %#v", result.Media)
	}
	if _, _, err := store.ResolveWithMeta(result.Media[0]); err != nil {
		t.Fatalf("ResolveWithMeta: %v", err)
	}

	waitForCacheFiles(t, workspace, 1)
}

func TestSendImageToolDirectURLWorksWithoutProviders(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	pngData := encodeTestImage(t, "png")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngData)
	}))
	defer server.Close()

	tool, store := newSendImageTestTool(t, workspace, 1<<20)
	tool.client = server.Client()

	result := tool.Execute(
		WithToolContext(context.Background(), "pico", "session-1"),
		map[string]any{"url": server.URL + "/direct.png"},
	)
	if result.IsError {
		t.Fatalf("Execute() error = %v", result.Err)
	}
	if len(result.Media) != 1 {
		t.Fatalf("media refs = %#v", result.Media)
	}
	if _, _, err := store.ResolveWithMeta(result.Media[0]); err != nil {
		t.Fatalf("ResolveWithMeta: %v", err)
	}
}

func TestSendImageToolRejectsQueryWithoutProviders(t *testing.T) {
	t.Parallel()
	tool, _ := newSendImageTestTool(t, t.TempDir(), 1<<20)

	result := tool.Execute(
		WithToolContext(context.Background(), "pico", "session-1"),
		map[string]any{"query": "cat"},
	)
	if !result.IsError || !strings.Contains(result.ForLLM, "disabled") {
		t.Fatalf("result = %#v, want disabled error", result)
	}
}

func TestSendImageToolRejectsNonImageResponse(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/not-image" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("<html>not an image</html>"))
			return
		}
		fmt.Fprintf(w, `{"images":[{"url":"%s/not-image"}]}`, server.URL)
	}))
	defer server.Close()

	tool, _ := newSendImageTestTool(t, workspace, 1<<20)
	tool.client = server.Client()
	tool.SetTavilySearch([]string{"key-1"}, server.URL, true)

	result := tool.Execute(
		WithToolContext(context.Background(), "qq", "chat-1"),
		map[string]any{"query": "cat"},
	)
	if !result.IsError || !strings.Contains(result.ForLLM, "not a supported image") {
		t.Fatalf("result = %#v, want non-image error", result)
	}
}

func TestSendImageToolRejectsOversizedImage(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	pngData := encodeTestImage(t, "png")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngData)
	}))
	defer server.Close()

	tool, _ := newSendImageTestTool(t, workspace, 8)
	tool.client = server.Client()

	result := tool.Execute(
		WithToolContext(context.Background(), "qq", "chat-1"),
		map[string]any{"url": server.URL + "/large.png"},
	)
	if !result.IsError || !strings.Contains(result.ForLLM, "exceeds") {
		t.Fatalf("result = %#v, want size error", result)
	}
}

func TestSendImageToolTavilySearch(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	pngData := encodeTestImage(t, "png")

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cat.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngData)
			return
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode Tavily payload: %v", err)
		}
		if payload["query"] != "cat" {
			t.Errorf("query = %v, want cat", payload["query"])
		}
		if payload["include_images"] != true {
			t.Errorf("include_images = %v, want true", payload["include_images"])
		}
		fmt.Fprintf(w, `{"images":[{"url":"%s/cat.png","description":"cat"}]}`, server.URL)
	}))
	defer server.Close()

	tool, store := newSendImageTestTool(t, workspace, 1<<20)
	tool.client = server.Client()
	tool.SetTavilySearch([]string{"key-1"}, server.URL, true)

	result := tool.Execute(
		WithToolContext(context.Background(), "telegram", "chat-1"),
		map[string]any{"query": "cat"},
	)
	if result.IsError {
		t.Fatalf("Execute() error = %v", result.Err)
	}
	if len(result.Media) != 1 {
		t.Fatalf("media refs = %#v", result.Media)
	}
	_, meta, err := store.ResolveWithMeta(result.Media[0])
	if err != nil {
		t.Fatalf("ResolveWithMeta: %v", err)
	}
	if meta.ContentType != "image/png" {
		t.Fatalf("content type = %q, want image/png", meta.ContentType)
	}
}

func TestSendImageToolSerpAPISearch(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	pngData := encodeTestImage(t, "png")

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cat.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngData)
			return
		}
		if got := r.URL.Query().Get("engine"); got != "google_images" {
			t.Errorf("SerpAPI engine = %q", got)
		}
		if got := r.URL.Query().Get("q"); got != "cat" {
			t.Errorf("SerpAPI query = %q, want cat", got)
		}
		if got := r.URL.Query().Get("api_key"); got != "serp-key" {
			t.Errorf("SerpAPI key = %q", got)
		}
		fmt.Fprintf(w, `{"images_results":[{"original":"%s/cat.png"}]}`, server.URL)
	}))
	defer server.Close()

	tool, store := newSendImageTestTool(t, workspace, 1<<20)
	tool.client = server.Client()
	tool.SetSerpAPISearch("serp-key", server.URL+"/serp", 10, true)

	result := tool.Execute(
		WithToolContext(context.Background(), "telegram", "chat-1"),
		map[string]any{"query": "cat"},
	)
	if result.IsError {
		t.Fatalf("Execute() error = %v", result.Err)
	}
	if len(result.Media) != 1 {
		t.Fatalf("media refs = %#v", result.Media)
	}
	if _, meta, err := store.ResolveWithMeta(result.Media[0]); err != nil || meta.ContentType != "image/png" {
		t.Fatalf("ResolveWithMeta meta=%#v err=%v", meta, err)
	}
}

func TestSendImageToolAutoFallsBack(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	pngData := encodeTestImage(t, "png")

	serpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"images_results":[]}`))
	}))
	defer serpServer.Close()

	var tavilyServer *httptest.Server
	tavilyServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cat.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngData)
			return
		}
		fmt.Fprintf(w, `{"images":["%s/cat.png"]}`, tavilyServer.URL)
	}))
	defer tavilyServer.Close()

	tool, store := newSendImageTestTool(t, workspace, 1<<20)
	tool.client = serpServer.Client()
	tool.SetSerpAPISearch("serp-key", serpServer.URL, 10, true)
	tool.SetTavilySearch([]string{"key-1"}, tavilyServer.URL, true)

	result := tool.Execute(
		WithToolContext(context.Background(), "qq", "chat-1"),
		map[string]any{"query": "cat"},
	)
	if result.IsError {
		t.Fatalf("Execute() error = %v", result.Err)
	}
	if len(result.Media) != 1 {
		t.Fatalf("media refs = %#v", result.Media)
	}
	if _, _, err := store.ResolveWithMeta(result.Media[0]); err != nil {
		t.Fatalf("ResolveWithMeta: %v", err)
	}
}

func TestSendImageToolTavilyRequiresKey(t *testing.T) {
	t.Parallel()
	tool, _ := newSendImageTestTool(t, t.TempDir(), 1<<20)
	tool.SetTavilySearch(nil, "", true)

	result := tool.Execute(
		WithToolContext(context.Background(), "qq", "chat-1"),
		map[string]any{"query": "cat"},
	)
	if !result.IsError || !strings.Contains(result.ForLLM, "disabled") {
		t.Fatalf("result = %#v, want disabled error", result)
	}
}

func TestDecodeTavilyImageURLs(t *testing.T) {
	t.Parallel()
	items := []json.RawMessage{
		json.RawMessage(`"https://example.com/a.png"`),
		json.RawMessage(`{"url":"https://example.com/b.gif","description":"b"}`),
		json.RawMessage(`{"url":"https://example.com/a.png"}`),
		json.RawMessage(`"not-a-url"`),
	}
	urls := decodeTavilyImageURLs(items)
	if len(urls) != 2 {
		t.Fatalf("urls = %#v, want 2", urls)
	}
	if urls[0] != "https://example.com/a.png" || urls[1] != "https://example.com/b.gif" {
		t.Fatalf("urls = %#v", urls)
	}
}

func TestStickerSearchQuery(t *testing.T) {
	t.Parallel()
	if got := stickerSearchQuery("开心 表情包"); got != "开心 表情包" {
		t.Fatalf("stickerSearchQuery() = %q", got)
	}
	if got := stickerSearchQuery("开心"); got != "开心 表情包" {
		t.Fatalf("stickerSearchQuery() = %q", got)
	}
	if got := stickerSearchQuery("happy cat"); got != "happy cat sticker" {
		t.Fatalf("stickerSearchQuery() = %q", got)
	}
}
