package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/web/backend/middleware"
)

func TestLoginRateLimiterPrunesExpiredAndBoundsState(t *testing.T) {
	l := newLoginRateLimiter()
	t0 := time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC)
	l.now = func() time.Time { return t0 }

	for i := 0; i < loginLimiterMaxBuckets+100; i++ {
		if !l.allow(fmt.Sprintf("203.0.113.%d", i)) {
			t.Fatalf("first attempt for unique identity %d should be allowed", i)
		}
	}
	if got := len(l.byIP); got > loginLimiterMaxBuckets {
		t.Fatalf("limiter buckets = %d, want <= %d", got, loginLimiterMaxBuckets)
	}

	l.now = func() time.Time {
		return t0.Add(loginAttemptWindow + loginLimiterCleanupGap + time.Second)
	}
	if !l.allow("198.51.100.7") {
		t.Fatal("fresh identity after window should be allowed")
	}
	if got := len(l.byIP); got != 1 {
		t.Fatalf("limiter buckets after global cleanup = %d, want 1", got)
	}
}

func TestLoginRateLimiterConcurrentAllowIsBounded(t *testing.T) {
	l := newLoginRateLimiter()
	const attempts = 50
	var allowed atomic.Int64
	var wg sync.WaitGroup
	wg.Add(attempts)
	for i := 0; i < attempts; i++ {
		go func() {
			defer wg.Done()
			if l.allow("same-identity") {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := allowed.Load(); got != loginAttemptsPerIP {
		t.Fatalf("allowed attempts = %d, want %d", got, loginAttemptsPerIP)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.byIP) != 1 {
		t.Fatalf("limiter buckets = %d, want 1", len(l.byIP))
	}
}

func TestLauncherAuthLoginRateLimitTrustedProxySeparatesXFFUsers(t *testing.T) {
	resolver, err := middleware.NewClientIPResolver([]string{"10.0.0.0/8"})
	if err != nil {
		t.Fatalf("NewClientIPResolver() error = %v", err)
	}
	store := &fakePasswordStore{initialized: true, password: "correct-password"}
	mux, _ := newAuthTestMux(LauncherAuthRouteOpts{
		PasswordStore:    store,
		ClientIPResolver: resolver,
	})
	attempt := func(xff string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"wrong"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "10.0.0.8:1234"
		req.Header.Set("X-Forwarded-For", xff)
		mux.ServeHTTP(rec, req)
		return rec.Code
	}

	for i := 0; i < loginAttemptsPerIP; i++ {
		if code := attempt("203.0.113.10"); code != http.StatusUnauthorized {
			t.Fatalf("user A attempt %d: code = %d, want 401", i, code)
		}
	}
	if code := attempt("203.0.113.10"); code != http.StatusTooManyRequests {
		t.Fatalf("user A 11th attempt: code = %d, want 429", code)
	}
	if code := attempt("203.0.113.11"); code != http.StatusUnauthorized {
		t.Fatalf("user B first attempt behind trusted proxy: code = %d, want 401", code)
	}
}

func TestLauncherAuthLoginRateLimitIgnoresUntrustedForwardedFor(t *testing.T) {
	resolver, err := middleware.NewClientIPResolver([]string{"10.0.0.0/8"})
	if err != nil {
		t.Fatalf("NewClientIPResolver() error = %v", err)
	}
	store := &fakePasswordStore{initialized: true, password: "correct-password"}
	mux, _ := newAuthTestMux(LauncherAuthRouteOpts{
		PasswordStore:    store,
		ClientIPResolver: resolver,
	})
	attempt := func(xff string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"wrong"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "192.168.5.5:9999"
		req.Header.Set("X-Forwarded-For", xff)
		mux.ServeHTTP(rec, req)
		return rec.Code
	}

	for i := 0; i < loginAttemptsPerIP; i++ {
		if code := attempt(fmt.Sprintf("203.0.113.%d", i)); code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: code = %d, want 401", i, code)
		}
	}
	if code := attempt("198.51.100.99"); code != http.StatusTooManyRequests {
		t.Fatalf("spoofed forwarded-for from untrusted peer: code = %d, want 429", code)
	}
}
