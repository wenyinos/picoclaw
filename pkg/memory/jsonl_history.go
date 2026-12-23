package memory

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/sipeed/picoclaw/pkg/fileutil"
	"github.com/sipeed/picoclaw/pkg/providers"
	"github.com/sipeed/picoclaw/pkg/providers/messageutil"
)

// readMessages reads valid JSON lines from a .jsonl file, skipping
// the first `skip` lines without unmarshaling them. This avoids the
// cost of json.Unmarshal on logically truncated messages.
// Malformed trailing lines (e.g. from a crash) are silently skipped.
func readMessages(path string, skip int) ([]providers.Message, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return []providers.Message{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("memory: open jsonl: %w", err)
	}
	defer f.Close()

	var msgs []providers.Message
	scanner := bufio.NewScanner(f)
	// Allow large lines for tool results (read_file, web search, etc.).
	scanner.Buffer(make([]byte, 0, 64*1024), maxLineSize)

	lineNum := 0
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		lineNum++
		if lineNum <= skip {
			continue
		}
		var msg providers.Message
		if err := json.Unmarshal(line, &msg); err != nil {
			// Corrupt line — likely a partial write from a crash.
			// Log so operators know data was skipped, but don't
			// fail the entire read; this is the standard JSONL
			// recovery pattern.
			log.Printf("memory: skipping corrupt line %d in %s: %v",
				lineNum, filepath.Base(path), err)
			continue
		}
		if messageutil.IsTransientAssistantThoughtMessage(msg) {
			continue
		}
		msgs = append(msgs, msg)
	}
	if scanner.Err() != nil {
		return nil, fmt.Errorf("memory: scan jsonl: %w", scanner.Err())
	}

	if msgs == nil {
		msgs = []providers.Message{}
	}
	return msgs, nil
}

// scanRetainedMessageLines returns the total number of non-empty raw JSONL
// lines plus the raw line numbers (strictly after skip) that survive
// readMessages filtering. Lines at or before skip are only counted without
// unmarshaling or filtering. TruncateHistory uses this to compute keepLast
// against retained messages while preserving the raw-line skip offset stored
// in metadata.
func scanRetainedMessageLines(path string, skip int) (int, []int, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return 0, []int{}, nil
	}
	if err != nil {
		return 0, nil, fmt.Errorf("memory: open jsonl: %w", err)
	}
	defer f.Close()

	rawCount := 0
	retained := make([]int, 0)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), maxLineSize)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		rawCount++
		if rawCount <= skip {
			continue
		}

		var msg providers.Message
		if err := json.Unmarshal(line, &msg); err != nil {
			continue
		}
		if messageutil.IsTransientAssistantThoughtMessage(msg) {
			continue
		}
		retained = append(retained, rawCount)
	}
	if err := scanner.Err(); err != nil {
		return 0, nil, err
	}
	return rawCount, retained, nil
}

func (s *JSONLStore) AddMessage(
	_ context.Context, sessionKey, role, content string,
) error {
	return s.addMsg(sessionKey, providers.Message{
		Role:    role,
		Content: content,
	})
}

func (s *JSONLStore) AddFullMessage(
	_ context.Context, sessionKey string, msg providers.Message,
) error {
	return s.addMsg(sessionKey, msg)
}

// addMsg accepts a message into the per-session pending queue and returns
// immediately. The flush worker appends one batch per session, so a chat turn
// no longer waits for fsync on every message. After Close (or a burst above
// maxPendingMessages) writes fall back to synchronous mode.
func (s *JSONLStore) addMsg(sessionKey string, msg providers.Message) error {
	if messageutil.IsTransientAssistantThoughtMessage(msg) {
		return nil
	}
	if msg.CreatedAt == nil {
		now := time.Now()
		msg.CreatedAt = &now
	}
	s.writeMu.RLock()
	defer s.writeMu.RUnlock()
	if s.closed.Load() {
		return s.addMsgSync(sessionKey, msg)
	}

	l := s.sessionLock(sessionKey)
	l.Lock()
	if s.closed.Load() {
		err := s.flushLocked(sessionKey)
		if err == nil {
			err = s.addMsgSyncLocked(sessionKey, msg)
		}
		l.Unlock()
		return err
	}
	v, _ := s.pending.LoadOrStore(sessionKey, &pendingWrites{})
	pw := v.(*pendingWrites)
	pw.messages = append(pw.messages, msg)
	flushNow := len(pw.messages) >= maxPendingMessages
	var err error
	if flushNow {
		err = s.flushLocked(sessionKey)
	}
	l.Unlock()
	if err != nil {
		return err
	}
	if !flushNow {
		s.signalFlush()
	}
	return nil
}

// addMsgSync appends a message and updates metadata immediately.
func (s *JSONLStore) addMsgSync(sessionKey string, msg providers.Message) error {
	if messageutil.IsTransientAssistantThoughtMessage(msg) {
		return nil
	}

	l := s.sessionLock(sessionKey)
	l.Lock()
	defer l.Unlock()

	return s.addMsgSyncLocked(sessionKey, msg)
}

// addMsgSyncLocked appends a message and updates metadata immediately.
// Callers must hold the session shard lock.
func (s *JSONLStore) addMsgSyncLocked(sessionKey string, msg providers.Message) error {
	now := time.Now()

	if msg.CreatedAt == nil {
		msg.CreatedAt = &now
	}

	// Append the message as a single JSON line.
	line, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("memory: marshal message: %w", err)
	}
	line = append(line, '\n')

	f, err := os.OpenFile(
		s.jsonlPath(sessionKey),
		os.O_CREATE|os.O_WRONLY|os.O_APPEND,
		0o600,
	)
	if err != nil {
		return fmt.Errorf("memory: open jsonl for append: %w", err)
	}
	_, writeErr := f.Write(line)
	if writeErr != nil {
		f.Close()
		return fmt.Errorf("memory: append message: %w", writeErr)
	}
	// Flush to physical storage before closing. This matches the
	// durability guarantee of writeMeta and rewriteJSONL (which use
	// WriteFileAtomic with fsync). Without Sync, a power loss could
	// leave the append in the kernel page cache only — lost on reboot.
	if syncErr := f.Sync(); syncErr != nil {
		f.Close()
		return fmt.Errorf("memory: sync jsonl: %w", syncErr)
	}
	if closeErr := f.Close(); closeErr != nil {
		return fmt.Errorf("memory: close jsonl: %w", closeErr)
	}

	// Update metadata.
	meta, err := s.readMeta(sessionKey)
	if err != nil {
		return err
	}
	if meta.Count == 0 && meta.CreatedAt.IsZero() {
		meta.CreatedAt = now
	}
	meta.Count++
	meta.UpdatedAt = now

	return s.writeMeta(sessionKey, meta)
}

// flushLocked appends all pending messages for one session and updates its
// metadata. Callers must hold the session shard lock.
func (s *JSONLStore) flushLocked(sessionKey string) error {
	v, ok := s.pending.Load(sessionKey)
	if !ok {
		return nil
	}
	pw := v.(*pendingWrites)
	if len(pw.messages) == 0 {
		s.pending.Delete(sessionKey)
		return nil
	}

	batch := pw.messages
	pw.messages = nil

	var buf bytes.Buffer
	for _, msg := range batch {
		line, err := json.Marshal(msg)
		if err != nil {
			pw.messages = batch
			return fmt.Errorf("memory: marshal message: %w", err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}

	f, err := os.OpenFile(
		s.jsonlPath(sessionKey),
		os.O_CREATE|os.O_WRONLY|os.O_APPEND,
		0o600,
	)
	if err != nil {
		pw.messages = batch
		return fmt.Errorf("memory: open jsonl for append: %w", err)
	}
	_, writeErr := f.Write(buf.Bytes())
	if writeErr == nil {
		writeErr = f.Sync()
	}
	closeErr := f.Close()
	if writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		pw.messages = batch
		return fmt.Errorf("memory: append messages: %w", writeErr)
	}

	meta, err := s.readMeta(sessionKey)
	if err != nil {
		// Messages are already durable; drop the pending batch to avoid
		// appending duplicates on a retry.
		return err
	}
	if meta.Count == 0 && meta.CreatedAt.IsZero() {
		if batch[0].CreatedAt != nil {
			meta.CreatedAt = *batch[0].CreatedAt
		} else {
			meta.CreatedAt = time.Now()
		}
	}
	meta.Count += len(batch)
	meta.UpdatedAt = time.Now()
	if err := s.writeMeta(sessionKey, meta); err != nil {
		return err
	}

	if len(pw.messages) == 0 {
		s.pending.Delete(sessionKey)
	}
	return nil
}

// Flush writes all queued messages to disk. Call it before reading session
// files directly or before shutting the process down without Close.
func (s *JSONLStore) Flush() {
	s.flushAll()
}

func (s *JSONLStore) flushAll() {
	s.pending.Range(func(key, _ any) bool {
		sessionKey, ok := key.(string)
		if !ok {
			return true
		}
		l := s.sessionLock(sessionKey)
		l.Lock()
		err := s.flushLocked(sessionKey)
		l.Unlock()
		if err != nil {
			log.Printf("memory: flush session %q: %v", sessionKey, err)
		}
		return true
	})
}

func (s *JSONLStore) signalFlush() {
	select {
	case s.flushSignal <- struct{}{}:
	default:
	}
}

func (s *JSONLStore) flushLoop() {
	defer s.flushWG.Done()
	for {
		select {
		case <-s.stopCh:
			return
		case <-s.flushSignal:
			timer := time.NewTimer(pendingFlushDelay)
			select {
			case <-timer.C:
				s.flushAll()
			case <-s.stopCh:
				timer.Stop()
				return
			}
		}
	}
}

func (s *JSONLStore) GetHistory(
	_ context.Context, sessionKey string,
) ([]providers.Message, error) {
	l := s.sessionLock(sessionKey)
	l.Lock()
	defer l.Unlock()

	meta, err := s.readMeta(sessionKey)
	if err != nil {
		return nil, err
	}

	// Pass meta.Skip so readMessages skips those lines without
	// unmarshaling them — avoids wasted CPU on truncated messages.
	msgs, err := readMessages(s.jsonlPath(sessionKey), meta.Skip)
	if err != nil {
		return nil, err
	}

	// Include messages still waiting for the flush worker so callers observe
	// their own writes immediately. The flush worker holds this same shard
	// lock, so a batch is never present both on disk and in pending.
	if v, ok := s.pending.Load(sessionKey); ok {
		if pw, ok := v.(*pendingWrites); ok && len(pw.messages) > 0 {
			msgs = append(msgs, pw.messages...)
		}
	}

	return msgs, nil
}

func (s *JSONLStore) GetSummary(
	_ context.Context, sessionKey string,
) (string, error) {
	l := s.sessionLock(sessionKey)
	l.Lock()
	defer l.Unlock()

	meta, err := s.readMeta(sessionKey)
	if err != nil {
		return "", err
	}
	return meta.Summary, nil
}

func (s *JSONLStore) SetSummary(
	_ context.Context, sessionKey, summary string,
) error {
	l := s.sessionLock(sessionKey)
	l.Lock()
	defer l.Unlock()

	if err := s.flushLocked(sessionKey); err != nil {
		return err
	}
	meta, err := s.readMeta(sessionKey)
	if err != nil {
		return err
	}
	now := time.Now()
	if meta.CreatedAt.IsZero() {
		meta.CreatedAt = now
	}
	meta.Summary = summary
	meta.UpdatedAt = now

	return s.writeMeta(sessionKey, meta)
}

func (s *JSONLStore) TruncateHistory(
	_ context.Context, sessionKey string, keepLast int,
) error {
	l := s.sessionLock(sessionKey)
	l.Lock()
	defer l.Unlock()

	if err := s.flushLocked(sessionKey); err != nil {
		return err
	}
	meta, err := s.readMeta(sessionKey)
	if err != nil {
		return err
	}

	rawCount, retainedRawLines, scanErr := scanRetainedMessageLines(s.jsonlPath(sessionKey), meta.Skip)
	if scanErr != nil {
		return scanErr
	}
	meta.Count = rawCount
	if meta.Skip > meta.Count {
		meta.Skip = meta.Count
	}

	activeStart := sort.Search(len(retainedRawLines), func(i int) bool {
		return retainedRawLines[i] > meta.Skip
	})
	activeRetainedCount := len(retainedRawLines) - activeStart

	switch {
	case keepLast <= 0 || activeRetainedCount == 0:
		meta.Skip = meta.Count
	case keepLast < activeRetainedCount:
		activeRawLines := retainedRawLines[activeStart:]
		meta.Skip = activeRawLines[activeRetainedCount-keepLast-1]
	}
	meta.UpdatedAt = time.Now()

	return s.writeMeta(sessionKey, meta)
}

func (s *JSONLStore) SetHistory(
	_ context.Context,
	sessionKey string,
	history []providers.Message,
) error {
	history = messageutil.FilterInvalidHistoryMessages(history)

	l := s.sessionLock(sessionKey)
	l.Lock()
	defer l.Unlock()

	// Discard buffered appends instead of flushing data that is about to be
	// overwritten by rewriteJSONL.
	s.pending.Delete(sessionKey)
	meta, err := s.readMeta(sessionKey)
	if err != nil {
		return err
	}
	now := time.Now()
	if meta.CreatedAt.IsZero() {
		meta.CreatedAt = now
	}
	meta.Skip = 0
	meta.Count = len(history)
	meta.UpdatedAt = now

	for i := range history {
		if history[i].CreatedAt == nil {
			history[i].CreatedAt = &now
		}
	}

	// Write meta BEFORE rewriting the JSONL file. If we crash between
	// the two writes, meta has Skip=0 and the old file is still intact,
	// so GetHistory reads from line 1 — returning "too many" messages
	// rather than losing data. The next SetHistory call corrects this.
	err = s.writeMeta(sessionKey, meta)
	if err != nil {
		return err
	}

	return s.rewriteJSONL(sessionKey, history)
}

// MutateHistory atomically reads, mutates and rewrites one session while
// holding its shard lock. Pending appends are flushed first, so cleanup sees
// the same history an active writer would.
func (s *JSONLStore) MutateHistory(
	ctx context.Context,
	sessionKey string,
	fn func([]providers.Message) ([]providers.Message, error),
) error {
	if fn == nil {
		return fmt.Errorf("memory: nil history mutation")
	}
	l := s.sessionLock(sessionKey)
	l.Lock()
	defer l.Unlock()

	if err := s.flushLocked(sessionKey); err != nil {
		return err
	}
	meta, err := s.readMeta(sessionKey)
	if err != nil {
		return err
	}
	history, err := readMessages(s.jsonlPath(sessionKey), meta.Skip)
	if err != nil {
		return err
	}
	history, err = fn(history)
	if err != nil {
		return err
	}
	history = messageutil.FilterInvalidHistoryMessages(history)
	now := time.Now()
	if meta.CreatedAt.IsZero() {
		meta.CreatedAt = now
	}
	meta.Skip = 0
	meta.Count = len(history)
	meta.UpdatedAt = now
	for i := range history {
		if history[i].CreatedAt == nil {
			history[i].CreatedAt = &now
		}
	}
	if err := s.writeMeta(sessionKey, meta); err != nil {
		return err
	}
	if err := s.rewriteJSONL(sessionKey, history); err != nil {
		return err
	}
	return nil
}

// Compact physically rewrites the JSONL file, dropping all logically
// skipped lines. This reclaims disk space that accumulates after
// repeated TruncateHistory calls.
//
// It is safe to call at any time; if there is nothing to compact
// (skip == 0) the method returns immediately.
func (s *JSONLStore) Compact(
	_ context.Context, sessionKey string,
) error {
	l := s.sessionLock(sessionKey)
	l.Lock()
	defer l.Unlock()

	meta, err := s.readMeta(sessionKey)
	if err != nil {
		return err
	}
	if meta.Skip == 0 {
		// Nothing to compact. Leave queued messages to the flush worker so
		// the end-of-turn Save stays off the response path.
		return nil
	}

	if err := s.flushLocked(sessionKey); err != nil {
		return err
	}
	if meta, err = s.readMeta(sessionKey); err != nil {
		return err
	}

	// Read only the active messages, skipping truncated lines
	// without unmarshaling them.
	active, err := readMessages(s.jsonlPath(sessionKey), meta.Skip)
	if err != nil {
		return err
	}

	// Write meta BEFORE rewriting the JSONL file. If the process
	// crashes between the two writes, meta has Skip=0 and the old
	// (uncompacted) file is still intact, so GetHistory reads from
	// line 1 — returning previously-truncated messages rather than
	// losing data. The next Compact or TruncateHistory corrects this.
	meta.Skip = 0
	meta.Count = len(active)
	meta.UpdatedAt = time.Now()

	err = s.writeMeta(sessionKey, meta)
	if err != nil {
		return err
	}

	return s.rewriteJSONL(sessionKey, active)
}

// rewriteJSONL atomically replaces the JSONL file with the given messages
// using the project's standard WriteFileAtomic (temp + fsync + rename).
func (s *JSONLStore) rewriteJSONL(
	sessionKey string, msgs []providers.Message,
) error {
	msgs = messageutil.FilterInvalidHistoryMessages(msgs)

	var buf bytes.Buffer
	for i, msg := range msgs {
		line, err := json.Marshal(msg)
		if err != nil {
			return fmt.Errorf("memory: marshal message %d: %w", i, err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return fileutil.WriteFileAtomic(s.jsonlPath(sessionKey), buf.Bytes(), 0o600)
}
