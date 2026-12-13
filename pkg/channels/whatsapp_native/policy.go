package whatsapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/sipeed/picoclaw/pkg/fileutil"
)

const whatsappBotMessageMax = 2000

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

// botMessageCache remembers recently sent message IDs so a quoted bot message
// can wake the bot after a restart without hitting the platform.
type botMessageCache struct {
	mu   sync.Mutex
	seen map[string]struct{}
	ring []string
	idx  int
}

func newBotMessageCache(capacity int) *botMessageCache {
	if capacity <= 0 {
		capacity = whatsappBotMessageMax
	}
	return &botMessageCache{
		seen: make(map[string]struct{}, capacity),
		ring: make([]string, capacity),
	}
}

func (c *botMessageCache) Add(id string) {
	if c == nil || strings.TrimSpace(id) == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.seen[id]; ok {
		return
	}
	if old := c.ring[c.idx]; old != "" {
		delete(c.seen, old)
	}
	c.ring[c.idx] = id
	c.idx = (c.idx + 1) % len(c.ring)
	c.seen[id] = struct{}{}
}

func (c *botMessageCache) Has(id string) bool {
	if c == nil || strings.TrimSpace(id) == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.seen[id]
	return ok
}

type botMessageFile struct {
	Messages []string `json:"messages"`
}

func whatsappBotMessageCachePath(storePath string) string {
	return filepath.Join(storePath, "bot-messages.json")
}

// loadBotMessageCache restores the persisted ring in chronological order. A
// missing/corrupt file yields an empty cache rather than failing startup.
func loadBotMessageCache(path string) *botMessageCache {
	cache := newBotMessageCache(whatsappBotMessageMax)
	data, err := os.ReadFile(path)
	if err != nil {
		return cache
	}
	var decoded botMessageFile
	if err := json.Unmarshal(data, &decoded); err != nil {
		return cache
	}
	for _, id := range decoded.Messages {
		cache.Add(id)
	}
	return cache
}

// saveBotMessageCache persists the cache with 0600 permissions. Entries are
// written oldest-to-newest so load order matches the ring.
func (c *botMessageCache) save(path string) error {
	if c == nil || path == "" {
		return nil
	}
	c.mu.Lock()
	ids := make([]string, 0, len(c.seen))
	for i := 0; i < len(c.ring); i++ {
		if id := c.ring[(c.idx+i)%len(c.ring)]; id != "" {
			ids = append(ids, id)
		}
	}
	c.mu.Unlock()

	data, err := json.Marshal(botMessageFile{Messages: ids})
	if err != nil {
		return err
	}
	return fileutil.WriteFileAtomic(path, data, 0o600)
}
