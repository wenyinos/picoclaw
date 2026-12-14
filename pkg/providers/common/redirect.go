package common

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// URLOrigin returns a normalized scheme://host:port origin for credential
// binding. The port is explicit so that default and non-default ports only
// match when they are truly the same origin.
func URLOrigin(u *url.URL) string {
	if u == nil {
		return ""
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if scheme == "" || host == "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		switch scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	if port == "" {
		return scheme + "://" + host
	}
	return scheme + "://" + net.JoinHostPort(host, port)
}

// NewOriginBoundCheckRedirect rejects redirects that leave the credential's
// initial origin, including scheme downgrades from HTTPS to HTTP. Same-origin
// redirects (including custom base URLs) are allowed.
func NewOriginBoundCheckRedirect(initial *url.URL) func(*http.Request, []*http.Request) error {
	origin := URLOrigin(initial)
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("stopped after 10 redirects")
		}
		if origin == "" {
			return fmt.Errorf("redirect refused: invalid initial origin")
		}
		target := URLOrigin(req.URL)
		if target != origin {
			return fmt.Errorf("redirect refused: cross-origin redirect from %s to %s", origin, target)
		}
		return nil
	}
}

// NewOriginBoundCheckRedirectForBase parses baseURL and returns a redirect
// policy bound to its origin. Invalid base URLs reject all redirects.
func NewOriginBoundCheckRedirectForBase(baseURL string) func(*http.Request, []*http.Request) error {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || URLOrigin(parsed) == "" {
		return func(*http.Request, []*http.Request) error {
			return fmt.Errorf("redirect refused: invalid base URL origin")
		}
	}
	return NewOriginBoundCheckRedirect(parsed)
}
