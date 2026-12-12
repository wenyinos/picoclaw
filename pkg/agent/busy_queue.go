package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/commands"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/providers"
)

const (
	defaultBusyQueueSize = 10
	// restoredQueueTTL drops stale queued messages after a long downtime
	// instead of replaying them into an unrelated conversation state.
	restoredQueueTTL = 24 * time.Hour
)

type queuedInbound struct {
	Message  bus.InboundMessage `json:"message"`
	QueuedAt time.Time          `json:"queued_at"`
}

type busyQueueFile struct {
	Version  int                        `json:"version"`
	Sessions map[string][]queuedInbound `json:"sessions"`
}

// busyQueue holds plain inbound messages that arrived while a turn was active
// in "queue" mode. It is keyed by session key so conversations stay ordered and
// persists queued messages so a gateway restart does not silently lose them.
type busyQueue struct {
	mu    sync.Mutex
	items map[string][]queuedInbound
	path  string
}

func newBusyQueue(path ...string) *busyQueue {
	q := &busyQueue{items: make(map[string][]queuedInbound)}
	if len(path) > 0 {
		q.path = strings.TrimSpace(path[0])
	}
	return q
}

func (q *busyQueue) push(sessionKey string, msg bus.InboundMessage) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items[sessionKey]) >= defaultBusyQueueSize {
		return false
	}
	q.items[sessionKey] = append(q.items[sessionKey], queuedInbound{
		Message:  msg,
		QueuedAt: time.Now().UTC(),
	})
	q.saveLocked()
	return true
}

func (q *busyQueue) popAll(sessionKey string) []bus.InboundMessage {
	q.mu.Lock()
	defer q.mu.Unlock()
	items := q.items[sessionKey]
	delete(q.items, sessionKey)
	q.saveLocked()
	out := make([]bus.InboundMessage, 0, len(items))
	for _, item := range items {
		out = append(out, item.Message)
	}
	return out
}

func (q *busyQueue) len(sessionKey string) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items[sessionKey])
}

// clear drops persisted entries after a restore pass. Messages that failed to
// republish are logged by the caller; keeping them here would replay them again
// on every restart.
func (q *busyQueue) clear() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.items = make(map[string][]queuedInbound)
	q.saveLocked()
}

// load restores queued messages younger than restoredQueueTTL.
func (q *busyQueue) load() map[string][]bus.InboundMessage {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.path == "" {
		return nil
	}
	data, err := os.ReadFile(q.path)
	if err != nil {
		if !os.IsNotExist(err) {
			logger.WarnCF("agent", "Failed to read pending inbound queue", map[string]any{
				"path":  q.path,
				"error": err.Error(),
			})
		}
		return nil
	}
	var file busyQueueFile
	if err := json.Unmarshal(data, &file); err != nil {
		logger.WarnCF("agent", "Ignoring corrupt pending inbound queue", map[string]any{
			"path":  q.path,
			"error": err.Error(),
		})
		return nil
	}
	cutoff := time.Now().Add(-restoredQueueTTL)
	out := make(map[string][]bus.InboundMessage)
	for sessionKey, items := range file.Sessions {
		for _, item := range items {
			if item.QueuedAt.Before(cutoff) {
				continue
			}
			msg := item.Message
			if msg.Context.Raw == nil {
				msg.Context.Raw = map[string]string{}
			}
			msg.Context.Raw["queue_restored"] = "true"
			out[sessionKey] = append(out[sessionKey], msg)
		}
	}
	return out
}

func (q *busyQueue) saveLocked() {
	if q.path == "" {
		return
	}
	file := busyQueueFile{Version: 1, Sessions: q.items}
	data, err := json.Marshal(file)
	if err != nil {
		return
	}
	dir := filepath.Dir(q.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		logger.WarnCF("agent", "Failed to create pending queue directory", map[string]any{
			"path":  dir,
			"error": err.Error(),
		})
		return
	}
	tmp, err := os.CreateTemp(dir, ".pending-inbound-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return
	}
	if err := tmp.Close(); err != nil {
		return
	}
	if err := os.Rename(tmpName, q.path); err != nil {
		logger.WarnCF("agent", "Failed to persist pending inbound queue", map[string]any{
			"path":  q.path,
			"error": err.Error(),
		})
	}
}

// busyMessageMode resolves the per-channel busy-message policy. Unknown or
// missing channels keep the historical steering behavior.
func (al *AgentLoop) busyMessageMode(channel string) string {
	if al == nil || al.cfg == nil {
		return config.MessageModeSteer
	}
	if bc := al.cfg.Channels.Get(channel); bc != nil {
		return bc.EffectiveMessageMode()
	}
	return config.MessageModeSteer
}

// enqueuePendingInbound stores a message for a later turn. It returns false
// when the queue is full, in which case the caller falls back to steering.
func (al *AgentLoop) enqueuePendingInbound(sessionKey string, msg bus.InboundMessage) bool {
	if al == nil || sessionKey == "" {
		return false
	}
	if al.pendingInbound == nil {
		al.pendingInbound = newBusyQueue()
	}
	return al.pendingInbound.push(sessionKey, msg)
}

// restorePendingInbound republishes messages persisted by a previous process.
func (al *AgentLoop) restorePendingInbound(ctx context.Context) {
	if al == nil || al.pendingInbound == nil {
		return
	}
	restored := al.pendingInbound.load()
	if len(restored) == 0 {
		return
	}
	for sessionKey, items := range restored {
		for _, msg := range items {
			pubCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := al.bus.PublishInbound(pubCtx, msg)
			cancel()
			if err != nil {
				logger.WarnCF("agent", "Failed to restore queued inbound message", map[string]any{
					"channel":     msg.Channel,
					"chat_id":     msg.ChatID,
					"session_key": sessionKey,
					"error":       err.Error(),
				})
				continue
			}
			logger.InfoCF("agent", "Restored queued inbound message", map[string]any{
				"channel":     msg.Channel,
				"chat_id":     msg.ChatID,
				"session_key": sessionKey,
			})
		}
	}
	al.pendingInbound.clear()
}

// drainPendingInbound republishes queued messages after the active turn ends.
// Publishing through the bus preserves the normal routing, history and command
// handling path instead of injecting raw provider messages.
func (al *AgentLoop) drainPendingInbound(sessionKey string) {
	if al == nil || al.pendingInbound == nil {
		return
	}
	items := al.pendingInbound.popAll(sessionKey)
	if len(items) == 0 {
		return
	}
	for _, msg := range items {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := al.bus.PublishInbound(ctx, msg)
		cancel()
		if err != nil {
			logger.WarnCF("agent", "Failed to release queued inbound message", map[string]any{
				"channel":     msg.Channel,
				"chat_id":     msg.ChatID,
				"session_key": sessionKey,
				"error":       err.Error(),
			})
			continue
		}
		logger.InfoCF("agent", "Released queued inbound message", map[string]any{
			"channel":     msg.Channel,
			"chat_id":     msg.ChatID,
			"session_key": sessionKey,
		})
	}
}

// isBusyQueueEligible reports whether a message should wait in queue mode.
// Local commands bypass the queue so /stop and /status stay responsive.
func isBusyQueueEligible(content string) bool {
	if strings.TrimSpace(content) == "" {
		return false
	}
	if commands.HasCommandPrefix(content) {
		return false
	}
	return true
}

// steerMessageBySession injects one explicit user instruction into the active
// turn for a session. Used by the /steer command and exposed for tests.
func (al *AgentLoop) steerMessageBySession(sessionKey, agentID, content string) error {
	if al == nil {
		return nil
	}
	return al.enqueueSteeringMessage(sessionKey, agentID, providers.Message{
		Role:    "user",
		Content: content,
	})
}
