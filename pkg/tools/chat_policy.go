package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/sipeed/picoclaw/pkg/constants"
)

// chatKindPolicy is a host-trusted allowlist for tools that must not run in
// group or public conversations. Group and public are always denied; the
// allowlist only controls whether private execution is enabled.
type chatKindPolicy struct {
	allowPrivate bool
}

func newChatKindPolicy(kinds []string) (chatKindPolicy, error) {
	if kinds == nil {
		return chatKindPolicy{allowPrivate: true}, nil
	}
	policy := chatKindPolicy{}
	for _, raw := range kinds {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "private":
			policy.allowPrivate = true
		case "group", "public":
			return chatKindPolicy{}, fmt.Errorf("unsupported chat kind: %q", raw)
		default:
			return chatKindPolicy{}, fmt.Errorf("unsupported chat kind: %q", raw)
		}
	}
	return policy, nil
}

// allows reports whether the current tool call may run. Missing chat kind is
// treated as public for remote channels and private only for genuinely local
// calls with no channel context.
func (p chatKindPolicy) allows(ctx context.Context) bool {
	kind := strings.ToLower(strings.TrimSpace(ToolChatKind(ctx)))
	if kind == "" {
		channel := strings.ToLower(strings.TrimSpace(ToolChannel(ctx)))
		if channel == "" && strings.TrimSpace(ToolChatID(ctx)) == "" {
			kind = "private"
		} else if constants.IsInternalChannel(channel) {
			kind = "private"
		} else {
			kind = "public"
		}
	}
	if kind == "group" || kind == "public" {
		return false
	}
	return kind == "private" && p.allowPrivate
}
