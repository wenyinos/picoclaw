package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/logger"
)

const (
	outboundOutboxMaxPerChat = 4
	outboundOutboxMaxTries   = 3
)

type outboundOutboxEntry struct {
	ID         string `json:"id"`
	Channel    string `json:"channel"`
	ChatID     string `json:"chat_id"`
	ChatType   string `json:"chat_type,omitempty"`
	SessionKey string `json:"session_key,omitempty"`
	Content    string `json:"content"`
	Attempts   int    `json:"attempts"`
	Outcome    string `json:"outcome,omitempty"`
	CreatedAt  int64  `json:"created_at"`
}

type outboundOutbox struct {
	path string
	mu   sync.Mutex
}

func newOutboundOutbox(path string) *outboundOutbox {
	return &outboundOutbox{path: strings.TrimSpace(path)}
}

type deliveryResultSender interface {
	SendMessageResult(ctx context.Context, msg bus.OutboundMessage) channels.DeliveryResult
}

var errOutboundPartialDelivery = errors.New("outbound partial delivery")

func (al *AgentLoop) drainOutboundOutbox(ctx context.Context) int {
	if al == nil || al.outboundOutbox == nil || al.channelManager == nil {
		return 0
	}
	return al.outboundOutbox.Drain(ctx, func(ctx context.Context, msg bus.OutboundMessage) error {
		if sender, ok := al.channelManager.(deliveryResultSender); ok {
			res := sender.SendMessageResult(ctx, msg)
			switch res.State {
			case channels.DeliveryConfirmed:
				return nil
			case channels.DeliveryPartial:
				return fmt.Errorf("%w: %v", errOutboundPartialDelivery, res.Err)
			case channels.DeliveryUnknown:
				if res.Err != nil {
					return fmt.Errorf("%w: %v", channels.ErrOutcomeUnknown, res.Err)
				}
				return channels.ErrOutcomeUnknown
			default:
				if res.Err != nil {
					return res.Err
				}
				return channels.ErrSendFailed
			}
		}
		return al.channelManager.SendMessage(ctx, msg)
	})
}

func (o *outboundOutbox) Add(msg bus.OutboundMessage) {
	if o == nil || strings.TrimSpace(msg.Content) == "" || msg.Channel == "" || msg.ChatID == "" {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	entries := o.loadLocked()
	entry := outboundOutboxEntry{
		ID:         newOutboxID(),
		Channel:    msg.Channel,
		ChatID:     msg.ChatID,
		ChatType:   strings.TrimSpace(msg.Context.ChatType),
		SessionKey: msg.SessionKey,
		Content:    msg.Content,
		CreatedAt:  time.Now().Unix(),
	}
	// Drop an older duplicate for the same target/content instead of appending
	// the same final answer again after a retry loop.
	filtered := entries[:0]
	for _, existing := range entries {
		if existing.Channel == entry.Channel && existing.ChatID == entry.ChatID && existing.Content == entry.Content {
			continue
		}
		filtered = append(filtered, existing)
	}
	entries = filtered
	entries = append(entries, entry)
	if err := o.saveLocked(limitOutboxPerChat(entries)); err != nil {
		logger.WarnCF("agent", "Failed to persist outbound outbox", map[string]any{"error": err.Error()})
	}
}

func (o *outboundOutbox) Drain(ctx context.Context, send func(context.Context, bus.OutboundMessage) error) int {
	if o == nil || send == nil {
		return 0
	}
	o.mu.Lock()
	entries := o.loadLocked()
	o.mu.Unlock()

	sent := 0
	for _, entry := range entries {
		if ctx.Err() != nil {
			break
		}
		if entry.Attempts >= outboundOutboxMaxTries ||
			entry.Outcome == string(channels.DeliveryUnknown) ||
			entry.Outcome == string(channels.DeliveryPartial) {
			continue
		}
		msg := bus.OutboundMessage{
			Channel:    entry.Channel,
			ChatID:     entry.ChatID,
			SessionKey: entry.SessionKey,
			Content:    entry.Content,
			Context:    bus.NewOutboundContext(entry.Channel, entry.ChatID, ""),
		}
		msg.Context.ChatType = entry.ChatType
		if msg.Context.Raw == nil {
			msg.Context.Raw = make(map[string]string, 1)
		}
		msg.Context.Raw["outbox_replay"] = "1"
		if err := send(ctx, msg); err != nil {
			switch {
			case errors.Is(err, channels.ErrOutcomeUnknown):
				o.setOutcome(entry.ID, string(channels.DeliveryUnknown))
			case errors.Is(err, errOutboundPartialDelivery):
				o.setOutcome(entry.ID, string(channels.DeliveryPartial))
			default:
				o.bump(entry.ID)
			}
			continue
		}
		o.remove(entry.ID)
		sent++
	}
	return sent
}

func (o *outboundOutbox) loadLocked() []outboundOutboxEntry {
	if o.path == "" {
		return nil
	}
	data, err := os.ReadFile(o.path)
	if err != nil {
		return nil
	}
	var entries []outboundOutboxEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		logger.WarnCF("agent", "Ignoring unreadable outbound outbox", map[string]any{"error": err.Error()})
		return nil
	}
	return entries
}

func (o *outboundOutbox) saveLocked(entries []outboundOutboxEntry) error {
	if o.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(o.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(o.path), ".outbound-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, o.path)
}

func (o *outboundOutbox) remove(id string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	entries := o.loadLocked()
	out := entries[:0]
	for _, entry := range entries {
		if entry.ID != id {
			out = append(out, entry)
		}
	}
	_ = o.saveLocked(out)
}

func (o *outboundOutbox) bump(id string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	entries := o.loadLocked()
	for i := range entries {
		if entries[i].ID == id {
			entries[i].Attempts++
		}
	}
	_ = o.saveLocked(entries)
}

func (o *outboundOutbox) setOutcome(id, outcome string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	entries := o.loadLocked()
	for i := range entries {
		if entries[i].ID == id {
			entries[i].Outcome = outcome
		}
	}
	_ = o.saveLocked(entries)
}

func limitOutboxPerChat(entries []outboundOutboxEntry) []outboundOutboxEntry {
	counts := make(map[string]int)
	out := make([]outboundOutboxEntry, 0, len(entries))
	for _, entry := range entries {
		key := entry.Channel + "\x00" + entry.ChatID
		if counts[key] >= outboundOutboxMaxPerChat {
			continue
		}
		counts[key]++
		out = append(out, entry)
	}
	return out
}

func newOutboxID() string {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err == nil {
		return hex.EncodeToString(raw[:])
	}
	return fmt.Sprintf("%d", time.Now().UnixNano())
}
