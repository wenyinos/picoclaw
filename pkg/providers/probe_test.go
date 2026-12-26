package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
)

func TestProbeModel_NotFoundAndUnconfigured(t *testing.T) {
	res := ProbeModel(context.Background(), nil, "gpt-test")
	if res.Success || res.Status != ProbeStatusNotFound {
		t.Fatalf("expected not_found for nil config, got: %+v", res)
	}

	cfg := config.DefaultConfig()
	res = ProbeModel(context.Background(), cfg, "missing")
	if res.Success || res.Status != ProbeStatusNotFound {
		t.Fatalf("expected not_found for missing model, got: %+v", res)
	}

	cfg.ModelList = []*config.ModelConfig{
		{
			ModelName: "remote-nokey",
			Provider:  "openai",
			Model:     "gpt-4o-mini",
			APIBase:   "https://api.example.com/v1",
		},
	}
	res = ProbeModel(context.Background(), cfg, "remote-nokey")
	if res.Success || res.Status != ProbeStatusUnconfigured {
		t.Fatalf("expected unconfigured for remote model without api key, got: %+v", res)
	}
}

func TestProbeModel_OpenAICompatible(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]string{
				{"id": "gpt-test"},
			},
		})
	}))
	defer srv.Close()

	m := &config.ModelConfig{
		ModelName: "local-test",
		Provider:  "openai",
		Model:     "gpt-test",
		APIBase:   srv.URL + "/v1",
	}
	m.SetAPIKey("sk-test")

	cfg := config.DefaultConfig()
	cfg.ModelList = []*config.ModelConfig{m}

	res := ProbeModel(context.Background(), cfg, "local-test")
	if !res.Success || res.Status != ProbeStatusAvailable {
		t.Fatalf("expected available, got: %+v", res)
	}

	mBad := &config.ModelConfig{
		ModelName: "local-bad",
		Provider:  "openai",
		Model:     "nonexistent",
		APIBase:   srv.URL + "/v1",
	}
	mBad.SetAPIKey("sk-test")
	cfg.ModelList = append(cfg.ModelList, mBad)

	res = ProbeModel(context.Background(), cfg, "local-bad")
	if res.Success || res.Status != ProbeStatusUnreachable {
		t.Fatalf("expected unreachable for missing model id, got: %+v", res)
	}
}

func TestProbeModel_Ollama(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"models": []map[string]string{
				{"name": "qwen2.5:latest"},
			},
		})
	}))
	defer srv.Close()

	m := &config.ModelConfig{
		ModelName: "ollama-qwen",
		Provider:  "ollama",
		Model:     "ollama/qwen2.5",
		APIBase:   srv.URL,
	}
	cfg := config.DefaultConfig()
	cfg.ModelList = []*config.ModelConfig{m}

	res := ProbeModel(context.Background(), cfg, "ollama-qwen")
	if !res.Success || res.Status != ProbeStatusAvailable {
		t.Fatalf("expected ollama model available, got: %+v", res)
	}
}

func TestOllamaProbeModelMatches(t *testing.T) {
	if !ollamaProbeModelMatches("llama3:latest", "llama3") {
		t.Fatal("expected implicit latest tag match")
	}
	if !ollamaProbeModelMatches("Llama3:8b", "llama3:8B") {
		t.Fatal("expected case-insensitive match")
	}
	if ollamaProbeModelMatches("llama3:8b", "llama3:70b") {
		t.Fatal("did not expect mismatched tags to match")
	}
}
