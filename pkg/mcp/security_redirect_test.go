package mcp

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestHeaderTransport_OnlyInjectsHeadersAtInitialOrigin(t *testing.T) {
	var secondHits atomic.Int32
	var secondHeaders http.Header
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondHits.Add(1)
		secondHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer second.Close()

	var sameHeaders http.Header
	var same *httptest.Server
	same = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			http.Redirect(w, r, same.URL+"/final", http.StatusFound)
			return
		case "/final":
			sameHeaders = r.Header.Clone()
		case "/cross":
			http.Redirect(w, r, second.URL+"/target", http.StatusFound)
			return
		case "/hop1":
			http.Redirect(w, r, same.URL+"/hop2", http.StatusFound)
			return
		case "/hop2":
			http.Redirect(w, r, second.URL+"/target", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer same.Close()

	headers := map[string]string{
		"Authorization": "Bearer secret",
		"X-API-Key":     "api-secret",
		"X-Custom":      "custom-secret",
	}
	transport := &headerTransport{
		base:          http.DefaultTransport,
		headers:       headers,
		initialOrigin: originFromURLString(same.URL),
	}
	client := &http.Client{
		Transport:     transport,
		CheckRedirect: sameOriginRedirectPolicy(same.URL),
	}

	t.Run("direct request to another origin has zero sensitive headers", func(t *testing.T) {
		req, _ := http.NewRequest("GET", second.URL+"/direct", nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("direct request error = %v", err)
		}
		_ = resp.Body.Close()
		if got := secondHeaders.Get("Authorization"); got != "" {
			t.Fatalf("Authorization = %q, want empty", got)
		}
		if got := secondHeaders.Get("X-API-Key"); got != "" {
			t.Fatalf("X-API-Key = %q, want empty", got)
		}
		if got := secondHeaders.Get("X-Custom"); got != "" {
			t.Fatalf("X-Custom = %q, want empty", got)
		}
	})

	t.Run("same-origin redirect keeps custom headers", func(t *testing.T) {
		req, _ := http.NewRequest("GET", same.URL+"/start", nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("same-origin redirect error = %v", err)
		}
		_ = resp.Body.Close()
		if got := sameHeaders.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("Authorization = %q, want Bearer secret", got)
		}
		if got := sameHeaders.Get("X-API-Key"); got != "api-secret" {
			t.Fatalf("X-API-Key = %q, want api-secret", got)
		}
		if got := sameHeaders.Get("X-Custom"); got != "custom-secret" {
			t.Fatalf("X-Custom = %q, want custom-secret", got)
		}
	})

	t.Run("cross-origin redirect rejected before second origin", func(t *testing.T) {
		hitsBefore := secondHits.Load()
		if err := func() error {
			req, _ := http.NewRequest("GET", same.URL+"/cross", nil)
			resp, err := client.Do(req)
			if resp != nil {
				_ = resp.Body.Close()
			}
			return err
		}(); err == nil {
			t.Fatal("expected cross-origin redirect error")
		}
		if secondHits.Load() != hitsBefore {
			t.Fatalf("second origin hits = %d, want %d", secondHits.Load(), hitsBefore)
		}
	})

	t.Run("multi-hop cross-origin rejected", func(t *testing.T) {
		hitsBefore := secondHits.Load()
		if err := func() error {
			req, _ := http.NewRequest("GET", same.URL+"/hop1", nil)
			resp, err := client.Do(req)
			if resp != nil {
				_ = resp.Body.Close()
			}
			return err
		}(); err == nil {
			t.Fatal("expected multi-hop cross-origin redirect error")
		}
		if secondHits.Load() != hitsBefore {
			t.Fatalf("second origin hits = %d, want %d", secondHits.Load(), hitsBefore)
		}
	})
}

func TestSameOriginRedirectPolicy_RejectsDowngradeAndHostChange(t *testing.T) {
	policy := sameOriginRedirectPolicy("https://api.example.com/mcp")

	cases := []string{
		"http://api.example.com/mcp",
		"https://api.example.com:8443/mcp",
		"https://evil.example.com/mcp",
	}
	for _, target := range cases {
		req, _ := http.NewRequest("GET", target, nil)
		if err := policy(req, nil); err == nil {
			t.Fatalf("policy(%q) = nil, want error", target)
		}
	}
	same, _ := http.NewRequest("GET", "https://api.example.com/redirected", nil)
	if err := policy(same, nil); err != nil {
		t.Fatalf("same-origin policy error = %v", err)
	}
}
