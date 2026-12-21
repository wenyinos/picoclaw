//go:build whatsapp_native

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
