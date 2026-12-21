package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCSRFProtection(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler, err := CSRFProtection(CSRFConfig{
		TrustedProxyCIDRs: []string{"10.0.0.0/8"},
	}, okHandler)
	if err != nil {
		t.Fatalf("CSRFProtection() error = %v", err)
	}

	t.Run("cross_origin_mutating_api_rejected", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/config", strings.NewReader(`{}`))
		req.Host = "127.0.0.1:18800"
		req.RemoteAddr = "127.0.0.1:50000"
		req.Header.Set("Origin", "https://evil.example")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403, body=%s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "cross-site request rejected") {
			t.Fatalf("unexpected body: %s", rec.Body.String())
		}
	})

	t.Run("sec_fetch_site_cross_site_rejected", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/models/0", nil)
		req.Host = "127.0.0.1:18800"
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403, body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("cross_origin_pico_ws_rejected", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/pico/ws", nil)
		req.Host = "127.0.0.1:18800"
		req.Header.Set("Origin", "http://evil.example")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403, body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("invalid_origin_scheme_rejected", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/config", strings.NewReader(`{}`))
		req.Host = "127.0.0.1:18800"
		req.Header.Set("Origin", "file:///etc/passwd")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
	})

	t.Run("non_json_content_type_rejected_with_415", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/config", strings.NewReader("a=b"))
		req.Host = "127.0.0.1:18800"
		req.Header.Set("Origin", "http://127.0.0.1:18800")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("status = %d, want 415, body=%s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "Content-Type must be application/json") {
			t.Fatalf("unexpected body: %s", rec.Body.String())
		}
	})

	t.Run("skills_import_allows_multipart", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/skills/import", strings.NewReader("--boundary--"))
		req.Host = "127.0.0.1:18800"
		req.Header.Set("Origin", "http://127.0.0.1:18800")
		req.Header.Set("Content-Type", "multipart/form-data; boundary=boundary")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("same_origin_with_port_allowed", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPatch, "/api/config", strings.NewReader(`{}`))
		req.Host = "[::1]:18800"
		req.RemoteAddr = "[::1]:54321"
		req.Header.Set("Origin", "http://[::1]:18800")
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("same_origin_via_trusted_proxy_allowed", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/config", strings.NewReader(`{}`))
		req.Host = "127.0.0.1:18800"
		req.RemoteAddr = "10.0.0.2:40000"
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Forwarded-Host", "claw.example.com")
		req.Header.Set("Origin", "https://claw.example.com:443")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("untrusted_proxy_forwarded_host_ignored", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/config", strings.NewReader(`{}`))
		req.Host = "127.0.0.1:18800"
		req.RemoteAddr = "203.0.113.9:40000"
		req.Header.Set("X-Forwarded-Host", "evil.example")
		req.Header.Set("Origin", "http://evil.example")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
	})
}

func TestIPAllowlistRunsBeforeLauncherAutoLogin(t *testing.T) {
	sessions := NewLauncherDashboardSessions()
	autoLogin, err := NewLauncherDashboardLocalAutoLogin(time.Minute)
	if err != nil {
		t.Fatalf("NewLauncherDashboardLocalAutoLogin() error = %v", err)
	}
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	dashAuth := LauncherDashboardAuth(LauncherDashboardAuthConfig{
		Sessions:       sessions,
		LocalAutoLogin: autoLogin,
	}, okHandler)
	handler, err := IPAllowlist(IPAllowlistConfig{
		AllowedCIDRs: []string{"10.0.0.0/8"},
	}, dashAuth)
	if err != nil {
		t.Fatalf("IPAllowlist() error = %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, autoLogin.URLPath(), nil)
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-allowlisted IP on /launcher-auto-login status = %d, want 403", rec.Code)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Fatalf("non-allowlisted IP must not receive session cookie, got %#v", rec.Result().Cookies())
	}
}

func TestRequestIsHTTPS_IgnoresUntrustedForwardedProto(t *testing.T) {
	resolver, err := NewClientIPResolver([]string{"10.0.0.0/8"})
	if err != nil {
		t.Fatalf("NewClientIPResolver() error = %v", err)
	}

	untrusted := httptest.NewRequest(http.MethodGet, "/", nil)
	untrusted.RemoteAddr = "203.0.113.10:12345"
	untrusted.Header.Set("X-Forwarded-Proto", "https")
	if requestIsHTTPS(untrusted, resolver) {
		t.Fatal("X-Forwarded-Proto: https from untrusted peer must not be trusted")
	}

	trusted := httptest.NewRequest(http.MethodGet, "/", nil)
	trusted.RemoteAddr = "10.1.2.3:12345"
	trusted.Header.Set("X-Forwarded-Proto", "https, http")
	if !requestIsHTTPS(trusted, resolver) {
		t.Fatal("X-Forwarded-Proto: https from trusted peer should be trusted")
	}
}

func TestSecurityHeaders(t *testing.T) {
	handler := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q, want DENY", got)
	}
	if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("Referrer-Policy = %q, want no-referrer", got)
	}
}
