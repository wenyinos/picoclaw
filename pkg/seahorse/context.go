package seahorse

import (
	"context"
	"strings"
)

type sessionKeyCtxKey struct{}

// WithSessionKey attaches a trusted session key to ctx so async compaction
// callbacks can resolve the owning agent and session.
func WithSessionKey(ctx context.Context, sessionKey string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmed := strings.TrimSpace(sessionKey)
	if trimmed == "" {
		return ctx
	}
	return context.WithValue(ctx, sessionKeyCtxKey{}, trimmed)
}

// SessionKeyFromContext extracts the trusted session key stored by WithSessionKey.
func SessionKeyFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	value, _ := ctx.Value(sessionKeyCtxKey{}).(string)
	return value
}
