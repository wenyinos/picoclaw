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
	"github.com/sipeed/picoclaw/pkg/fileutil"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/resourcelock"
)

const (
	outboundOutboxMaxPerChat    = 4
	outboundOutboxMaxTries      = 3
	outboundOutboxLockTimeout   = 5 * time.Second
	outboundOutboxReplayTick    = 60 * time.Second
	outboundOutboxLockNamespace = "outbox-rw"
)

var outboundOutboxBackoffs = []time.Duration{
	1 * time.Minute,
	5 * time.Minute,
	15 * time.Minute,
}

func outboundOutboxBackoff(attempts int) time.Duration {
	if attempts <= 0 {
		return outboundOutboxBackoffs[0]
	}
	idx := attempts - 1
	if idx >= len(outboundOutboxBackoffs) {
		idx = len(outboundOutboxBackoffs) - 1
	}
	return outboundOutboxBackoffs[idx]
}

type outboundOutboxEntry struct {
	ID          string `json:"id"`
	Channel     string `json:"channel"`
	ChatID      string `json:"chat_id"`
	ChatType    string `json:"chat_type,omitempty"`
	SessionKey  string `json:"session_key,omitempty"`
	Content     string `json:"content"`
	Attempts    int    `json:"attempts"`
	Outcome     string `json:"outcome,omitempty"`
	CreatedAt   int64  `json:"created_at"`
	NextRetryAt int64  `json:"next_retry_at,omitempty"`
}

type outboundOutbox struct {
	path string
	mu   sync.Mutex
	now  func() time.Time
}

func newOutboundOutbox(path string) *outboundOutbox {
	return &outboundOutbox{
		path: strings.TrimSpace(path),
		now:  time.Now,
	}
}

func (o *outboundOutbox) currentTime() time.Time {
	if o != nil && o.now != nil {
		return o.now()
	}
	return time.Now()
}

func (o *outboundOutbox) withFileLock(mode resourcelock.Mode, fn func() error) error {
	if o == nil || o.path == "" {
		return fn()
	}
	lockDir := filepath.Join(filepath.Dir(o.path), ".locks")
	ctx, cancel := context.WithTimeout(context.Background(), outboundOutboxLockTimeout)
	defer cancel()
	handle, err := resourcelock.Acquire(
		ctx,
		lockDir,
		outboundOutboxLockTimeout,
		resourcelock.ScopedPathSpec(outboundOutboxLockNamespace, o.path, mode),
	)
	if err != nil {
		return fmt.Errorf("outbound outbox lock: %w", err)
	}
	defer func() {
		if relErr := handle.ReleaseErr(); relErr != nil {
			logger.WarnCF("agent", "Failed to release outbound outbox lock", map[string]any{"error": relErr.Error()})
		}
	}()
	return fn()
}

type deliveryResultSender interface {
	SendMessageResult(ctx context.Context, msg bus.OutboundMessage) channels.DeliveryResult
}

var errOutboundPartialDelivery = errors.New("outbound partial delivery")

func (al *AgentLoop) sendOutboxMessage(ctx context.Context, msg bus.OutboundMessage) error {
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
}

func (al *AgentLoop) drainOutboundOutbox(ctx context.Context) int {
	if al == nil || al.outboundOutbox == nil || al.channelManager == nil {
		return 0
	}
	return al.outboundOutbox.Drain(ctx, al.sendOutboxMessage)
}

func (al *AgentLoop) runOutboundOutboxReplayer(ctx context.Context) {
	al.drainOutboundOutbox(ctx)
	ticker := time.NewTicker(outboundOutboxReplayTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !al.running.Load() {
				return
			}
			al.drainOutboundOutbox(ctx)
		}
	}
}

func isAmbiguousOutboxOutcome(outcome string) bool {
	return outcome == string(channels.DeliveryUnknown) || outcome == string(channels.DeliveryPartial)
}

func buildOutboxMessage(entry outboundOutboxEntry) bus.OutboundMessage {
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
	return msg
}

func (o *outboundOutbox) Add(msg bus.OutboundMessage) {
	o.AddWithOutcome(msg, "")
}

func (o *outboundOutbox) AddWithOutcome(msg bus.OutboundMessage, outcome string) {
	if o == nil || strings.TrimSpace(msg.Content) == "" || msg.Channel == "" || msg.ChatID == "" {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if err := o.withFileLock(resourcelock.Exclusive, func() error {
		entries := o.loadLocked()
		entry := outboundOutboxEntry{
			ID:         newOutboxID(),
			Channel:    msg.Channel,
			ChatID:     msg.ChatID,
			ChatType:   strings.TrimSpace(msg.Context.ChatType),
			SessionKey: msg.SessionKey,
			Content:    msg.Content,
			Outcome:    strings.TrimSpace(outcome),
			CreatedAt:  o.currentTime().Unix(),
		}
		// Drop an older duplicate for the same target/content instead of appending
		// the same final answer again after a retry loop.
		filtered := entries[:0]
		for _, existing := range entries {
			if existing.Channel == entry.Channel && existing.ChatID == entry.ChatID &&
				existing.Content == entry.Content {
				continue
			}
			filtered = append(filtered, existing)
		}
		entries = filtered
		entries = append(entries, entry)
		return o.saveLocked(limitOutboxPerChat(entries))
	}); err != nil {
		logger.WarnCF("agent", "Failed to persist outbound outbox", map[string]any{"error": err.Error()})
	}
}

func (o *outboundOutbox) List() []outboundOutboxEntry {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	var entries []outboundOutboxEntry
	if err := o.withFileLock(resourcelock.Shared, func() error {
		entries = o.loadLocked()
		return nil
	}); err != nil {
		logger.WarnCF("agent", "Failed to read outbound outbox", map[string]any{"error": err.Error()})
		return nil
	}
	out := make([]outboundOutboxEntry, len(entries))
	copy(out, entries)
	return out
}

func (o *outboundOutbox) RetryID(
	ctx context.Context,
	id string,
	send func(context.Context, bus.OutboundMessage) error,
) error {
	if o == nil {
		return errors.New("outbox unavailable")
	}
	if send == nil {
		return errors.New("outbox sender unavailable")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("outbox entry id is required")
	}
	var target outboundOutboxEntry
	found := false
	o.mu.Lock()
	err := o.withFileLock(resourcelock.Shared, func() error {
		for _, entry := range o.loadLocked() {
			if entry.ID == id {
				target = entry
				found = true
				break
			}
		}
		return nil
	})
	o.mu.Unlock()
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("outbox entry %q not found", id)
	}
	if isAmbiguousOutboxOutcome(target.Outcome) {
		return fmt.Errorf("outbox entry %q has outcome %q and cannot be replayed automatically", id, target.Outcome)
	}
	if sendErr := send(ctx, buildOutboxMessage(target)); sendErr != nil {
		switch {
		case errors.Is(sendErr, channels.ErrOutcomeUnknown):
			o.setOutcome(target.ID, string(channels.DeliveryUnknown))
		case errors.Is(sendErr, errOutboundPartialDelivery):
			o.setOutcome(target.ID, string(channels.DeliveryPartial))
		default:
			o.bump(target.ID)
		}
		return sendErr
	}
	o.remove(target.ID)
	return nil
}

func (o *outboundOutbox) DropID(id string) error {
	if o == nil {
		return errors.New("outbox unavailable")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("outbox entry id is required")
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.withFileLock(resourcelock.Exclusive, func() error {
		entries := o.loadLocked()
		out := make([]outboundOutboxEntry, 0, len(entries))
		removed := false
		for _, entry := range entries {
			if entry.ID == id {
				removed = true
				continue
			}
			out = append(out, entry)
		}
		if !removed {
			return fmt.Errorf("outbox entry %q not found", id)
		}
		return o.saveLocked(out)
	})
}

func (o *outboundOutbox) Drain(ctx context.Context, send func(context.Context, bus.OutboundMessage) error) int {
	if o == nil || send == nil {
		return 0
	}
	entries := o.List()
	nowUnix := o.currentTime().Unix()

	sent := 0
	for _, entry := range entries {
		if ctx.Err() != nil {
			break
		}
		if entry.Attempts >= outboundOutboxMaxTries || isAmbiguousOutboxOutcome(entry.Outcome) {
			continue
		}
		if entry.NextRetryAt > nowUnix {
			continue
		}
		if err := send(ctx, buildOutboxMessage(entry)); err != nil {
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
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteFileAtomic(o.path, data, 0o600)
}

func (o *outboundOutbox) remove(id string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if err := o.withFileLock(resourcelock.Exclusive, func() error {
		entries := o.loadLocked()
		out := entries[:0]
		for _, entry := range entries {
			if entry.ID != id {
				out = append(out, entry)
			}
		}
		return o.saveLocked(out)
	}); err != nil {
		logger.WarnCF("agent", "Failed to remove outbound outbox entry", map[string]any{"id": id, "error": err.Error()})
	}
}

func (o *outboundOutbox) bump(id string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	now := o.currentTime()
	if err := o.withFileLock(resourcelock.Exclusive, func() error {
		entries := o.loadLocked()
		for i := range entries {
			if entries[i].ID == id {
				entries[i].Attempts++
				entries[i].NextRetryAt = now.Add(outboundOutboxBackoff(entries[i].Attempts)).Unix()
			}
		}
		return o.saveLocked(entries)
	}); err != nil {
		logger.WarnCF(
			"agent",
			"Failed to update outbound outbox attempts",
			map[string]any{"id": id, "error": err.Error()},
		)
	}
}

func (o *outboundOutbox) setOutcome(id, outcome string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if err := o.withFileLock(resourcelock.Exclusive, func() error {
		entries := o.loadLocked()
		for i := range entries {
			if entries[i].ID == id {
				entries[i].Outcome = outcome
			}
		}
		return o.saveLocked(entries)
	}); err != nil {
		logger.WarnCF(
			"agent",
			"Failed to update outbound outbox outcome",
			map[string]any{"id": id, "error": err.Error()},
		)
	}
}

func limitOutboxPerChat(entries []outboundOutboxEntry) []outboundOutboxEntry {
	counts := make(map[string]int)
	rev := make([]outboundOutboxEntry, 0, len(entries))
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		key := entry.Channel + "\x00" + entry.ChatID
		if counts[key] >= outboundOutboxMaxPerChat {
			continue
		}
		counts[key]++
		rev = append(rev, entry)
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}

func newOutboxID() string {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err == nil {
		return hex.EncodeToString(raw[:])
	}
	return fmt.Sprintf("%d", time.Now().UnixNano())
}
