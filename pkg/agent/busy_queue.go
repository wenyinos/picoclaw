package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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
	ID       string             `json:"id,omitempty"`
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
	mu       sync.Mutex
	items    map[string][]queuedInbound
	inflight map[string]bool
	path     string
	loaded   bool
}

var busyQueueIDSeq atomic.Uint64

func newBusyQueueID() string {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err == nil {
		return hex.EncodeToString(raw[:])
	}
	return fmt.Sprintf("%d-%d", time.Now().UnixNano(), busyQueueIDSeq.Add(1))
}

func newBusyQueue(path ...string) *busyQueue {
	q := &busyQueue{
		items:    make(map[string][]queuedInbound),
		inflight: make(map[string]bool),
	}
	if len(path) > 0 {
		q.path = strings.TrimSpace(path[0])
	}
	return q
}

func (q *busyQueue) ensureLoadedLocked() {
	if q.loaded {
		return
	}
	q.loaded = true
	if q.items == nil {
		q.items = make(map[string][]queuedInbound)
	}
	if q.path == "" {
		return
	}
	data, err := os.ReadFile(q.path)
	if err != nil {
		if !os.IsNotExist(err) {
			logger.WarnCF("agent", "Failed to read pending inbound queue", map[string]any{
				"path":  q.path,
				"error": err.Error(),
			})
		}
		return
	}
	var file busyQueueFile
	if err := json.Unmarshal(data, &file); err != nil {
		logger.WarnCF("agent", "Ignoring corrupt pending inbound queue", map[string]any{
			"path":  q.path,
			"error": err.Error(),
		})
		return
	}
	cutoff := time.Now().Add(-restoredQueueTTL)
	for sessionKey, items := range file.Sessions {
		for _, item := range items {
			if item.QueuedAt.Before(cutoff) {
				continue
			}
			if item.ID == "" {
				item.ID = newBusyQueueID()
			}
			q.items[sessionKey] = append(q.items[sessionKey], item)
		}
	}
}

func (q *busyQueue) persistLocked(items map[string][]queuedInbound) error {
	if q.path == "" {
		return nil
	}
	dir := filepath.Dir(q.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(busyQueueFile{Version: 1, Sessions: items})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".pending-inbound-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, q.path); err != nil {
		cleanup()
		return err
	}
	return nil
}

func cloneBusyQueueItems(items map[string][]queuedInbound) map[string][]queuedInbound {
	out := make(map[string][]queuedInbound, len(items))
	for key, list := range items {
		out[key] = append([]queuedInbound(nil), list...)
	}
	return out
}

func (q *busyQueue) push(sessionKey string, msg bus.InboundMessage) (bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ensureLoadedLocked()
	if len(q.items[sessionKey]) >= defaultBusyQueueSize {
		return false, nil
	}
	item := queuedInbound{
		ID:       newBusyQueueID(),
		Message:  msg,
		QueuedAt: time.Now().UTC(),
	}
	next := cloneBusyQueueItems(q.items)
	next[sessionKey] = append(next[sessionKey], item)
	if err := q.persistLocked(next); err != nil {
		return false, err
	}
	q.items = next
	return true, nil
}

func (q *busyQueue) claimSessionLocked(sessionKey string) []queuedInbound {
	q.ensureLoadedLocked()
	items := q.items[sessionKey]
	claimed := make([]queuedInbound, 0, len(items))
	for _, item := range items {
		if q.inflight[item.ID] {
			continue
		}
		q.inflight[item.ID] = true
		claimed = append(claimed, item)
	}
	return claimed
}

func (q *busyQueue) claimAll() map[string][]queuedInbound {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ensureLoadedLocked()
	out := make(map[string][]queuedInbound)
	for sessionKey := range q.items {
		if claimed := q.claimSessionLocked(sessionKey); len(claimed) > 0 {
			out[sessionKey] = claimed
		}
	}
	return out
}

func (q *busyQueue) claimSession(sessionKey string) []queuedInbound {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.claimSessionLocked(sessionKey)
}

func (q *busyQueue) ack(sessionKey, id string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ensureLoadedLocked()
	next := cloneBusyQueueItems(q.items)
	items := next[sessionKey]
	out := make([]queuedInbound, 0, len(items))
	for _, item := range items {
		if item.ID != id {
			out = append(out, item)
		}
	}
	if len(out) == 0 {
		delete(next, sessionKey)
	} else {
		next[sessionKey] = out
	}
	if err := q.persistLocked(next); err != nil {
		return err
	}
	q.items = next
	delete(q.inflight, id)
	return nil
}

func (q *busyQueue) releaseClaim(id string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.inflight, id)
}

func (q *busyQueue) len(sessionKey string) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ensureLoadedLocked()
	return len(q.items[sessionKey])
}

// clear is a test/maintenance helper. Normal restore/drain paths never call
// it: they only ack individual IDs so concurrently queued messages survive.
func (q *busyQueue) clear() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.loaded = true
	q.items = make(map[string][]queuedInbound)
	q.inflight = make(map[string]bool)
	_ = q.persistLocked(q.items)
}

// load returns queued messages younger than restoredQueueTTL with restore
// markers attached, without removing them.
func (q *busyQueue) load() map[string][]bus.InboundMessage {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ensureLoadedLocked()
	out := make(map[string][]bus.InboundMessage, len(q.items))
	for sessionKey, items := range q.items {
		for _, item := range items {
			msg := item.Message
			if msg.Context.Raw == nil {
				msg.Context.Raw = map[string]string{}
			}
			msg.Context.Raw["queue_restored"] = "true"
			msg.Context.Raw["queue_id"] = item.ID
			out[sessionKey] = append(out[sessionKey], msg)
		}
	}
	return out
}

func queuedPublishMessage(item queuedInbound, restored bool) bus.InboundMessage {
	msg := item.Message
	if msg.Context.Raw == nil {
		msg.Context.Raw = map[string]string{}
	}
	msg.Context.Raw["queue_id"] = item.ID
	if restored {
		msg.Context.Raw["queue_restored"] = "true"
	}
	return msg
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
// when the queue is full or the durable write failed, in which case the caller
// falls back to steering.
func (al *AgentLoop) enqueuePendingInbound(sessionKey string, msg bus.InboundMessage) bool {
	if al == nil || sessionKey == "" {
		return false
	}
	if al.pendingInbound == nil {
		al.pendingInbound = newBusyQueue()
	}
	ok, err := al.pendingInbound.push(sessionKey, msg)
	if err != nil {
		logger.WarnCF("agent", "Failed to persist queued inbound message", map[string]any{
			"channel":     msg.Channel,
			"chat_id":     msg.ChatID,
			"session_key": sessionKey,
			"error":       err.Error(),
		})
		return false
	}
	return ok
}

// restorePendingInbound republishes messages persisted by a previous process.
// Each item is claimed by stable ID and acked individually; failures stay in
// the queue and concurrently pushed messages are never cleared.
func (al *AgentLoop) restorePendingInbound(ctx context.Context) {
	if al == nil || al.pendingInbound == nil {
		return
	}
	claimed := al.pendingInbound.claimAll()
	for sessionKey, items := range claimed {
		for _, item := range items {
			msg := queuedPublishMessage(item, true)
			pubCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := al.bus.PublishInbound(pubCtx, msg)
			cancel()
			if err != nil {
				al.pendingInbound.releaseClaim(item.ID)
				logger.WarnCF("agent", "Failed to restore queued inbound message", map[string]any{
					"channel":     msg.Channel,
					"chat_id":     msg.ChatID,
					"session_key": sessionKey,
					"queue_id":    item.ID,
					"error":       err.Error(),
				})
				continue
			}
			if ackErr := al.pendingInbound.ack(sessionKey, item.ID); ackErr != nil {
				al.pendingInbound.releaseClaim(item.ID)
				logger.WarnCF("agent", "Restored queued inbound message but failed to ack it", map[string]any{
					"session_key": sessionKey,
					"queue_id":    item.ID,
					"error":       ackErr.Error(),
				})
				continue
			}
			logger.InfoCF("agent", "Restored queued inbound message", map[string]any{
				"channel":     msg.Channel,
				"chat_id":     msg.ChatID,
				"session_key": sessionKey,
				"queue_id":    item.ID,
			})
		}
	}
}

// drainPendingInbound republishes queued messages after the active turn ends.
// Publishing through the bus preserves the normal routing, history and command
// handling path instead of injecting raw provider messages. Items are claimed
// and acked individually so failures stay durable.
func (al *AgentLoop) drainPendingInbound(sessionKey string) {
	if al == nil || al.pendingInbound == nil {
		return
	}
	items := al.pendingInbound.claimSession(sessionKey)
	for _, item := range items {
		msg := queuedPublishMessage(item, false)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := al.bus.PublishInbound(ctx, msg)
		cancel()
		if err != nil {
			al.pendingInbound.releaseClaim(item.ID)
			logger.WarnCF("agent", "Failed to release queued inbound message", map[string]any{
				"channel":     msg.Channel,
				"chat_id":     msg.ChatID,
				"session_key": sessionKey,
				"queue_id":    item.ID,
				"error":       err.Error(),
			})
			continue
		}
		if ackErr := al.pendingInbound.ack(sessionKey, item.ID); ackErr != nil {
			al.pendingInbound.releaseClaim(item.ID)
			logger.WarnCF("agent", "Released queued inbound message but failed to ack it", map[string]any{
				"session_key": sessionKey,
				"queue_id":    item.ID,
				"error":       ackErr.Error(),
			})
			continue
		}
		logger.InfoCF("agent", "Released queued inbound message", map[string]any{
			"channel":     msg.Channel,
			"chat_id":     msg.ChatID,
			"session_key": sessionKey,
			"queue_id":    item.ID,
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
