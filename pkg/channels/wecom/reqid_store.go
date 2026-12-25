package wecom

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
)

type wecomRoute struct {
	ReqID     string    `json:"req_id"`
	ChatID    string    `json:"chat_id"`
	ChatType  uint32    `json:"chat_type"`
	ExpiresAt time.Time `json:"expires_at"`
}

type reqIDStore struct {
	mu     sync.Mutex
	path   string
	routes map[string]wecomRoute
}

func newReqIDStore(path string) *reqIDStore {
	if path == "" {
		path = defaultReqIDStorePath()
	}
	s := &reqIDStore{
		path:   path,
		routes: make(map[string]wecomRoute),
	}
	_ = s.load()
	return s
}

func defaultReqIDStorePath() string {
	return defaultReqIDStorePathFor("")
}

func defaultReqIDStorePathFor(channelName string) string {
	filename := "reqid-store.json"
	tempFilename := "picoclaw-wecom-reqid-store.json"
	trimmed := strings.TrimSpace(channelName)
	if trimmed != "" && trimmed != config.ChannelWeCom {
		sanitized := sanitizeReqIDStoreName(trimmed)
		filename = "reqid-store-" + sanitized + ".json"
		tempFilename = "picoclaw-wecom-reqid-store-" + sanitized + ".json"
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".picoclaw", "wecom", filename)
	}
	return filepath.Join(os.TempDir(), tempFilename)
}

func sanitizeReqIDStoreName(channelName string) string {
	raw := strings.TrimSpace(channelName)
	if raw == "" {
		return ""
	}
	changed := false
	sanitized := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		changed = true
		return '_'
	}, raw)
	sanitized = strings.Trim(sanitized, "_")
	if sanitized == "" || changed {
		sum := sha256.Sum256([]byte(raw))
		suffix := hex.EncodeToString(sum[:4])
		if sanitized == "" {
			return suffix
		}
		return sanitized + "-" + suffix
	}
	return sanitized
}

const wecomMaxRoutes = 2048

func (s *reqIDStore) Put(chatID, reqID string, chatType uint32, ttl time.Duration) error {
	if reqID == "" || chatID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.deleteExpiredLocked(now)
	if _, exists := s.routes[chatID]; !exists && len(s.routes) >= wecomMaxRoutes {
		var oldestKey string
		var oldestExpiry time.Time
		for k, r := range s.routes {
			if oldestKey == "" || r.ExpiresAt.Before(oldestExpiry) {
				oldestKey = k
				oldestExpiry = r.ExpiresAt
			}
		}
		if oldestKey != "" {
			delete(s.routes, oldestKey)
		}
	}
	s.routes[chatID] = wecomRoute{
		ReqID:     reqID,
		ChatID:    chatID,
		ChatType:  chatType,
		ExpiresAt: now.Add(ttl),
	}
	return s.saveLocked()
}

func (s *reqIDStore) Get(chatID string) (wecomRoute, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleteExpiredLocked(time.Now())
	route, ok := s.routes[chatID]
	return route, ok
}

func (s *reqIDStore) Delete(chatID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.routes, chatID)
	return s.saveLocked()
}

func (s *reqIDStore) load() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}

	var routes map[string]wecomRoute
	if err := json.Unmarshal(data, &routes); err != nil {
		return err
	}
	s.routes = routes
	s.deleteExpiredLocked(time.Now())
	return nil
}

func (s *reqIDStore) deleteExpiredLocked(now time.Time) {
	for chatID, route := range s.routes {
		if !route.ExpiresAt.IsZero() && now.After(route.ExpiresAt) {
			delete(s.routes, chatID)
		}
	}
}

func (s *reqIDStore) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.routes, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, data, 0o600)
}
