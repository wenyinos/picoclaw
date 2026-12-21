package utils

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type SafeHTTPClientOptions struct {
	ProxyURL             string
	Timeout              time.Duration
	PrivateHostWhitelist []string
	AllowPrivateHosts    func() bool
	MaxRedirects         int
}

type PrivateHostWhitelist struct {
	exact map[string]struct{}
	cidrs []*net.IPNet
}

type allowedFirstHopHostKey struct{}

func NewPrivateHostWhitelist(entries []string) (*PrivateHostWhitelist, error) {
	if len(entries) == 0 {
		return nil, nil
	}

	whitelist := &PrivateHostWhitelist{
		exact: make(map[string]struct{}),
		cidrs: make([]*net.IPNet, 0, len(entries)),
	}
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if ip := net.ParseIP(entry); ip != nil {
			whitelist.exact[normalizeWhitelistIP(ip).String()] = struct{}{}
			continue
		}
		_, network, err := net.ParseCIDR(entry)
		if err != nil {
			return nil, fmt.Errorf("invalid entry %q: expected IP or CIDR", entry)
		}
		whitelist.cidrs = append(whitelist.cidrs, network)
	}

	if len(whitelist.exact) == 0 && len(whitelist.cidrs) == 0 {
		return nil, nil
	}
	return whitelist, nil
}

func (w *PrivateHostWhitelist) Contains(ip net.IP) bool {
	if w == nil || ip == nil {
		return false
	}

	normalized := normalizeWhitelistIP(ip)
	if _, ok := w.exact[normalized.String()]; ok {
		return true
	}
	for _, network := range w.cidrs {
		if network.Contains(normalized) {
			return true
		}
	}
	return false
}

var lookupIPAddrFunc = func(ctx context.Context, host string) ([]net.IPAddr, error) {
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}

type safeProxyGuardRoundTripper struct {
	base              http.RoundTripper
	whitelist         *PrivateHostWhitelist
	allowPrivateHosts func() bool
}

func (rt *safeProxyGuardRoundTripper) Unwrap() http.RoundTripper {
	if rt == nil {
		return nil
	}
	return rt.base
}

func (rt *safeProxyGuardRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if rt == nil || rt.base == nil {
		return nil, fmt.Errorf("nil base round tripper")
	}
	if req != nil && (rt.allowPrivateHosts == nil || !rt.allowPrivateHosts()) {
		if transport := unwrapTransport(rt.base); transport != nil && transport.Proxy != nil {
			proxyURL, err := transport.Proxy(req)
			if err != nil {
				return nil, fmt.Errorf("failed to resolve proxy for %s: %w", req.URL.String(), err)
			}
			if proxyURL != nil {
				if err := ValidateSafeHTTPURLWithDNS(
					req.Context(),
					req.URL.String(),
					rt.whitelist,
					rt.allowPrivateHosts,
				); err != nil {
					return nil, err
				}
			}
		}
	}
	return rt.base.RoundTrip(req)
}

func CreateSafeHTTPClient(opts SafeHTTPClientOptions) (*http.Client, error) {
	client, err := CreateHTTPClient(opts.ProxyURL, opts.Timeout)
	if err != nil {
		return nil, err
	}

	whitelist, err := NewPrivateHostWhitelist(opts.PrivateHostWhitelist)
	if err != nil {
		return nil, err
	}

	transport, ok := client.Transport.(*http.Transport)
	if ok {
		dialer := &net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}
		transport.DialContext = NewSafeDialContext(dialer, whitelist, opts.AllowPrivateHosts)
		client.Transport = &safeProxyGuardRoundTripper{
			base:              transport,
			whitelist:         whitelist,
			allowPrivateHosts: opts.AllowPrivateHosts,
		}
	}

	maxRedirects := opts.MaxRedirects
	if maxRedirects <= 0 {
		maxRedirects = 10
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return fmt.Errorf("stopped after %d redirects", maxRedirects)
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return fmt.Errorf("only http/https redirect targets are allowed")
		}
		*req = *req.WithContext(context.WithValue(req.Context(), allowedFirstHopHostKey{}, ""))
		if IsObviousPrivateHost(req.URL.Hostname(), whitelist, opts.AllowPrivateHosts) {
			return fmt.Errorf("redirect target is private or local network host")
		}
		if tr := unwrapTransport(client.Transport); tr != nil && tr.Proxy != nil {
			proxyURL, proxyErr := tr.Proxy(req)
			if proxyErr != nil {
				return fmt.Errorf("failed to resolve proxy for redirect target: %w", proxyErr)
			}
			if proxyURL != nil {
				if err := ValidateSafeHTTPURLWithDNS(
					req.Context(),
					req.URL.String(),
					whitelist,
					opts.AllowPrivateHosts,
				); err != nil {
					return fmt.Errorf("redirect target rejected: %w", err)
				}
			}
		}
		AllowConfiguredProxyFirstHop(req, client.Transport)
		return nil
	}

	return client, nil
}

func ValidateSafeHTTPURL(urlStr string, whitelist *PrivateHostWhitelist, allowPrivateHosts func() bool) error {
	parsedURL, err := url.Parse(urlStr)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return fmt.Errorf("only http/https URLs are allowed")
	}
	if parsedURL.Host == "" {
		return fmt.Errorf("missing domain in URL")
	}
	if IsObviousPrivateHost(parsedURL.Hostname(), whitelist, allowPrivateHosts) {
		return fmt.Errorf("fetching private or local network hosts is not allowed")
	}
	return nil
}

// ValidateSafeHTTPURLWithDNS validates the URL scheme, obvious private hosts,
// and resolves domain names so proxied requests cannot bypass DialContext checks
// via DNS names pointing to private or restricted addresses.
func ValidateSafeHTTPURLWithDNS(
	ctx context.Context,
	rawURL string,
	whitelist *PrivateHostWhitelist,
	allowPrivateHosts func() bool,
) error {
	if err := ValidateSafeHTTPURL(rawURL, whitelist, allowPrivateHosts); err != nil {
		return err
	}
	if allowPrivateHosts != nil && allowPrivateHosts() {
		return nil
	}
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	host := normalizeAllowedFirstHopHost(parsedURL.Hostname())
	if net.ParseIP(host) != nil {
		return nil
	}
	ipAddrs, err := lookupIPAddrFunc(ctx, host)
	if err != nil {
		return fmt.Errorf("failed to resolve %s: %w", host, err)
	}
	if len(ipAddrs) == 0 {
		return fmt.Errorf("failed to resolve %s: no addresses returned", host)
	}
	for _, ipAddr := range ipAddrs {
		if shouldBlockPrivateIP(ipAddr.IP, whitelist) {
			return fmt.Errorf(
				"fetching private or local network hosts is not allowed: %s resolved to %s",
				host,
				ipAddr.IP.String(),
			)
		}
	}
	return nil
}

func NewSafeDialContext(
	dialer *net.Dialer,
	whitelist *PrivateHostWhitelist,
	allowPrivateHosts func() bool,
) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		if allowPrivateHosts != nil && allowPrivateHosts() {
			return dialer.DialContext(ctx, network, address)
		}

		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, fmt.Errorf("invalid target address %q: %w", address, err)
		}
		if host == "" {
			return nil, fmt.Errorf("empty target host")
		}
		if isAllowedFirstHopHost(ctx, host) {
			return dialer.DialContext(ctx, network, address)
		}

		if ip := net.ParseIP(host); ip != nil {
			if shouldBlockPrivateIP(ip, whitelist) {
				return nil, fmt.Errorf("blocked private or local target: %s", host)
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		}

		ipAddrs, err := lookupIPAddrFunc(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve %s: %w", host, err)
		}

		attempted := 0
		var lastErr error
		for _, ipAddr := range ipAddrs {
			if shouldBlockPrivateIP(ipAddr.IP, whitelist) {
				continue
			}
			attempted++
			conn, err := dialer.DialContext(
				ctx,
				network,
				net.JoinHostPort(ipAddr.IP.String(), port),
			)
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}

		if attempted == 0 {
			return nil, fmt.Errorf(
				"all resolved addresses for %s are private, restricted, or not whitelisted",
				host,
			)
		}
		if lastErr != nil {
			return nil, fmt.Errorf(
				"failed connecting to public addresses for %s: %w",
				host,
				lastErr,
			)
		}
		return nil, fmt.Errorf("failed connecting to public addresses for %s", host)
	}
}

func unwrapTransport(rt http.RoundTripper) *http.Transport {
	for rt != nil {
		if tr, ok := rt.(*http.Transport); ok {
			return tr
		}
		u, ok := rt.(interface{ Unwrap() http.RoundTripper })
		if !ok {
			return nil
		}
		next := u.Unwrap()
		if next == rt {
			return nil
		}
		rt = next
	}
	return nil
}

func AllowConfiguredProxyFirstHop(req *http.Request, rt http.RoundTripper) {
	if req == nil {
		return
	}

	transport := unwrapTransport(rt)
	if transport == nil || transport.Proxy == nil {
		return
	}

	proxyURL, err := transport.Proxy(req)
	if err != nil || proxyURL == nil {
		return
	}

	host := normalizeAllowedFirstHopHost(proxyURL.Hostname())
	if host == "" {
		return
	}

	*req = *req.WithContext(context.WithValue(
		req.Context(),
		allowedFirstHopHostKey{},
		host,
	))
}

func IsObviousPrivateHost(
	host string,
	whitelist *PrivateHostWhitelist,
	allowPrivateHosts func() bool,
) bool {
	if allowPrivateHosts != nil && allowPrivateHosts() {
		return false
	}

	h := strings.ToLower(strings.TrimSpace(host))
	h = strings.TrimSuffix(h, ".")
	if h == "" {
		return true
	}

	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}

	if ip := net.ParseIP(h); ip != nil {
		return shouldBlockPrivateIP(ip, whitelist)
	}

	return false
}

func IsPrivateOrRestrictedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}

	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}

	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 10 ||
			ip4[0] == 127 ||
			ip4[0] == 0 ||
			(ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31) ||
			(ip4[0] == 192 && ip4[1] == 168) ||
			(ip4[0] == 169 && ip4[1] == 254) ||
			(ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127) ||
			(ip4[0] == 198 && ip4[1] >= 18 && ip4[1] <= 19) ||
			ip4[0] >= 240 {
			return true
		}
		return false
	}

	if len(ip) == net.IPv6len {
		if (ip[0] & 0xfe) == 0xfc {
			return true
		}
		// Deprecated site-local fec0::/10.
		if ip[0] == 0xfe && (ip[1]&0xc0) == 0xc0 {
			return true
		}
		// Discard-only 100::/64 (RFC 6666).
		if ip[0] == 0x01 && ip[1] == 0x00 && ip[2] == 0x00 && ip[3] == 0x00 &&
			ip[4] == 0x00 && ip[5] == 0x00 && ip[6] == 0x00 && ip[7] == 0x00 {
			return true
		}
		// NAT64 well-known prefix 64:ff9b::/96.
		if ip[0] == 0x00 && ip[1] == 0x64 && ip[2] == 0xff && ip[3] == 0x9b &&
			ip[4] == 0x00 && ip[5] == 0x00 && ip[6] == 0x00 && ip[7] == 0x00 &&
			ip[8] == 0x00 && ip[9] == 0x00 && ip[10] == 0x00 && ip[11] == 0x00 {
			embedded := net.IPv4(ip[12], ip[13], ip[14], ip[15])
			return IsPrivateOrRestrictedIP(embedded)
		}
		// Deprecated IPv4-compatible IPv6 ::/96 (excluding ::).
		if ip[0] == 0x00 && ip[1] == 0x00 && ip[2] == 0x00 && ip[3] == 0x00 &&
			ip[4] == 0x00 && ip[5] == 0x00 && ip[6] == 0x00 && ip[7] == 0x00 &&
			ip[8] == 0x00 && ip[9] == 0x00 && ip[10] == 0x00 && ip[11] == 0x00 &&
			(ip[12] != 0x00 || ip[13] != 0x00 || ip[14] != 0x00 || ip[15] != 0x00) {
			return true
		}
		if ip[0] == 0x20 && ip[1] == 0x02 {
			embedded := net.IPv4(ip[2], ip[3], ip[4], ip[5])
			return IsPrivateOrRestrictedIP(embedded)
		}
		if ip[0] == 0x20 && ip[1] == 0x01 && ip[2] == 0x00 && ip[3] == 0x00 {
			client := net.IPv4(ip[12]^0xff, ip[13]^0xff, ip[14]^0xff, ip[15]^0xff)
			return IsPrivateOrRestrictedIP(client)
		}
		// ISATAP interface identifiers embed an IPv4 address behind either
		// 00:00:5e:fe or 02:00:5e:fe.
		if ((ip[8] == 0x00 && ip[9] == 0x00) || (ip[8] == 0x02 && ip[9] == 0x00)) &&
			ip[10] == 0x5e && ip[11] == 0xfe {
			embedded := net.IPv4(ip[12], ip[13], ip[14], ip[15])
			return IsPrivateOrRestrictedIP(embedded)
		}
	}

	return false
}

func isAllowedFirstHopHost(ctx context.Context, host string) bool {
	allowed, ok := ctx.Value(allowedFirstHopHostKey{}).(string)
	if !ok || allowed == "" {
		return false
	}
	return allowed == normalizeAllowedFirstHopHost(host)
}

func normalizeAllowedFirstHopHost(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	return strings.TrimSuffix(host, ".")
}

func normalizeWhitelistIP(ip net.IP) net.IP {
	if ip == nil {
		return nil
	}
	if ip4 := ip.To4(); ip4 != nil {
		return ip4
	}
	return ip
}

func shouldBlockPrivateIP(ip net.IP, whitelist *PrivateHostWhitelist) bool {
	return IsPrivateOrRestrictedIP(ip) && !whitelist.Contains(ip)
}
