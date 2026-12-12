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
	"github.com/sipeed/picoclaw/pkg/logger"
)

// interruptedTurnTTL bounds how old a crashed in-flight turn may be before the
// restart notice is skipped.
const interruptedTurnTTL = 24 * time.Hour

type turnJournalEntry struct {
	Channel   string    `json:"channel"`
	ChatID    string    `json:"chat_id"`
	StartedAt time.Time `json:"started_at"`
}

type turnJournalFile struct {
	Version int                         `json:"version"`
	Turns   map[string]turnJournalEntry `json:"turns"`
}

// turnJournalStore persists in-flight turn markers. It is intentionally small:
// the goal is to tell a chat that a task was interrupted by a restart, not to
// replay the task (the provider conversation cannot be reconstructed safely).
type turnJournalStore struct {
	mu    sync.Mutex
	path  string
	turns map[string]turnJournalEntry
}

func newTurnJournal(path string) *turnJournalStore {
	j := &turnJournalStore{path: strings.TrimSpace(path), turns: make(map[string]turnJournalEntry)}
	j.load()
	return j
}

func (j *turnJournalStore) load() {
	if j == nil || j.path == "" {
		return
	}
	data, err := os.ReadFile(j.path)
	if err != nil {
		return
	}
	var file turnJournalFile
	if err := json.Unmarshal(data, &file); err != nil {
		return
	}
	if file.Turns != nil {
		j.turns = file.Turns
	}
}

func (j *turnJournalStore) markStart(sessionKey, channel, chatID string) {
	if j == nil || sessionKey == "" {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.turns[sessionKey] = turnJournalEntry{
		Channel:   channel,
		ChatID:    chatID,
		StartedAt: time.Now().UTC(),
	}
	j.saveLocked()
}

func (j *turnJournalStore) markEnd(sessionKey string) {
	if j == nil || sessionKey == "" {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	delete(j.turns, sessionKey)
	j.saveLocked()
}

func (j *turnJournalStore) takeInterrupted() []turnJournalEntry {
	if j == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	cutoff := time.Now().Add(-interruptedTurnTTL)
	var out []turnJournalEntry
	for _, entry := range j.turns {
		if entry.StartedAt.After(cutoff) {
			out = append(out, entry)
		}
	}
	j.turns = make(map[string]turnJournalEntry)
	j.saveLocked()
	return out
}

func (j *turnJournalStore) saveLocked() {
	if j.path == "" {
		return
	}
	dir := filepath.Dir(j.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	data, err := json.Marshal(turnJournalFile{Version: 1, Turns: j.turns})
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".inflight-*.tmp")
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
	if err := os.Rename(tmpName, j.path); err != nil {
		logger.WarnCF("agent", "Failed to persist in-flight turn journal", map[string]any{
			"path":  j.path,
			"error": err.Error(),
		})
	}
}

func (al *AgentLoop) markTurnStart(msg bus.InboundMessage, sessionKey string) {
	if al != nil && al.turnJournal != nil {
		al.turnJournal.markStart(sessionKey, msg.Channel, msg.ChatID)
	}
}

func (al *AgentLoop) markTurnEnd(sessionKey string) {
	if al != nil && al.turnJournal != nil {
		al.turnJournal.markEnd(sessionKey)
	}
}

// NotifyInterruptedTurns sends a one-time notice to chats whose previous turn
// was interrupted by a process restart. It never retries or replays the task.
func (al *AgentLoop) NotifyInterruptedTurns(ctx context.Context) {
	if al == nil || al.turnJournal == nil || al.channelManager == nil {
		return
	}
	for _, entry := range al.turnJournal.takeInterrupted() {
		if entry.Channel == "" || entry.ChatID == "" {
			continue
		}
		msg := bus.OutboundMessage{
			Channel: entry.Channel,
			ChatID:  entry.ChatID,
			Context: bus.NewOutboundContext(entry.Channel, entry.ChatID, ""),
			Content: "The previous task was interrupted by a restart. Please resend it if you still need the result.",
		}
		if err := al.channelManager.SendMessage(ctx, msg); err != nil {
			logger.WarnCF("agent", "Failed to send restart notice", map[string]any{
				"channel": entry.Channel,
				"chat_id": entry.ChatID,
				"error":   err.Error(),
			})
		}
	}
}
