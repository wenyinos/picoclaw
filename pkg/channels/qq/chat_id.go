package qq

import (
	"fmt"
	"strings"
)

// normalizeOutboundChatID converts a session-scoped chat identifier back to
// the raw OpenID the QQ Bot API expects. Session scope values use
// "group:<id>" / "direct:<id>" (and are lowercased), while the transport
// endpoints only accept the bare group_openid/member_openid. Passing the
// scoped form through made QQ reject sends with "group_id无效".
func normalizeOutboundChatID(raw string) (chatID, kindHint string, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", fmt.Errorf("empty chat id")
	}

	lower := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(lower, "group:"):
		chatID = strings.TrimSpace(raw[len("group:"):])
		kindHint = "group"
	case strings.HasPrefix(lower, "direct:"):
		chatID = strings.TrimSpace(raw[len("direct:"):])
		kindHint = "direct"
	default:
		chatID = raw
	}

	if chatID == "" {
		return "", "", fmt.Errorf("empty chat id after removing scope prefix")
	}
	return chatID, kindHint, nil
}

func normalizeChatKind(chatType string) string {
	switch strings.ToLower(strings.TrimSpace(chatType)) {
	case "group":
		return "group"
	case "direct", "private":
		return "direct"
	default:
		return ""
	}
}
