package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/web/backend/middleware"
)

type fakePasswordStore struct {
	initialized bool
	password    string
	err         error
}

func (s *fakePasswordStore) IsInitialized(context.Context) (bool, error) {
	if s.err != nil {
		return false, s.err
	}
	return s.initialized, nil
}

func (s *fakePasswordStore) InitializePassword(_ context.Context, plain string) (bool, error) {
	if s.err != nil {
		return false, s.err
	}
	if s.initialized {
		return false, nil
	}
	s.password = plain
	s.initialized = true
	return true, nil
}

func (s *fakePasswordStore) SetPassword(_ context.Context, plain string) error {
	if s.err != nil {
		return s.err
	}
	s.password = plain
	s.initialized = true
	return nil
}

func (s *fakePasswordStore) VerifyPassword(_ context.Context, plain string) (bool, error) {
	if s.err != nil {
		return false, s.err
	}
	return s.initialized && plain == s.password, nil
}

func newAuthTestMux(opts LauncherAuthRouteOpts) (*http.ServeMux, *middleware.LauncherDashboardSessions) {
	if opts.Sessions == nil {
		opts.Sessions = middleware.NewLauncherDashboardSessions()
	}
	mux := http.NewServeMux()
	RegisterLauncherAuthRoutes(mux, opts)
	return mux, opts.Sessions
}

func postJSON(t *testing.T, handler http.Handler, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	handler.ServeHTTP(rec, req)
	return rec
}

func sessionCookieFrom(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != middleware.LauncherDashboardCookieName {
		t.Fatalf("cookies = %#v", cookies)
	}
	if cookies[0].Value == "" {
		t.Fatal("session cookie value should be non-empty")
	}
	return cookies[0]
}

func TestLauncherAuthLoginAndStatus(t *testing.T) {
	const password = "dashboard-test-password"
	store := &fakePasswordStore{initialized: true, password: password}
	mux, _ := newAuthTestMux(LauncherAuthRouteOpts{
		PasswordStore: store,
	})

	t.Run("status_unauthenticated", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status code = %d", rec.Code)
		}
		var body struct {
			Authenticated bool `json:"authenticated"`
			Initialized   bool `json:"initialized"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Authenticated {
			t.Fatalf("unexpected authenticated=true: %+v", body)
		}
	})

	var cookie *http.Cookie
	t.Run("login_ok", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"`+password+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "127.0.0.1:12345"
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("login code = %d body=%s", rec.Code, rec.Body.String())
		}
		cookie = sessionCookieFrom(t, rec)
	})

	t.Run("status_authenticated", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/auth/status", nil)
		req.AddCookie(cookie)
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status code = %d", rec.Code)
		}
		if !bytes.Contains(rec.Body.Bytes(), []byte(`"authenticated":true`)) {
			t.Fatalf("body = %s", rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "token_help") {
			t.Fatalf("authenticated response should omit token_help: %s", rec.Body.String())
		}
	})
}

func TestLauncherAuthUninitializedStoreRequiresSetup(t *testing.T) {
	const setupToken = "bootstrap-token-123"
	store := &fakePasswordStore{}
	setupComplete := 0
	mux, _ := newAuthTestMux(LauncherAuthRouteOpts{
		PasswordStore: store,
		SetupToken:    setupToken,
		OnSetupComplete: func() {
			setupComplete++
		},
	})

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status code = %d body=%s", rec.Code, rec.Body.String())
	}

	var body struct {
		Authenticated bool `json:"authenticated"`
		Initialized   bool `json:"initialized"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Initialized {
		t.Fatalf("initialized = true, want false before setup")
	}
	if body.Authenticated {
		t.Fatalf("unexpected authenticated=true: %+v", body)
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"not-set-yet"}`))
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("login before setup code = %d body=%s", rec.Code, rec.Body.String())
	}

	rec = postJSON(t, mux, "/api/auth/setup", `{"password":"12345678","confirm":"12345678"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("setup without token code = %d body=%s", rec.Code, rec.Body.String())
	}
	if store.initialized {
		t.Fatal("setup without bootstrap token must not initialize store")
	}

	rec = postJSON(t, mux, "/api/auth/setup",
		`{"password":"12345678","confirm":"12345678","bootstrap_token":"wrong"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("setup with wrong token code = %d body=%s", rec.Code, rec.Body.String())
	}

	rec = postJSON(t, mux, "/api/auth/setup",
		`{"password":"12345678","confirm":"12345678","bootstrap_token":"`+setupToken+`"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup code = %d body=%s", rec.Code, rec.Body.String())
	}
	if setupComplete != 1 {
		t.Fatalf("setup complete callback count = %d, want 1", setupComplete)
	}

	rec = postJSON(t, mux, "/api/auth/login", `{"password":"12345678"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("login after setup code = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestLauncherAuthInitialSetupRequiresBootstrapTokenAndFailsClosed(t *testing.T) {
	t.Run("remote_without_token_rejected", func(t *testing.T) {
		store := &fakePasswordStore{}
		mux, _ := newAuthTestMux(LauncherAuthRouteOpts{
			PasswordStore: store,
			SetupToken:    "bootstrap-secret",
		})
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(
			http.MethodPost,
			"/api/auth/setup",
			strings.NewReader(`{"password":"12345678","confirm":"12345678"}`),
		)
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "203.0.113.9:12345"
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("remote setup without token code = %d body=%s", rec.Code, rec.Body.String())
		}
		if store.initialized {
			t.Fatal("remote setup without token must not initialize store")
		}
	})

	t.Run("valid_header_token_succeeds", func(t *testing.T) {
		store := &fakePasswordStore{}
		mux, _ := newAuthTestMux(LauncherAuthRouteOpts{
			PasswordStore: store,
			SetupToken:    "bootstrap-secret",
		})
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(
			http.MethodPost,
			"/api/auth/setup",
			strings.NewReader(`{"password":"12345678","confirm":"12345678"}`),
		)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-PicoClaw-Setup-Token", "bootstrap-secret")
		req.RemoteAddr = "203.0.113.9:12345"
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("setup with valid header token code = %d body=%s", rec.Code, rec.Body.String())
		}
		if !store.initialized || store.password != "12345678" {
			t.Fatalf("store = %+v", store)
		}
	})

	t.Run("missing_configured_token_fails_closed", func(t *testing.T) {
		store := &fakePasswordStore{}
		mux, _ := newAuthTestMux(LauncherAuthRouteOpts{PasswordStore: store})
		rec := postJSON(t, mux, "/api/auth/setup",
			`{"password":"12345678","confirm":"12345678","bootstrap_token":"anything"}`, nil)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("setup without configured token code = %d body=%s", rec.Code, rec.Body.String())
		}
		if store.initialized {
			t.Fatal("misconfigured setup must not initialize store")
		}
	})

	t.Run("token_ignored_once_initialized", func(t *testing.T) {
		store := &fakePasswordStore{initialized: true, password: "old-password"}
		mux, _ := newAuthTestMux(LauncherAuthRouteOpts{
			PasswordStore: store,
			SetupToken:    "bootstrap-secret",
		})
		rec := postJSON(t, mux, "/api/auth/setup",
			`{"password":"new-password","confirm":"new-password","bootstrap_token":"bootstrap-secret"}`, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("setup with token but no session code = %d body=%s", rec.Code, rec.Body.String())
		}
		if store.password != "old-password" {
			t.Fatalf("password changed without session: %q", store.password)
		}
	})
}

func TestLauncherAuthSetupRequiresSessionWhenInitialized(t *testing.T) {
	store := &fakePasswordStore{initialized: true, password: "old-password"}
	mux, sessions := newAuthTestMux(LauncherAuthRouteOpts{
		PasswordStore: store,
		SetupToken:    "bootstrap-secret",
	})

	rec := postJSON(t, mux, "/api/auth/setup", `{"password":"new-password","confirm":"new-password"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("setup without session code = %d body=%s", rec.Code, rec.Body.String())
	}

	loginRec := postJSON(t, mux, "/api/auth/login", `{"password":"old-password"}`, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login code = %d body=%s", loginRec.Code, loginRec.Body.String())
	}
	cookie := sessionCookieFrom(t, loginRec)

	rec = postJSON(
		t,
		mux,
		"/api/auth/setup",
		`{"current_password":"old-password","password":"new-password","confirm":"new-password"}`,
		cookie,
	)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup with session code = %d body=%s", rec.Code, rec.Body.String())
	}
	if store.password != "new-password" {
		t.Fatalf("password = %q, want new-password", store.password)
	}
	if sessions.Valid(cookie.Value) {
		t.Fatal("password change should revoke existing dashboard sessions")
	}
	var cleared bool
	for _, c := range rec.Result().Cookies() {
		if c.Name == middleware.LauncherDashboardCookieName && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatalf("password change should clear session cookie, got %#v", rec.Result().Cookies())
	}
}

func TestLauncherAuthLogoutAndPasswordChangeSessionRevocation(t *testing.T) {
	const password = "dashboard-test-password"
	store := &fakePasswordStore{initialized: true, password: password}
	mux, sessions := newAuthTestMux(LauncherAuthRouteOpts{
		PasswordStore: store,
	})
	mux.HandleFunc("GET /api/protected", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	handler := middleware.LauncherDashboardAuth(
		middleware.LauncherDashboardAuthConfig{Sessions: sessions},
		mux,
	)
	statusFor := func(cookie *http.Cookie) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		handler.ServeHTTP(rec, req)
		return rec.Code
	}

	firstRec := postJSON(t, handler, "/api/auth/login", `{"password":"`+password+`"}`, nil)
	if firstRec.Code != http.StatusOK {
		t.Fatalf("first login code = %d body=%s", firstRec.Code, firstRec.Body.String())
	}
	first := sessionCookieFrom(t, firstRec)
	secondRec := postJSON(t, handler, "/api/auth/login", `{"password":"`+password+`"}`, nil)
	if secondRec.Code != http.StatusOK {
		t.Fatalf("second login code = %d body=%s", secondRec.Code, secondRec.Body.String())
	}
	second := sessionCookieFrom(t, secondRec)
	if first.Value == second.Value {
		t.Fatal("two logins must issue different session tokens")
	}
	if got := statusFor(first); got != http.StatusNoContent {
		t.Fatalf("first session protected status = %d", got)
	}
	if got := statusFor(second); got != http.StatusNoContent {
		t.Fatalf("second session protected status = %d", got)
	}

	logoutRec := postJSON(t, handler, "/api/auth/logout", `{}`, first)
	if logoutRec.Code != http.StatusOK {
		t.Fatalf("logout code = %d body=%s", logoutRec.Code, logoutRec.Body.String())
	}
	if got := statusFor(first); got != http.StatusUnauthorized {
		t.Fatalf("logged-out session status = %d, want 401", got)
	}
	if got := statusFor(second); got != http.StatusNoContent {
		t.Fatalf("other session should stay valid after logout, status = %d", got)
	}

	changeRec := postJSON(
		t,
		handler,
		"/api/auth/setup",
		`{"current_password":"`+password+`","password":"new-dashboard-password","confirm":"new-dashboard-password"}`,
		second,
	)
	if changeRec.Code != http.StatusOK {
		t.Fatalf("change password code = %d body=%s", changeRec.Code, changeRec.Body.String())
	}
	if got := statusFor(second); got != http.StatusUnauthorized {
		t.Fatalf("session after password change status = %d, want 401", got)
	}
	if rec := postJSON(
		t,
		handler,
		"/api/auth/login",
		`{"password":"`+password+`"}`,
		nil,
	); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old password login code = %d, want 401", rec.Code)
	}
	newLogin := postJSON(t, handler, "/api/auth/login", `{"password":"new-dashboard-password"}`, nil)
	if newLogin.Code != http.StatusOK {
		t.Fatalf("new password login code = %d body=%s", newLogin.Code, newLogin.Body.String())
	}
	if got := statusFor(sessionCookieFrom(t, newLogin)); got != http.StatusNoContent {
		t.Fatalf("new session protected status = %d", got)
	}
}

func TestLauncherAuthStoreUnavailableFailsClosed(t *testing.T) {
	mux, _ := newAuthTestMux(LauncherAuthRouteOpts{
		StoreError: errors.New("open auth store"),
	})

	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{name: "status", method: http.MethodGet, path: "/api/auth/status"},
		{name: "login", method: http.MethodPost, path: "/api/auth/login", body: `{"password":"password"}`},
		{name: "setup", method: http.MethodPost, path: "/api/auth/setup", body: `{"password":"12345678","confirm":"12345678"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("code = %d body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestLauncherAuthLogoutRequiresPostAndJSON(t *testing.T) {
	mux, _ := newAuthTestMux(LauncherAuthRouteOpts{})

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/logout", nil))
	if rec.Code != http.StatusMethodNotAllowed && rec.Code != http.StatusNotFound {
		t.Fatalf("GET logout: code = %d (expected 404 or 405)", rec.Code)
	}

	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	req2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("wrong content-type: code = %d body=%s", rec2.Code, rec2.Body.String())
	}

	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodPost, "/api/auth/logout", strings.NewReader(`{}`))
	req3.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("POST json logout: code = %d", rec3.Code)
	}
}

func TestLauncherAuthLoginRateLimit(t *testing.T) {
	store := &fakePasswordStore{initialized: true, password: "correct-password"}
	mux, _ := newAuthTestMux(LauncherAuthRouteOpts{
		PasswordStore: store,
	})

	// 11 failing logins by wrong password; each consumes allow() slot after valid JSON.
	wrongBody := `{"password":"wrong"}`
	for i := 0; i < loginAttemptsPerIP; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(wrongBody))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "192.168.5.5:9999"
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("iter %d: want 401 got %d %s", i, rec.Code, rec.Body.String())
		}
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(wrongBody))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "192.168.5.5:9999"
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("11th attempt: want 429 got %d %s", rec.Code, rec.Body.String())
	}
}

func TestLauncherAuthSetupCurrentPasswordAndRateLimit(t *testing.T) {
	store := &fakePasswordStore{initialized: true, password: "old-password"}
	mux, _ := newAuthTestMux(LauncherAuthRouteOpts{
		PasswordStore: store,
	})

	loginRec := postJSON(t, mux, "/api/auth/login", `{"password":"old-password"}`, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login code = %d body=%s", loginRec.Code, loginRec.Body.String())
	}
	cookie := sessionCookieFrom(t, loginRec)

	// Missing current_password -> 401
	rec := postJSON(t, mux, "/api/auth/setup", `{"password":"new-password","confirm":"new-password"}`, cookie)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing current_password: want 401 got %d %s", rec.Code, rec.Body.String())
	}
	if store.password != "old-password" {
		t.Fatalf("password must not change without current_password")
	}

	// Wrong current_password -> 401
	rec = postJSON(
		t,
		mux,
		"/api/auth/setup",
		`{"current_password":"wrong-password","password":"new-password","confirm":"new-password"}`,
		cookie,
	)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong current_password: want 401 got %d %s", rec.Code, rec.Body.String())
	}
	if store.password != "old-password" {
		t.Fatalf("password must not change with wrong current_password")
	}

	// Exhaust remaining rate-limit slots on /api/auth/setup -> 429 with Retry-After.
	const ip = "198.51.100.7:8888"
	for i := 0; i < loginAttemptsPerIP; i++ {
		r := httptest.NewRequest(
			http.MethodPost,
			"/api/auth/setup",
			strings.NewReader(`{"password":"new-password","confirm":"new-password"}`),
		)
		r.Header.Set("Content-Type", "application/json")
		r.RemoteAddr = ip
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("setup iter %d: want 401 got %d %s", i, w.Code, w.Body.String())
		}
	}
	r := httptest.NewRequest(
		http.MethodPost,
		"/api/auth/setup",
		strings.NewReader(`{"password":"new-password","confirm":"new-password"}`),
	)
	r.Header.Set("Content-Type", "application/json")
	r.RemoteAddr = ip
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("setup 11th attempt: want 429 got %d %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("429 response should include Retry-After header")
	}
}

func TestLoginRateLimiterWindow(t *testing.T) {
	l := newLoginRateLimiter()
	t0 := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return t0 }
	for i := 0; i < loginAttemptsPerIP; i++ {
		if !l.allow("ip") {
			t.Fatalf("want allow at %d", i)
		}
	}
	if l.allow("ip") {
		t.Fatal("want deny on 11th")
	}
	l.now = func() time.Time { return t0.Add(loginAttemptWindow + time.Second) }
	if !l.allow("ip") {
		t.Fatal("want allow after window")
	}
}

func TestReferrerPolicyMiddleware(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	h := middleware.ReferrerPolicyNoReferrer(next)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("Referrer-Policy = %q", got)
	}
}

func TestLauncherAuthLogoutEmptyBody(t *testing.T) {
	mux, _ := newAuthTestMux(LauncherAuthRouteOpts{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	req.Header.Set("Content-Type", "application/json")
	req.Body = http.NoBody
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d", rec.Code)
	}
}

func TestLauncherAuthLogoutRejectsTrailingJSON(t *testing.T) {
	mux, _ := newAuthTestMux(LauncherAuthRouteOpts{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", strings.NewReader(`{}{}`))
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400 got %d %s", rec.Code, rec.Body.String())
	}
}
