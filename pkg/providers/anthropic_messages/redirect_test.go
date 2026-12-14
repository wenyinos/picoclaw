package anthropicmessages

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func anthropicMessagesOKResponse(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`))
}

func TestProviderRedirect_CrossOriginRejectedAndSameOriginAllowed(t *testing.T) {
	var secondHits atomic.Int32
	var secondHeaders http.Header
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondHits.Add(1)
		secondHeaders = r.Header.Clone()
		anthropicMessagesOKResponse(w)
	}))
	defer second.Close()

	t.Run("cross-port redirect rejected", func(t *testing.T) {
		first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, second.URL+r.URL.Path, http.StatusTemporaryRedirect)
		}))
		defer first.Close()

		p := NewProvider("secret-key", first.URL, "")
		_, err := p.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, "test", map[string]any{"max_tokens": 10})
		if err == nil {
			t.Fatal("expected cross-origin redirect to be rejected")
		}
		if secondHits.Load() != 0 {
			t.Fatalf("second origin hits = %d, want 0", secondHits.Load())
		}
	})

	t.Run("multi-hop redirect rejected before second origin", func(t *testing.T) {
		var first *httptest.Server
		first = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/hop") {
				http.Redirect(w, r, second.URL+"/v1/messages", http.StatusTemporaryRedirect)
				return
			}
			http.Redirect(w, r, first.URL+"/hop", http.StatusTemporaryRedirect)
		}))
		defer first.Close()

		p := NewProvider("secret-key", first.URL, "")
		_, err := p.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, "test", map[string]any{"max_tokens": 10})
		if err == nil {
			t.Fatal("expected multi-hop cross-origin redirect to be rejected")
		}
		if secondHits.Load() != 0 {
			t.Fatalf("second origin hits = %d, want 0", secondHits.Load())
		}
	})

	t.Run("same-origin redirect keeps credential header", func(t *testing.T) {
		var gotKey string
		var server *httptest.Server
		server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/final" {
				http.Redirect(w, r, server.URL+"/final", http.StatusTemporaryRedirect)
				return
			}
			gotKey = r.Header.Get("X-API-Key")
			anthropicMessagesOKResponse(w)
		}))
		defer server.Close()

		p := NewProvider("secret-key", server.URL, "")
		resp, err := p.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, "test", map[string]any{"max_tokens": 10})
		if err != nil {
			t.Fatalf("same-origin redirect error = %v", err)
		}
		if resp.Content != "ok" {
			t.Fatalf("content = %q, want ok", resp.Content)
		}
		if gotKey != "secret-key" {
			t.Fatalf("X-API-Key = %q, want secret-key", gotKey)
		}
	})

	if got := secondHeaders.Get("X-API-Key"); got != "" {
		t.Fatalf("second origin saw X-API-Key = %q, want empty", got)
	}
}

func TestProviderRedirect_DowngradeAndHostChangeRejected(t *testing.T) {
	p := NewProvider("key", "https://api.example.com", "")
	originReq, _ := http.NewRequest("POST", "https://api.example.com/v1/messages", nil)

	cases := []string{
		"http://api.example.com/v1/messages",
		"https://api.example.com:8443/v1/messages",
		"https://evil.example.com/v1/messages",
	}
	for _, target := range cases {
		req, _ := http.NewRequest("GET", target, nil)
		if err := p.httpClient.CheckRedirect(req, []*http.Request{originReq}); err == nil {
			t.Fatalf("CheckRedirect(%q) = nil, want error", target)
		}
	}

	same, _ := http.NewRequest("GET", "https://api.example.com/v1/messages?x=1", nil)
	if err := p.httpClient.CheckRedirect(same, []*http.Request{originReq}); err != nil {
		t.Fatalf("same-origin CheckRedirect error = %v", err)
	}
}
