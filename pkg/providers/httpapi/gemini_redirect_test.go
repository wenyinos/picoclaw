package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func geminiOKResponse(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}]}`))
}

func TestGeminiRedirect_CrossOriginRejectedAndSameOriginAllowed(t *testing.T) {
	var secondHits atomic.Int32
	var secondHeaders http.Header
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondHits.Add(1)
		secondHeaders = r.Header.Clone()
		geminiOKResponse(w)
	}))
	defer second.Close()

	newProviderWithHeaders := func(base string) *GeminiProvider {
		return NewGeminiProvider("gem-key", base, "", "", 0, nil, map[string]string{
			"X-Custom":      "custom-secret",
			"Authorization": "Bearer custom-token",
		})
	}

	t.Run("cross-port redirect rejected", func(t *testing.T) {
		first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, second.URL+r.URL.String(), http.StatusTemporaryRedirect)
		}))
		defer first.Close()

		_, err := newProviderWithHeaders(first.URL).Chat(
			context.Background(),
			[]Message{{Role: "user", Content: "hi"}},
			nil,
			"gemini-2.5-flash",
			nil,
		)
		if err == nil {
			t.Fatal("expected cross-origin redirect to be rejected")
		}
		if secondHits.Load() != 0 {
			t.Fatalf("second origin hits = %d, want 0", secondHits.Load())
		}
	})

	t.Run("streaming cross-origin redirect rejected", func(t *testing.T) {
		first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, second.URL+r.URL.String(), http.StatusTemporaryRedirect)
		}))
		defer first.Close()

		_, err := newProviderWithHeaders(first.URL).ChatStream(
			context.Background(),
			[]Message{{Role: "user", Content: "hi"}},
			nil,
			"gemini-2.5-flash",
			nil,
			nil,
		)
		if err == nil {
			t.Fatal("expected streaming cross-origin redirect to be rejected")
		}
		if secondHits.Load() != 0 {
			t.Fatalf("second origin hits = %d, want 0", secondHits.Load())
		}
	})

	t.Run("multi-hop cross-origin rejected", func(t *testing.T) {
		var first *httptest.Server
		first = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/hop" {
				http.Redirect(w, r, second.URL+r.URL.String(), http.StatusTemporaryRedirect)
				return
			}
			http.Redirect(w, r, first.URL+"/hop", http.StatusTemporaryRedirect)
		}))
		defer first.Close()

		_, err := newProviderWithHeaders(first.URL).Chat(
			context.Background(),
			[]Message{{Role: "user", Content: "hi"}},
			nil,
			"gemini-2.5-flash",
			nil,
		)
		if err == nil {
			t.Fatal("expected multi-hop cross-origin redirect to be rejected")
		}
		if secondHits.Load() != 0 {
			t.Fatalf("second origin hits = %d, want 0", secondHits.Load())
		}
	})

	t.Run("same-origin redirect keeps sensitive headers", func(t *testing.T) {
		var gotKey, gotCustom, gotAuth string
		var server *httptest.Server
		server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/final" {
				http.Redirect(w, r, server.URL+"/final", http.StatusTemporaryRedirect)
				return
			}
			gotKey = r.Header.Get("X-Goog-Api-Key")
			gotCustom = r.Header.Get("X-Custom")
			gotAuth = r.Header.Get("Authorization")
			geminiOKResponse(w)
		}))
		defer server.Close()

		p := newProviderWithHeaders(server.URL)
		resp, err := p.Chat(
			context.Background(),
			[]Message{{Role: "user", Content: "hi"}},
			nil,
			"gemini-2.5-flash",
			nil,
		)
		if err != nil {
			t.Fatalf("Chat() error = %v", err)
		}
		if resp.Content != "ok" {
			t.Fatalf("content = %q, want ok", resp.Content)
		}
		if gotKey != "gem-key" || gotCustom != "custom-secret" || gotAuth != "Bearer custom-token" {
			t.Fatalf("headers = key:%q custom:%q auth:%q", gotKey, gotCustom, gotAuth)
		}
	})

	_ = secondHeaders
}

func TestGeminiRedirect_DowngradeAndHostChangeRejected(t *testing.T) {
	initial, _ := http.NewRequest("POST", "https://api.example.com/v1beta/models/x:generateContent", nil)
	provider := NewGeminiProvider("key", "https://api.example.com/v1beta", "", "", 0, nil, nil)

	cases := []string{
		"http://api.example.com/v1beta/models/x:generateContent",
		"https://api.example.com:8443/v1beta/models/x:generateContent",
		"https://evil.example.com/v1beta/models/x:generateContent",
	}
	for _, target := range cases {
		req, _ := http.NewRequest("GET", target, nil)
		if err := provider.httpClient.CheckRedirect(req, []*http.Request{initial}); err == nil {
			t.Fatalf("CheckRedirect(%q) = nil, want error", target)
		}
	}
	same, _ := http.NewRequest("GET", "https://api.example.com/v1beta/models/y:generateContent", nil)
	if err := provider.httpClient.CheckRedirect(same, []*http.Request{initial}); err != nil {
		t.Fatalf("same-origin CheckRedirect error = %v", err)
	}
}
