package openai_compat

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEmbedSuccessAndOrder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Model != "embed-model" || len(body.Input) != 2 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		// Return out of order to verify index-based restoration.
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"index": 1, "embedding": []float32{0, 1, 0}},
				{"index": 0, "embedding": []float32{1, 0, 0}},
			},
		})
	}))
	defer server.Close()

	p := NewProvider("test-key", server.URL, "")
	vecs, err := p.Embed(context.Background(), []string{"a", "b"}, "embed-model")
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if len(vecs) != 2 {
		t.Fatalf("vectors = %d, want 2", len(vecs))
	}
	if vecs[0][0] != 1 || vecs[1][1] != 1 {
		t.Fatalf("index order not restored: %v", vecs)
	}
}

func TestEmbedErrorStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	}))
	defer server.Close()
	p := NewProvider("test-key", server.URL, "")
	if _, err := p.Embed(context.Background(), []string{"a"}, "m"); err == nil {
		t.Fatal("expected error for 500 response")
	}
}

func TestEmbedDimensionMismatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"index": 0, "embedding": []float32{1, 0}},
				{"index": 1, "embedding": []float32{1, 0, 0}},
			},
		})
	}))
	defer server.Close()
	p := NewProvider("test-key", server.URL, "")
	if _, err := p.Embed(context.Background(), []string{"a", "b"}, "m"); err == nil {
		t.Fatal("expected error for dimension mismatch")
	}
}

func TestEmbedEmptyResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
	}))
	defer server.Close()
	p := NewProvider("test-key", server.URL, "")
	if _, err := p.Embed(context.Background(), []string{"a"}, "m"); err == nil {
		t.Fatal("expected error for empty data")
	}
}
