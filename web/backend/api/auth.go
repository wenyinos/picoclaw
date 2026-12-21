package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/sipeed/picoclaw/web/backend/middleware"
)

// PasswordStore is the interface for dashboard password persistence.
// Implemented by dashboardauth.Store and launcherconfig.PasswordStore.
type PasswordStore interface {
	IsInitialized(ctx context.Context) (bool, error)
	// InitializePassword atomically stores plain only when no password exists.
	// It reports created=false when a password already exists and never
	// overwrites an existing credential.
	InitializePassword(ctx context.Context, plain string) (created bool, err error)
	// SetPassword replaces an existing password (authenticated change flow).
	SetPassword(ctx context.Context, plain string) error
	VerifyPassword(ctx context.Context, plain string) (bool, error)
}

// LauncherAuthRouteOpts configures dashboard auth handlers.
type LauncherAuthRouteOpts struct {
	Sessions     *middleware.LauncherDashboardSessions
	SecureCookie func(*http.Request) bool
	// PasswordStore enables password login. It must be non-nil for auth to work.
	PasswordStore PasswordStore
	// StoreError holds the error returned when opening the password store. When
	// non-nil and PasswordStore is nil, auth endpoints fail closed with a
	// recovery message.
	StoreError error
	// SetupToken is the local one-time bootstrap credential required for the
	// initial password setup while the store is uninitialized. An empty value
	// fails closed (setup is rejected). It is ignored once a password exists.
	SetupToken string
	// OnSetupComplete is called after the initial password is created.
	OnSetupComplete func()
	// ClientIPResolver resolves client identity for login rate limiting using
	// the same trusted-proxy rules as the access-control middleware.
	ClientIPResolver *middleware.ClientIPResolver
}

type launcherAuthLoginBody struct {
	Password string `json:"password"`
}

type launcherAuthSetupBody struct {
	Password        string `json:"password"`
	Confirm         string `json:"confirm"`
	CurrentPassword string `json:"current_password"`
	BootstrapToken  string `json:"bootstrap_token"`
}

type launcherAuthStatusResponse struct {
	Authenticated bool `json:"authenticated"`
	Initialized   bool `json:"initialized"`
}

// RegisterLauncherAuthRoutes registers /api/auth/login|logout|status|setup.
func RegisterLauncherAuthRoutes(mux *http.ServeMux, opts LauncherAuthRouteOpts) {
	secure := opts.SecureCookie
	if secure == nil {
		secure = middleware.DefaultLauncherDashboardSecureCookie
	}
	sessions := opts.Sessions
	if sessions == nil {
		sessions = middleware.NewLauncherDashboardSessions()
	}
	clientIPResolver := opts.ClientIPResolver
	if clientIPResolver == nil {
		// NewClientIPResolver(nil) cannot fail.
		clientIPResolver, _ = middleware.NewClientIPResolver(nil)
	}
	h := &launcherAuthHandlers{
		sessions:         sessions,
		secureCookie:     secure,
		store:            opts.PasswordStore,
		storeErr:         opts.StoreError,
		setupToken:       strings.TrimSpace(opts.SetupToken),
		onSetupComplete:  opts.OnSetupComplete,
		clientIPResolver: clientIPResolver,
		loginLimit:       newLoginRateLimiter(),
	}
	mux.HandleFunc("POST /api/auth/login", h.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", h.handleLogout)
	mux.HandleFunc("GET /api/auth/status", h.handleStatus)
	mux.HandleFunc("POST /api/auth/setup", h.handleSetup)
}

type launcherAuthHandlers struct {
	sessions         *middleware.LauncherDashboardSessions
	secureCookie     func(*http.Request) bool
	store            PasswordStore
	storeErr         error // set when the store failed to open; drives recovery messages
	setupToken       string
	onSetupComplete  func()
	clientIPResolver *middleware.ClientIPResolver
	loginLimit       *loginRateLimiter
}

// isStoreInitialized safely queries the store.
// Returns (false, err) on store errors — callers must treat this as a 5xx, not as
// "uninitialized", to keep auth fail-closed.
func (h *launcherAuthHandlers) isStoreInitialized(ctx context.Context) (bool, error) {
	if h.store == nil {
		if h.storeErr != nil {
			return false, fmt.Errorf(
				"password store unavailable (%w); "+
					"to recover, stop the application, reset dashboard password storage, and restart",
				h.storeErr)
		}
		return false, fmt.Errorf("password store not configured")
	}
	return h.store.IsInitialized(ctx)
}

func (h *launcherAuthHandlers) isAuthenticated(r *http.Request) bool {
	if h.sessions == nil {
		return false
	}
	c, err := r.Cookie(middleware.LauncherDashboardCookieName)
	if err != nil {
		return false
	}
	return h.sessions.Valid(c.Value)
}

func launcherSetupCrossSite(r *http.Request) bool {
	fetchSite := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
	if fetchSite == "cross-site" {
		return true
	}

	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		return !sameLauncherRequestOrigin(r, origin)
	}

	if referer := strings.TrimSpace(r.Header.Get("Referer")); referer != "" {
		return !sameLauncherRequestOrigin(r, referer)
	}

	return false
}

func sameLauncherRequestOrigin(r *http.Request, raw string) bool {
	if strings.ContainsAny(raw, " \t\r\n") {
		return false
	}

	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}

	wantScheme := launcherRequestScheme(r)
	wantHost := r.Host
	if wantHost == "" {
		wantHost = r.URL.Host
	}
	return strings.EqualFold(u.Scheme, wantScheme) && strings.EqualFold(u.Host, wantHost)
}

func launcherRequestScheme(r *http.Request) string {
	if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
		if i := strings.IndexByte(proto, ','); i >= 0 {
			proto = proto[:i]
		}
		proto = strings.ToLower(strings.TrimSpace(proto))
		if proto == "http" || proto == "https" {
			return proto
		}
	}
	if r.TLS != nil {
		return "https"
	}
	if r.URL != nil && r.URL.Scheme != "" {
		return r.URL.Scheme
	}
	return "http"
}

func (h *launcherAuthHandlers) handleLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var body launcherAuthLoginBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid JSON"}`))
		return
	}
	ip := clientIPForLimiter(r, h.clientIPResolver)
	if !h.loginLimit.allow(ip) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"too many login attempts"}`))
		return
	}
	in := strings.TrimSpace(body.Password)

	initialized, initErr := h.isStoreInitialized(r.Context())
	if initErr != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		writeErrorf(w, "%v", initErr)
		return
	}
	if !initialized {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"password has not been set"}`))
		return
	}

	ok, err := h.store.VerifyPassword(r.Context(), in)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		writeErrorf(w, "password verification failed: %v", err)
		return
	}
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid password"}`))
		return
	}

	token, err := h.sessions.Create()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		writeErrorf(w, "failed to create session: %v", err)
		return
	}
	middleware.SetLauncherDashboardSessionCookie(w, r, token, h.secureCookie)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func (h *launcherAuthHandlers) handleLogout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = w.Write([]byte(`{"error":"method not allowed"}`))
		return
	}
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if !strings.HasPrefix(ct, "application/json") {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		_, _ = w.Write([]byte(`{"error":"Content-Type must be application/json"}`))
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, logoutBodyMaxBytes))
	if err := dec.Decode(&struct{}{}); err != nil && err != io.EOF {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid JSON body"}`))
		return
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid JSON body"}`))
		return
	}

	if c, err := r.Cookie(middleware.LauncherDashboardCookieName); err == nil {
		h.sessions.Revoke(c.Value)
	}
	middleware.ClearLauncherDashboardSessionCookie(w, r, h.secureCookie)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func (h *launcherAuthHandlers) handleStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	initialized, initErr := h.isStoreInitialized(r.Context())
	if initErr != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		writeErrorf(w, "%v", initErr)
		return
	}
	resp := launcherAuthStatusResponse{
		Authenticated: h.isAuthenticated(r),
		Initialized:   initialized,
	}
	enc, err := json.Marshal(resp)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		writeErrorf(w, "marshal response failed: %v", err)
		return
	}
	_, _ = w.Write(enc)
}

// setupTokenMatches validates the local one-time bootstrap credential.
// configured=false means no bootstrap credential is available, so initial
// setup must fail closed.
func (h *launcherAuthHandlers) setupTokenMatches(r *http.Request, bodyToken string) (ok, configured bool) {
	if h.setupToken == "" {
		return false, false
	}
	provided := strings.TrimSpace(r.Header.Get("X-PicoClaw-Setup-Token"))
	if provided == "" {
		provided = strings.TrimSpace(bodyToken)
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(h.setupToken)) == 1, true
}

// handleSetup sets or changes the dashboard password.
//
// Rules:
//   - If the store has no password yet, the caller must present the local
//     one-time setup bootstrap token (header X-PicoClaw-Setup-Token or JSON
//     field bootstrap_token). Storage initialization is atomic: if another
//     request already set a password, this request returns 409.
//   - If a password is already set, the caller must hold a valid session
//     cookie (change-password flow). A successful change revokes all existing
//     dashboard sessions, requiring fresh logins.
func (h *launcherAuthHandlers) handleSetup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if launcherSetupCrossSite(r) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"cross-site setup request rejected"}`))
		return
	}

	ip := clientIPForLimiter(r, h.clientIPResolver)
	if !h.loginLimit.allow(ip) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"too many setup attempts"}`))
		return
	}

	if h.store == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		if h.storeErr != nil {
			writeErrorf(w, "password store unavailable: %v", h.storeErr)
		} else {
			_, _ = w.Write([]byte(`{"error":"password store not configured"}`))
		}
		return
	}

	initialized, initErr := h.isStoreInitialized(r.Context())
	if initErr != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		writeErrorf(w, "%v", initErr)
		return
	}

	// If already initialized, require an active session (change-password flow).
	if initialized && !h.isAuthenticated(r) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"must be authenticated to change password"}`))
		return
	}

	var body launcherAuthSetupBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid JSON"}`))
		return
	}

	if !initialized {
		ok, configured := h.setupTokenMatches(r, body.BootstrapToken)
		if !configured {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":"initial setup token is not configured"}`))
			return
		}
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid setup token"}`))
			return
		}
	} else {
		currentPW := strings.TrimSpace(body.CurrentPassword)
		if currentPW == "" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"current password is required and must be valid"}`))
			return
		}
		ok, err := h.store.VerifyPassword(r.Context(), currentPW)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			writeErrorf(w, "password verification failed: %v", err)
			return
		}
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"current password is required and must be valid"}`))
			return
		}
	}

	pw := strings.TrimSpace(body.Password)
	if pw == "" {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"password must not be empty"}`))
		return
	}
	if pw != strings.TrimSpace(body.Confirm) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"passwords do not match"}`))
		return
	}
	if len([]rune(pw)) < 8 {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"password must be at least 8 characters"}`))
		return
	}

	if initialized {
		if err := h.store.SetPassword(r.Context(), pw); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			writeErrorf(w, "failed to save password: %v", err)
			return
		}
		// Password change invalidates every old session, including the caller's.
		h.sessions.RevokeAll()
		middleware.ClearLauncherDashboardSessionCookie(w, r, h.secureCookie)
	} else {
		created, err := h.store.InitializePassword(r.Context(), pw)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			writeErrorf(w, "failed to save password: %v", err)
			return
		}
		if !created {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"password has already been set"}`))
			return
		}
		if h.onSetupComplete != nil {
			h.onSetupComplete()
		}
	}

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

// writeErrorf writes a JSON error response with a formatted message.
// json.Marshal is used to safely escape the message string.
func writeErrorf(w http.ResponseWriter, format string, args ...any) {
	msg, _ := json.Marshal(fmt.Sprintf(format, args...))
	_, _ = w.Write([]byte(`{"error":` + string(msg) + `}`))
}
