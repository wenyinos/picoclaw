package middleware

import (
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// CSRFConfig controls cross-origin and content-type enforcement for state-changing requests.
type CSRFConfig struct {
	TrustedProxyCIDRs []string
}

// CSRFProtection enforces Sec-Fetch-Site, Origin/Host matching, and JSON
// Content-Type checks for mutating requests and the Pico WebSocket upgrade.
func CSRFProtection(cfg CSRFConfig, next http.Handler) (http.Handler, error) {
	resolver, err := NewClientIPResolver(cfg.TrustedProxyCIDRs)
	if err != nil {
		return nil, err
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isWS := r.URL.Path == "/pico/ws"
		isMutating := isMutatingMethod(r.Method)
		if !isMutating && !isWS {
			next.ServeHTTP(w, r)
			return
		}

		// Rule 1: reject cross-site Fetch Metadata requests.
		if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
			rejectCSRF(w, r, "cross-site request rejected")
			return
		}

		// Rule 2: if Origin is present, it must be http/https and match the target host:port.
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
			targetHost := effectiveTargetHost(r, resolver)
			if !originMatchesTargetHost(origin, targetHost, r.TLS != nil, resolver, r) {
				rejectCSRF(w, r, "cross-site request rejected")
				return
			}
		}

		// Rule 3: require application/json on mutating /api/ requests (except skills import multipart).
		if isMutating && strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/skills/import" {
			ct := strings.TrimSpace(r.Header.Get("Content-Type"))
			mediaType, _, err := mime.ParseMediaType(ct)
			if err != nil || !strings.EqualFold(mediaType, "application/json") {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnsupportedMediaType)
				_, _ = w.Write([]byte(`{"error":"Content-Type must be application/json"}`))
				return
			}
		}

		next.ServeHTTP(w, r)
	}), nil
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func effectiveTargetHost(r *http.Request, resolver *ClientIPResolver) string {
	if resolver != nil && resolver.IsTrustedPeer(r) {
		if xfh := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); xfh != "" {
			if i := strings.IndexByte(xfh, ','); i >= 0 {
				xfh = xfh[:i]
			}
			if h := strings.TrimSpace(xfh); h != "" {
				return h
			}
		}
	}
	return strings.TrimSpace(r.Host)
}

func originMatchesTargetHost(origin, targetHost string, isTLS bool, resolver *ClientIPResolver, r *http.Request) bool {
	if targetHost == "" || strings.ContainsAny(origin, " \t\r\n") {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}

	originHostPort := normalizeHostPort(u.Host, scheme)
	targetScheme := "http"
	if isTLS || requestIsHTTPS(r, resolver) {
		targetScheme = "https"
	}
	targetHostPort := normalizeHostPort(targetHost, targetScheme)
	if originHostPort == "" || targetHostPort == "" {
		return false
	}
	return strings.EqualFold(originHostPort, targetHostPort)
}

func normalizeHostPort(rawHost, scheme string) string {
	rawHost = strings.TrimSpace(rawHost)
	if rawHost == "" {
		return ""
	}
	host, port, err := net.SplitHostPort(rawHost)
	if err != nil {
		// No explicit port (bare hostname, IPv4, or bracketed IPv6).
		host = strings.TrimPrefix(strings.TrimSuffix(rawHost, "]"), "[")
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	if host == "" {
		return ""
	}
	return net.JoinHostPort(strings.ToLower(host), port)
}

func rejectCSRF(w http.ResponseWriter, r *http.Request, msg string) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"` + msg + `"}`))
		return
	}
	http.Error(w, msg, http.StatusForbidden)
}
