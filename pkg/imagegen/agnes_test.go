package imagegen

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
)

func testAgnesProfile(baseURL string) config.GenerateImageProviderConfig {
	return config.GenerateImageProviderConfig{
		BaseURL:        baseURL,
		SubmitPath:     "/v1/images/generations",
		Model:          "agnes-image-2.5-flash",
		Size:           "2K",
		TimeoutSeconds: 60,
		APIKey:         *config.NewSecureString("agnes-test-key"),
	}
}

func TestAgnesProviderGenerateURLAndBase64(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/images/generations" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer agnes-test-key" {
			t.Errorf("Authorization = %q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		if body["model"] != "agnes-image-2.5-flash" || body["size"] != "2K" || body["ratio"] != "16:9" {
			t.Errorf("request body = %#v", body)
		}
		if _, exists := body["response_format"]; exists {
			t.Errorf("response_format must not be top-level: %#v", body)
		}
		extra, _ := body["extra_body"].(map[string]any)
		if extra["response_format"] != "url" {
			t.Errorf("extra_body.response_format = %#v", extra["response_format"])
		}
		requests++
		if requests == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"created": 1780000000,
				"data":    []any{map[string]any{"url": "https://cdn.example.test/out.png"}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []any{
				map[string]any{
					"b64_json": "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAFgwJ/lK3Q6wAAAABJRU5ErkJggg==",
				},
			},
		})
	}))
	defer server.Close()

	provider, err := NewAgnesProvider(testAgnesProfile(server.URL))
	if err != nil {
		t.Fatalf("NewAgnesProvider: %v", err)
	}
	images, err := provider.Generate(context.Background(), Request{
		Prompt:      "一只橘猫",
		Count:       2,
		AspectRatio: "16:9",
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(images) != 2 {
		t.Fatalf("images = %v", images)
	}
	if images[0] != "https://cdn.example.test/out.png" {
		t.Fatalf("url image = %q", images[0])
	}
	if !strings.HasPrefix(images[1], "data:image/png;base64,") {
		t.Fatalf("base64 image = %q", images[1])
	}
}

func TestAgnesProviderHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid token"}}`))
	}))
	defer server.Close()

	provider, _ := NewAgnesProvider(testAgnesProfile(server.URL))
	_, err := provider.Generate(context.Background(), Request{Prompt: "cat"})
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "invalid token") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "agnes-test-key") {
		t.Fatal("error must not leak API key")
	}
}

func TestNewAgnesProviderValidation(t *testing.T) {
	profile := testAgnesProfile("https://api.example.test")
	profile.APIKey = config.SecureString{}
	if _, err := NewAgnesProvider(profile); err == nil {
		t.Fatal("missing api_key must fail")
	}
	profile = testAgnesProfile("ftp://example.test")
	if _, err := NewAgnesProvider(profile); err == nil {
		t.Fatal("non-http base_url must fail")
	}
}

func TestResolveProviderSelectsAgnes(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Tools.GenerateImage.ActiveProvider = config.ImageProviderAgnes
	profile := cfg.Tools.GenerateImage.Providers[config.ImageProviderAgnes]
	profile.APIKey = *config.NewSecureString("k")
	cfg.Tools.GenerateImage.Providers[config.ImageProviderAgnes] = profile
	provider, active, err := ResolveProvider(cfg)
	if err != nil {
		t.Fatalf("ResolveProvider: %v", err)
	}
	if active != config.ImageProviderAgnes || provider.Name() != "agnes-image" {
		t.Fatalf("active=%q provider=%q", active, provider.Name())
	}
}
