package imagegen

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
)

func testTeleAIProfile(baseURL string) config.GenerateImageProviderConfig {
	return config.GenerateImageProviderConfig{
		BaseURL:                baseURL,
		SubmitPath:             "/submit",
		QueryPath:              "/query",
		FileBaseURL:            baseURL + "/files",
		Model:                  "Xing-Image2.0",
		TaskID:                 10001,
		TimeoutSeconds:         60,
		PollIntervalSeconds:    1,
		DownloadTimeoutSeconds: 120,
		APIKey:                 *config.NewSecureString("test-key"),
		AppID:                  *config.NewSecureString("app-1"),
	}
}

func TestTeleAIProviderGenerateSuccess(t *testing.T) {
	var polls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/submit":
			if r.Method != http.MethodPost {
				t.Errorf("submit method = %s", r.Method)
			}
			if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
				t.Errorf("Authorization = %q", got)
			}
			if got := r.Header.Get("X-APP-ID"); got != "app-1" {
				t.Errorf("X-APP-ID = %q", got)
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode submit body: %v", err)
			}
			if intValue(body["task_id"]) != 10001 {
				t.Errorf("task_id = %v", body["task_id"])
			}
			if intValue(body["return_mode"]) != 1 {
				t.Errorf("return_mode = %v", body["return_mode"])
			}
			if intValue(body["batch_size"]) != 2 {
				t.Errorf("batch_size = %v", body["batch_size"])
			}
			ratio, _ := body["resolution_ratio"].([]any)
			if len(ratio) != 2 || intValue(ratio[0]) != 16 || intValue(ratio[1]) != 9 {
				t.Errorf("resolution_ratio = %v", body["resolution_ratio"])
			}
			seqID, _ := body["seq_id"].(string)
			if seqID == "" {
				t.Error("seq_id is empty")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":      10000,
				"requestId": seqID,
				"resultUrl": "/result",
			})
		case "/query":
			if got := r.URL.Query().Get("requestId"); got == "" {
				t.Error("requestId query param missing")
			}
			if polls.Add(1) < 2 {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 990003, "msg": "任务处理中"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": "10000",
				"data": map[string]any{
					"status": 2,
					"task_result": map[string]any{
						"out_image": []any{
							"a/b.png?X-Amz-Signature=abc",
							"/c/d.jpg?X-Amz-Signature=def",
							"https://cdn.example.test/e.jpg",
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider, err := NewTeleAIProvider(testTeleAIProfile(server.URL))
	if err != nil {
		t.Fatalf("NewTeleAIProvider: %v", err)
	}
	images, err := provider.Generate(context.Background(), Request{
		Prompt:      "一只橘猫",
		Count:       2,
		AspectRatio: "16:9",
		Quality:     "highres",
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	want := []string{
		server.URL + "/files/a/b.png?X-Amz-Signature=abc",
		server.URL + "/files/c/d.jpg?X-Amz-Signature=def",
		"https://cdn.example.test/e.jpg",
	}
	if len(images) != len(want) {
		t.Fatalf("images = %v, want %v", images, want)
	}
	for i := range want {
		if images[i] != want[i] {
			t.Fatalf("image[%d] = %q, want %q", i, images[i], want[i])
		}
	}
}

func TestTeleAIProviderSubmitFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 10304, "msg": "bad prompt"})
	}))
	defer server.Close()

	provider, _ := NewTeleAIProvider(testTeleAIProfile(server.URL))
	_, err := provider.Generate(context.Background(), Request{Prompt: "x"})
	if err == nil || !strings.Contains(err.Error(), "10304") {
		t.Fatalf("err = %v, want code 10304", err)
	}
	if strings.Contains(err.Error(), "test-key") {
		t.Fatal("error must not leak API key")
	}
}

func TestTeleAIProviderPollTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/submit" {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 10000, "requestId": "req-1"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 990003, "msg": "任务处理中"})
	}))
	defer server.Close()

	profile := testTeleAIProfile(server.URL)
	// Keep timeout clamp >= 60s impractical for a unit test; use context cancellation.
	provider, _ := NewTeleAIProvider(profile)
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	_, err := provider.Generate(ctx, Request{Prompt: "x"})
	if err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("err = %v, want cancellation", err)
	}
}

func TestTeleAIProviderGenerationFailedStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/submit" {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 10000, "requestId": "req-1"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 10000,
			"data": map[string]any{"status": 3},
			"msg":  "generation failed",
		})
	}))
	defer server.Close()

	provider, _ := NewTeleAIProvider(testTeleAIProfile(server.URL))
	_, err := provider.Generate(context.Background(), Request{Prompt: "x"})
	if err == nil || !strings.Contains(err.Error(), "generation failed") {
		t.Fatalf("err = %v, want generation failed", err)
	}
}

func TestNewTeleAIProviderValidation(t *testing.T) {
	profile := testTeleAIProfile("https://api.example.test")
	profile.APIKey = config.SecureString{}
	if _, err := NewTeleAIProvider(profile); err == nil {
		t.Fatal("missing api_key must fail")
	}
	profile = testTeleAIProfile("ftp://example.test")
	if _, err := NewTeleAIProvider(profile); err == nil {
		t.Fatal("non-http base_url must fail")
	}
}
