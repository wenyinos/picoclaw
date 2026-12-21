package whatsapp

import "strings"

type whatsappAccessMode string

const (
	whatsappModeSelf     whatsappAccessMode = "self"
	whatsappModeContacts whatsappAccessMode = "contacts"
	whatsappModeOpen     whatsappAccessMode = "open"
)

// parseWhatsAppMode defaults to self so an unset config never broadens access.
func parseWhatsAppMode(value string) whatsappAccessMode {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case string(whatsappModeOpen):
		return whatsappModeOpen
	case string(whatsappModeContacts):
		return whatsappModeContacts
	default:
		return whatsappModeSelf
	}
}

// normalizeWhatsAppContact accepts bare phone numbers, JIDs and "+" prefixed
// numbers and reduces them to the user portion for comparison.
func normalizeWhatsAppContact(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	value = strings.TrimPrefix(value, "+")
	if idx := strings.Index(value, "@"); idx >= 0 {
		value = value[:idx]
	}
	return value
}

func whatsappContactSet(contacts []string) map[string]struct{} {
	set := make(map[string]struct{}, len(contacts))
	for _, contact := range contacts {
		if normalized := normalizeWhatsAppContact(contact); normalized != "" {
			set[normalized] = struct{}{}
		}
	}
	return set
}

func isWhatsAppSelfChat(chatID, ownID string) bool {
	chat := normalizeWhatsAppContact(chatID)
	own := normalizeWhatsAppContact(ownID)
	return chat != "" && own != "" && chat == own
}

// isWhatsAppLIDSelfChat reports whether chatID is the account's own LID
// (privacy-preserving) self-chat. WhatsApp does not reliably apply message
// edits in this chat, so callers must send a new message instead.
func isWhatsAppLIDSelfChat(chatID, ownLID string) bool {
	chat := strings.TrimSpace(strings.ToLower(chatID))
	if !strings.HasSuffix(chat, "@lid") {
		return false
	}
	lid := normalizeLIDUser(ownLID)
	return lid != "" && normalizeLIDUser(chat) == lid
}

func normalizeLIDUser(value string) string {
	user := normalizeWhatsAppContact(value)
	if idx := strings.Index(user, ":"); idx >= 0 {
		user = user[:idx]
	}
	return user
}

func isWhatsAppContact(contacts map[string]struct{}, senderID string) bool {
	if len(contacts) == 0 {
		return false
	}
	_, ok := contacts[normalizeWhatsAppContact(senderID)]
	return ok
}

// whatsappAccessAllowed implements the self|contacts|open matrix. Group access
// is only granted in open mode and only for an actual mention or a quote of a
// remembered bot message.
func whatsappAccessAllowed(
	mode whatsappAccessMode,
	contacts map[string]struct{},
	isGroup bool,
	selfChat bool,
	senderID string,
	mentioned bool,
) bool {
	switch mode {
	case whatsappModeOpen:
		if isGroup {
			return mentioned
		}
		return true
	case whatsappModeContacts:
		if isGroup {
			return false
		}
		return selfChat || isWhatsAppContact(contacts, senderID)
	default: // self
		return !isGroup && selfChat
	}
}
