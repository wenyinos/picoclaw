package matrix

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	picoclaw "github.com/sipeed/picoclaw/pkg"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
)

// resolveSyncStorePath picks the sync-token state file. An explicit
// sync_store_path wins; otherwise it lives in the workspace so the token
// survives restarts without touching the system temp directory.
func resolveSyncStorePath(cfg *config.MatrixSettings) string {
	if path := strings.TrimSpace(cfg.SyncStorePath); path != "" {
		return path
	}
	return filepath.Join(config.GetHome(), picoclaw.WorkspaceName, "matrix-sync.json")
}

func (c *MatrixChannel) loadSince() {
	if c.syncStorePath == "" {
		return
	}
	data, err := os.ReadFile(c.syncStorePath)
	if err != nil {
		if !os.IsNotExist(err) {
			logger.WarnCF(componentName, "Failed to read sync store", map[string]any{
				"path":  c.syncStorePath,
				"error": err.Error(),
			})
		}
		return
	}
	var state struct {
		Since string `json:"since"`
	}
	if err := json.Unmarshal(data, &state); err != nil {
		logger.WarnCF(componentName, "Failed to decode sync store", map[string]any{
			"path":  c.syncStorePath,
			"error": err.Error(),
		})
		return
	}
	if state.Since != "" {
		c.setSince(state.Since)
	}
}

func (c *MatrixChannel) saveSince(since string) error {
	if c.syncStorePath == "" || since == "" {
		return nil
	}
	dir := filepath.Dir(c.syncStorePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("matrix: create sync store dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".matrix-sync-*")
	if err != nil {
		return fmt.Errorf("matrix: create sync store temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpPath)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return fmt.Errorf("matrix: chmod sync store: %w", err)
	}
	payload, err := json.Marshal(map[string]string{"since": since})
	if err != nil {
		cleanup()
		return fmt.Errorf("matrix: encode sync store: %w", err)
	}
	if _, err := tmp.Write(payload); err != nil {
		cleanup()
		return fmt.Errorf("matrix: write sync store: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("matrix: close sync store: %w", err)
	}
	if err := os.Rename(tmpPath, c.syncStorePath); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("matrix: replace sync store: %w", err)
	}
	return nil
}

// matrixStreamer edits a single message with throttling. The first Update
// creates the message so BeginStream itself performs no network I/O.
type matrixStreamer struct {
	ch        *MatrixChannel
	chatID    string
	roomID    string
	thread    string
	throttle  time.Duration
	minGrowth int

	mu      sync.Mutex
	eventID string
	lastLen int
	lastAt  time.Time
	failed  bool
}

func (c *MatrixChannel) BeginStream(ctx context.Context, chatID string) (channels.Streamer, error) {
	roomID, threadRoot := splitChatID(chatID)
	if roomID == "" {
		return nil, fmt.Errorf("matrix: chat id is empty: %w", channels.ErrSendFailed)
	}
	return &matrixStreamer{
		ch:        c,
		chatID:    chatID,
		roomID:    roomID,
		thread:    threadRoot,
		throttle:  time.Second,
		minGrowth: 30,
	}, nil
}

func (s *matrixStreamer) Update(ctx context.Context, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if strings.TrimSpace(content) == "" {
		return nil
	}
	if s.eventID == "" {
		eventID, err := s.ch.sendTextEvent(ctx, s.roomID, s.thread, "", content)
		if err != nil {
			s.failed = true
			return err
		}
		s.ch.recordSentEvent(eventID)
		s.eventID = eventID
		s.lastLen = len(content)
		s.lastAt = time.Now()
		return nil
	}
	if s.failed {
		return fmt.Errorf("matrix: streaming disabled after previous edit failure")
	}

	now := time.Now()
	growth := len(content) - s.lastLen
	if now.Sub(s.lastAt) < s.throttle && growth < s.minGrowth {
		return nil
	}

	if err := s.ch.EditMessage(ctx, s.chatID, s.eventID, content); err != nil {
		s.failed = true
		return err
	}
	s.lastLen = len(content)
	s.lastAt = now
	return nil
}

func (s *matrixStreamer) Finalize(ctx context.Context, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.eventID == "" {
		eventID, err := s.ch.sendTextEvent(ctx, s.roomID, s.thread, "", content)
		if err != nil {
			return err
		}
		s.ch.recordSentEvent(eventID)
		s.eventID = eventID
		return nil
	}
	if strings.TrimSpace(content) == "" {
		return nil
	}
	if err := s.ch.EditMessage(ctx, s.chatID, s.eventID, content); err != nil {
		s.failed = true
		return err
	}
	return nil
}

func (s *matrixStreamer) Cancel(_ context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.eventID == "" {
		return
	}
	if err := s.ch.redactEvent(context.Background(), s.roomID, s.eventID, "stream cancelled"); err != nil {
		logger.DebugCF(componentName, "Failed to redact cancelled stream message", map[string]any{
			"event_id": s.eventID,
			"error":    err.Error(),
		})
	}
	s.eventID = ""
}
