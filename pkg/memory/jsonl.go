package memory

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sipeed/picoclaw/pkg/providers"
)

const (
	// numLockShards is the fixed number of mutexes used to serialize
	// per-session access. Using a sharded array instead of a map keeps
	// memory bounded regardless of how many sessions are created over
	// the lifetime of the process — important for a long-running daemon.
	numLockShards = 64

	// maxLineSize is the maximum size of a single JSON line in a .jsonl
	// file. Tool results (read_file, web search, etc.) can be large, so
	// we set a generous limit. The scanner starts at 64 KB and grows
	// only as needed up to this cap.
	maxLineSize = 10 * 1024 * 1024 // 10 MB

	// pendingFlushDelay batches messages written in the same turn into one
	// append+fsync. Chat replies no longer wait for disk I/O; at most this
	// window of messages can be lost on an unclean shutdown.
	pendingFlushDelay = 20 * time.Millisecond

	// maxPendingMessages bounds memory and forces a synchronous flush when
	// a single session produces a burst (for example a long tool loop).
	maxPendingMessages = 256
)

// pendingWrites holds messages accepted but not yet appended to disk.
type pendingWrites struct {
	messages []providers.Message
}

// SessionMeta holds per-session metadata stored in a .meta.json file.
//
// Scope is stored as raw JSON so pkg/memory can stay decoupled from the
// higher-level session package while still preserving structured scope data.
type SessionMeta struct {
	Key       string          `json:"key"`
	Title     string          `json:"title,omitempty"`
	Summary   string          `json:"summary"`
	Skip      int             `json:"skip"`
	Count     int             `json:"count"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
	Scope     json.RawMessage `json:"scope,omitempty"`
	Aliases   []string        `json:"aliases,omitempty"`
}

// JSONLStore implements Store using append-only JSONL files.
//
// Each session is stored as two files:
//
//	{sanitized_key}.jsonl      — one JSON-encoded message per line, append-only
//	{sanitized_key}.meta.json  — session metadata (summary, logical truncation offset)
//
// Messages are never physically deleted from the JSONL file. Instead,
// TruncateHistory records a "skip" offset in the metadata file and
// GetHistory ignores lines before that offset. This keeps all writes
// append-only, which is both fast and crash-safe.
type JSONLStore struct {
	dir   string
	locks [numLockShards]sync.Mutex

	// pending maps a session key to messages accepted by AddMessage but not
	// yet appended. Access to the slice is serialized by the session shard
	// lock; sync.Map only guards the key set.
	pending sync.Map // string -> *pendingWrites

	metaIndexMu      sync.RWMutex
	metaIndexLoaded  bool
	metaIndexModTime time.Time
	aliasToCanonical map[string]string
	directMetaKeys   map[string]struct{}

	flushSignal chan struct{}
	stopCh      chan struct{}
	flushWG     sync.WaitGroup
	closeOnce   sync.Once
	closed      atomic.Bool

	// writeMu drains every addMsg call before Close starts its final flush,
	// so a writer that passed the closed check cannot add a new pending key
	// after flushAll already ranged over the map.
	writeMu sync.RWMutex
}

// NewJSONLStore creates a new JSONL-backed store rooted at dir.
func NewJSONLStore(dir string) (*JSONLStore, error) {
	err := os.MkdirAll(dir, 0o700)
	if err != nil {
		return nil, fmt.Errorf("memory: create directory: %w", err)
	}
	s := &JSONLStore{
		dir:         dir,
		flushSignal: make(chan struct{}, 1),
		stopCh:      make(chan struct{}),
	}
	s.flushWG.Add(1)
	go s.flushLoop()
	registerStore(s)
	return s, nil
}

// storeRegistry tracks live stores so readers (for example the launcher
// session API) can flush a directory before inspecting files directly.
var storeRegistry struct {
	sync.Mutex
	m map[string][]*JSONLStore
}

func registerStore(s *JSONLStore) {
	storeRegistry.Lock()
	defer storeRegistry.Unlock()
	if storeRegistry.m == nil {
		storeRegistry.m = make(map[string][]*JSONLStore)
	}
	storeRegistry.m[s.dir] = append(storeRegistry.m[s.dir], s)
}

func unregisterStore(s *JSONLStore) {
	storeRegistry.Lock()
	defer storeRegistry.Unlock()
	list := storeRegistry.m[s.dir]
	for i, item := range list {
		if item == s {
			storeRegistry.m[s.dir] = append(list[:i], list[i+1:]...)
			break
		}
	}
	if len(storeRegistry.m[s.dir]) == 0 {
		delete(storeRegistry.m, s.dir)
	}
}

// FlushDirectory writes pending messages for every live store rooted at dir.
func FlushDirectory(dir string) {
	storeRegistry.Lock()
	list := append([]*JSONLStore(nil), storeRegistry.m[dir]...)
	storeRegistry.Unlock()
	for _, s := range list {
		s.Flush()
	}
}

// sessionLockIndex maps a session key to its shard index via FNV-1a 32-bit hash.
func sessionLockIndex(key string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(key))
	return h.Sum32() % numLockShards
}

// sessionLock returns a mutex for the given session key.
// Keys are mapped to a fixed pool of shards via FNV hash, so
// memory usage is O(1) regardless of total session count.
func (s *JSONLStore) sessionLock(key string) *sync.Mutex {
	return &s.locks[sessionLockIndex(key)]
}

func (s *JSONLStore) jsonlPath(key string) string {
	return filepath.Join(s.dir, sanitizeKey(key)+".jsonl")
}

func (s *JSONLStore) metaPath(key string) string {
	return filepath.Join(s.dir, sanitizeKey(key)+".meta.json")
}

// sanitizeKey converts a session key to a safe filename component.
// Mirrors pkg/session.sanitizeFilename so that migration paths match.
// Replaces ':' with '_' (session key separator) and '/' and '\' with '_'
// so composite IDs (e.g. Telegram forum "chatID/threadID", Slack "channel/thread_ts")
// do not create subdirectories or break on Windows.
func sanitizeKey(key string) string {
	s := strings.ReplaceAll(key, ":", "_")
	s = strings.ReplaceAll(s, "/", "_")
	s = strings.ReplaceAll(s, "\\", "_")
	return s
}

// ListSessions returns all known session keys by reading .meta.json files.
func (s *JSONLStore) ListSessions() []string {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil
	}
	var keys []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".meta.json") {
			continue
		}
		// Read the meta file to get the original key
		data, err := os.ReadFile(filepath.Join(s.dir, entry.Name()))
		if err != nil {
			continue
		}
		var meta SessionMeta
		if err := json.Unmarshal(data, &meta); err != nil {
			continue
		}
		if meta.Key != "" {
			keys = append(keys, meta.Key)
		}
	}
	// Include sessions whose meta file has not been flushed yet.
	seen := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		seen[key] = struct{}{}
	}
	s.pending.Range(func(key, _ any) bool {
		sessionKey, ok := key.(string)
		if !ok {
			return true
		}
		if _, exists := seen[sessionKey]; !exists {
			keys = append(keys, sessionKey)
		}
		return true
	})
	return keys
}

// SetTitle updates the human-readable title in the session's .meta.json file
// atomically while preserving all other metadata fields.
func (s *JSONLStore) SetTitle(key, title string) error {
	if s == nil {
		return fmt.Errorf("memory: store is nil")
	}
	trimmedKey := strings.TrimSpace(key)
	if trimmedKey == "" {
		return fmt.Errorf("memory: session key is empty")
	}

	mu := s.sessionLock(trimmedKey)
	mu.Lock()
	defer mu.Unlock()

	metaPath := s.metaPath(trimmedKey)
	var meta SessionMeta
	data, err := os.ReadFile(metaPath)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("memory: read session meta: %w", err)
		}
		meta = SessionMeta{
			Key:       trimmedKey,
			CreatedAt: time.Now().UTC(),
		}
	} else if err := json.Unmarshal(data, &meta); err != nil {
		return fmt.Errorf("memory: parse session meta: %w", err)
	}
	if meta.Key == "" {
		meta.Key = trimmedKey
	}
	meta.Title = strings.TrimSpace(title)
	meta.UpdatedAt = time.Now().UTC()

	encoded, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("memory: encode session meta: %w", err)
	}
	tmpPath := metaPath + ".tmp"
	if err := os.WriteFile(tmpPath, encoded, 0o600); err != nil {
		return fmt.Errorf("memory: write temp session meta: %w", err)
	}
	if err := os.Rename(tmpPath, metaPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("memory: replace session meta: %w", err)
	}
	return nil
}

// Close stops the flush worker and writes every queued message to disk.
func (s *JSONLStore) Close() error {
	s.closeOnce.Do(func() {
		s.writeMu.Lock()
		s.closed.Store(true)
		close(s.stopCh)
		s.flushWG.Wait()
		s.flushAll()
		unregisterStore(s)
		s.writeMu.Unlock()
	})
	return nil
}
