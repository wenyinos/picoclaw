package api

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/web/backend/middleware"
)

const (
	loginAttemptsPerIP = 10
	loginAttemptWindow = time.Minute
	logoutBodyMaxBytes = 4096
	// loginLimiterMaxBuckets bounds limiter memory against spoofed or highly
	// distributed client identities.
	loginLimiterMaxBuckets = 4096
	loginLimiterCleanupGap = time.Minute
)

// loginRateLimiter limits POST /api/auth/login attempts per client identity per minute.
type loginRateLimiter struct {
	mu          sync.Mutex
	now         func() time.Time
	byIP        map[string][]time.Time
	lastCleanup time.Time
}

func newLoginRateLimiter() *loginRateLimiter {
	return &loginRateLimiter{
		now:  time.Now,
		byIP: make(map[string][]time.Time),
	}
}

// allow reserves a slot for this request; false means rate limit exceeded.
func (l *loginRateLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	cutoff := now.Add(-loginAttemptWindow)

	// Periodically drop expired buckets globally, and always prune before
	// growth reaches the hard bucket cap.
	if l.lastCleanup.IsZero() ||
		now.Sub(l.lastCleanup) >= loginLimiterCleanupGap ||
		len(l.byIP) >= loginLimiterMaxBuckets {
		l.pruneExpiredLocked(cutoff)
		l.lastCleanup = now
	}

	times := l.byIP[ip]
	var kept []time.Time
	for _, ts := range times {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= loginAttemptsPerIP {
		l.byIP[ip] = kept
		return false
	}
	if len(kept) == 0 {
		if _, exists := l.byIP[ip]; !exists && len(l.byIP) >= loginLimiterMaxBuckets {
			l.evictOldestBucketLocked()
		}
	}
	kept = append(kept, now)
	l.byIP[ip] = kept
	return true
}

func (l *loginRateLimiter) pruneExpiredLocked(cutoff time.Time) {
	for key, times := range l.byIP {
		var kept []time.Time
		for _, ts := range times {
			if ts.After(cutoff) {
				kept = append(kept, ts)
			}
		}
		if len(kept) == 0 {
			delete(l.byIP, key)
			continue
		}
		l.byIP[key] = kept
	}
}

func (l *loginRateLimiter) evictOldestBucketLocked() {
	var oldestKey string
	var oldestTime time.Time
	first := true
	for key, times := range l.byIP {
		if len(times) == 0 {
			delete(l.byIP, key)
			continue
		}
		// Buckets are bounded per key; compare the newest entry so active
		// attempts are preserved and stale buckets are evicted first.
		latest := times[len(times)-1]
		if first || latest.Before(oldestTime) {
			oldestKey = key
			oldestTime = latest
			first = false
		}
	}
	if !first {
		delete(l.byIP, oldestKey)
	}
}

func clientIPForLimiter(r *http.Request, resolver *middleware.ClientIPResolver) string {
	if resolver != nil {
		if ip := resolver.ClientIP(r); ip != nil {
			return ip.String()
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return strings.TrimSpace(r.RemoteAddr)
	}
	return host
}
