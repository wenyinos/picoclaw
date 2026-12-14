package bus

import "strings"

// IsPrivateChatType reports whether a chat type is explicitly a one-to-one
// private conversation. Unknown, empty, group and public types fail closed.
func IsPrivateChatType(chatType string) bool {
	switch strings.ToLower(strings.TrimSpace(chatType)) {
	case "direct", "private":
		return true
	default:
		return false
	}
}
