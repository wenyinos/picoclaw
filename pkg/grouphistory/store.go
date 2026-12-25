// Package grouphistory implements the local IM group archive used by the
// group_history / group_file tools. It is intentionally independent from the
// long-term memory database: its schema and retention window are owned here,
// and a corrupted archive never blocks gateway startup or memory migration.
package grouphistory

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/media"
)

const (
	// DefaultRetentionDays is the rolling archive window.
	DefaultRetentionDays = 14
	// DefaultMaxFileBytes caps one archived attachment (100 MiB).
	DefaultMaxFileBytes int64 = 100 << 20
	// maxQueryPayload bounds one page's rendered text (~20 KiB).
	maxQueryPayload = 20 << 10
	// maxMessageChars truncates one stored message body.
	maxMessageChars = 8000
	// maxAttachmentsPerMessage bounds attachment rows per message.
	maxAttachmentsPerMessage = 20
	// downloadWorkers is the attachment copy concurrency.
	downloadWorkers = 2
)

// Store is the group archive.
type Store struct {
	db           *sql.DB
	root         string
	retention    time.Duration
	maxFileBytes int64
	now          func() time.Time

	queueMu sync.RWMutex
	closed  bool
	queue   chan captureJob
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	once    sync.Once
}

// Options configures Open.
type Options struct {
	// DBPath is the SQLite file. Empty uses <root>/group-history.db.
	DBPath string
	// Root is the directory holding the database and files/. Required when
	// DBPath is empty; otherwise the database directory is used.
	Root string
	// RetentionDays defaults to DefaultRetentionDays.
	RetentionDays int
	// MaxFileBytes defaults to DefaultMaxFileBytes.
	MaxFileBytes int64
	// Now is injectable for tests.
	Now func() time.Time
}

type captureJob struct {
	groupID     string
	messageRow  int64
	attachments []Attachment
}

// Attachment describes one downloadable/copyable inbound attachment.
type Attachment struct {
	// Key identifies the attachment inside the message (platform key).
	Key string
	// Name is the display filename.
	Name string
	// MIMEType is optional.
	MIMEType string
	// SizeBytes is optional (0 unknown).
	SizeBytes int64
	// LocalPath, when set, is copied directly (media-store resolved path).
	LocalPath string
	// Read, when set, produces the bytes. LocalPath wins when both are set.
	Read func(context.Context) (io.ReadCloser, error)
}

// Inbound is one message to archive.
type Inbound struct {
	Channel           string
	PlatformScope     string
	GroupID           string
	GroupName         string
	Capability        string
	PlatformMessageID string
	SenderID          string
	SenderName        string
	SentAt            time.Time
	Type              string
	Text              string
	ThreadID          string
	ReplyToMessageID  string
	Attachments       []Attachment
}

// Query selects archived messages or files.
type Query struct {
	Kind    string // messages | files
	From    time.Time
	To      time.Time
	Keyword string
	Cursor  string
	Limit   int
}

// Message is one query result.
type Message struct {
	ID            int64            `json:"id"`
	MessageID     string           `json:"message_id"`
	SenderID      string           `json:"sender_id,omitempty"`
	SenderName    string           `json:"sender_name,omitempty"`
	SentAt        time.Time        `json:"sent_at"`
	Type          string           `json:"type,omitempty"`
	Text          string           `json:"text,omitempty"`
	ThreadID      string           `json:"thread_id,omitempty"`
	ReplyTo       string           `json:"reply_to_message_id,omitempty"`
	Attachments   []AttachmentInfo `json:"attachments,omitempty"`
	TextTruncated bool             `json:"text_truncated,omitempty"`
}

// AttachmentInfo is one archived attachment.
type AttachmentInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	MIMEType  string `json:"mime_type,omitempty"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
}

// Result is one page.
type Result struct {
	Kind       string           `json:"kind"`
	GroupID    string           `json:"group_id"`
	Messages   []Message        `json:"messages,omitempty"`
	Files      []AttachmentInfo `json:"files,omitempty"`
	NextCursor string           `json:"next_cursor,omitempty"`
	Truncated  bool             `json:"truncated,omitempty"`
}

// Group describes one archived group.
type Group struct {
	GroupID   string    `json:"group_id"`
	Channel   string    `json:"channel"`
	Name      string    `json:"name,omitempty"`
	LastSeen  time.Time `json:"last_received_at,omitempty"`
	StartedAt time.Time `json:"recording_started_at,omitempty"`
}

var defaultStore struct {
	mu sync.RWMutex
	s  *Store
}

// SetDefault installs the process-wide archive used by channel capture.
func SetDefault(s *Store) {
	defaultStore.mu.Lock()
	defaultStore.s = s
	defaultStore.mu.Unlock()
}

// Default returns the process-wide archive, or nil.
func Default() *Store {
	defaultStore.mu.RLock()
	defer defaultStore.mu.RUnlock()
	return defaultStore.s
}

// CaptureEnabled reports whether the channel is in the declared capture set.
// Channels outside this list keep their previous behavior and never write to
// the archive.
func CaptureEnabled(channel string) bool {
	switch strings.ToLower(strings.TrimSpace(channel)) {
	case "telegram", "discord", "slack", "feishu", "qq", "dingtalk", "whatsapp", "whatsapp_native":
		return true
	default:
		return false
	}
}

// CaptureInbound records a group message using the default store. It is a
// no-op outside group conversations, for unsupported channels, or when the
// archive is unavailable. Media-store refs are resolved into local copies.
func CaptureInbound(channel string, msg bus.InboundMessage, store media.MediaStore) {
	if !CaptureEnabled(channel) {
		return
	}
	CaptureInboundMessage(channel, msg, store)
}

// CaptureInboundMessage records a group message using the default store without
// applying the CaptureEnabled name allowlist. Callers must gate capture via
// channel capability detection or CaptureEnabled. The instance name is kept as
// passed in channel.
func CaptureInboundMessage(channel string, msg bus.InboundMessage, store media.MediaStore) {
	s := Default()
	if s == nil {
		return
	}
	chatType := strings.ToLower(strings.TrimSpace(msg.Context.ChatType))
	if chatType != "group" && chatType != "channel" {
		return
	}
	groupID := strings.TrimSpace(msg.ChatID)
	if groupID == "" {
		return
	}
	text := strings.TrimSpace(msg.Content)
	attachments := make([]Attachment, 0, len(msg.Media))
	for i, ref := range msg.Media {
		att := Attachment{Key: fmt.Sprintf("media-%d", i), Name: fmt.Sprintf("attachment-%d", i)}
		if store != nil {
			if path, meta, err := store.ResolveWithMeta(ref); err == nil {
				att.LocalPath = path
				if meta.Filename != "" {
					att.Name = meta.Filename
				}
				att.MIMEType = meta.ContentType
				if info, statErr := os.Stat(path); statErr == nil {
					att.SizeBytes = info.Size()
				}
			}
		}
		attachments = append(attachments, att)
	}
	if text == "" && len(attachments) == 0 {
		return
	}
	sentAt := s.nowTime()
	in := Inbound{
		Channel: channel,
		// Group identity is already isolated by the channel instance name; the
		// account field is not carried in tool context, so keep the scope empty
		// so capture and query resolve the same group row.
		PlatformScope:     "",
		GroupID:           groupID,
		PlatformMessageID: msg.MessageID,
		SenderID:          msg.SenderID,
		SenderName:        msg.Sender.DisplayName,
		SentAt:            sentAt,
		Type:              "text",
		Text:              text,
		ThreadID:          msg.Context.TopicID,
		ReplyToMessageID:  msg.Context.ReplyToMessageID,
		Attachments:       attachments,
	}
	if len(attachments) > 0 {
		in.Type = "attachment"
	}
	if err := s.Capture(in); err != nil {
		logger.WarnCF("group-history", "capture failed", map[string]any{
			"channel": channel,
			"chat_id": groupID,
			"error":   err.Error(),
		})
	}
}

// Open opens or creates the archive.
func Open(opts Options) (*Store, error) {
	if opts.DBPath == "" && opts.Root == "" {
		return nil, errors.New("grouphistory: root or db_path is required")
	}
	root := strings.TrimSpace(opts.Root)
	if root == "" {
		root = filepath.Dir(opts.DBPath)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("grouphistory: create root: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "files"), 0o700); err != nil {
		return nil, fmt.Errorf("grouphistory: create files dir: %w", err)
	}
	dbPath := strings.TrimSpace(opts.DBPath)
	if dbPath == "" {
		dbPath = filepath.Join(root, "group-history.db")
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("grouphistory: open db: %w", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=3000; PRAGMA foreign_keys=ON;`); err != nil {
		db.Close()
		return nil, fmt.Errorf("grouphistory: pragma: %w", err)
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	store := &Store{
		db:           db,
		root:         root,
		retention:    time.Duration(effectiveDays(opts.RetentionDays)) * 24 * time.Hour,
		maxFileBytes: opts.MaxFileBytes,
		now:          nowFn,
		queue:        make(chan captureJob, 64),
	}
	if store.maxFileBytes <= 0 {
		store.maxFileBytes = DefaultMaxFileBytes
	}
	if err := store.initSchema(); err != nil {
		db.Close()
		return nil, err
	}
	store.ctx, store.cancel = context.WithCancel(context.Background())
	for i := 0; i < downloadWorkers; i++ {
		store.wg.Add(1)
		go store.worker()
	}
	store.wg.Add(1)
	go store.sweeper()
	if err := os.Chmod(dbPath, 0o600); err != nil {
		// Non-fatal on filesystems without POSIX modes.
		logger.DebugCF("group-history", "chmod db failed", map[string]any{"error": err.Error()})
	}
	return store, nil
}

func effectiveDays(days int) int {
	if days <= 0 {
		return DefaultRetentionDays
	}
	return days
}

func (s *Store) initSchema() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS groups (
			id TEXT PRIMARY KEY,
			channel TEXT NOT NULL,
			platform_scope TEXT NOT NULL DEFAULT '',
			platform_group_id TEXT NOT NULL,
			name TEXT,
			recording_started_at INTEGER NOT NULL,
			last_received_at INTEGER,
			capability TEXT,
			UNIQUE(channel, platform_scope, platform_group_id)
		)`,
		`CREATE TABLE IF NOT EXISTS messages (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			group_id TEXT NOT NULL,
			platform_message_id TEXT NOT NULL,
			sender_id TEXT,
			sender_name TEXT,
			sent_at INTEGER NOT NULL,
			received_at INTEGER NOT NULL,
			type TEXT,
			text TEXT,
			thread_id TEXT,
			reply_to_message_id TEXT,
			UNIQUE(group_id, platform_message_id)
		)`,
		`CREATE INDEX IF NOT EXISTS messages_group_time ON messages(group_id, sent_at)`,
		`CREATE INDEX IF NOT EXISTS messages_sent_at ON messages(sent_at)`,
		`CREATE TABLE IF NOT EXISTS attachments (
			id TEXT PRIMARY KEY,
			message_id INTEGER NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
			source_attachment_key TEXT NOT NULL,
			name TEXT,
			mime_type TEXT,
			size_bytes INTEGER,
			relative_path TEXT,
			status TEXT NOT NULL DEFAULT 'pending',
			last_error TEXT,
			created_at INTEGER NOT NULL,
			UNIQUE(message_id, source_attachment_key)
		)`,
		`CREATE INDEX IF NOT EXISTS attachments_message ON attachments(message_id)`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("grouphistory: init schema: %w", err)
		}
	}
	return nil
}

// Close stops workers and closes the database.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	s.once.Do(func() {
		if s.cancel != nil {
			s.cancel()
		}
		s.queueMu.Lock()
		s.closed = true
		close(s.queue)
		s.queueMu.Unlock()
		s.wg.Wait()
		if s.db != nil {
			_ = s.db.Close()
		}
	})
	return nil
}

// Root returns the archive directory.
func (s *Store) Root() string { return s.root }

// RetentionDays returns the current window in days.
func (s *Store) RetentionDays() int { return int(s.retention / (24 * time.Hour)) }

func (s *Store) nowTime() time.Time {
	if s != nil && s.now != nil {
		return s.now()
	}
	return time.Now()
}

func groupIDFor(channel, scope, groupID string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(channel) + "\x00" + scope + "\x00" + groupID))
	return "g_" + hex.EncodeToString(sum[:12])
}

func (s *Store) ensureGroupTx(tx *sql.Tx, in Inbound, now time.Time) (string, error) {
	id := groupIDFor(in.Channel, in.PlatformScope, in.GroupID)
	_, err := tx.Exec(
		`INSERT INTO groups (id, channel, platform_scope, platform_group_id, name, recording_started_at, last_received_at, capability)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(channel, platform_scope, platform_group_id) DO UPDATE SET
			name = COALESCE(NULLIF(excluded.name, ''), groups.name),
			last_received_at = excluded.last_received_at,
			capability = COALESCE(NULLIF(excluded.capability, ''), groups.capability)`,
		id,
		in.Channel,
		in.PlatformScope,
		in.GroupID,
		in.GroupName,
		now.Unix(),
		now.Unix(),
		in.Capability,
	)
	if err != nil {
		return "", fmt.Errorf("grouphistory: ensure group: %w", err)
	}
	return id, nil
}

// truncateRunes truncates s to at most maxRunes Unicode code points without
// splitting a multi-byte UTF-8 sequence.
func truncateRunes(s string, maxRunes int) (string, bool) {
	if maxRunes <= 0 {
		return "", s != ""
	}
	if len(s) <= maxRunes {
		return s, false
	}
	count := 0
	for i := range s {
		if count == maxRunes {
			return s[:i], true
		}
		count++
	}
	return s, false
}

// Capture stores one message and queues attachment copies.
func (s *Store) Capture(in Inbound) error {
	if s == nil {
		return nil
	}
	now := s.nowTime()
	cutoff := now.Add(-s.retention)
	sent := in.SentAt
	if sent.IsZero() {
		sent = now
	}
	if sent.Before(cutoff) {
		return nil
	}
	text, _ := truncateRunes(in.Text, maxMessageChars)
	platformID := strings.TrimSpace(in.PlatformMessageID)
	if platformID == "" {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%d|%s", in.Channel, in.GroupID, sent.UnixNano(), text)))
		platformID = "synth_" + hex.EncodeToString(sum[:10])
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("grouphistory: begin capture tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	groupID, err := s.ensureGroupTx(tx, in, now)
	if err != nil {
		return err
	}
	res, err := tx.Exec(
		`INSERT INTO messages
		(group_id, platform_message_id, sender_id, sender_name, sent_at, received_at, type, text, thread_id, reply_to_message_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(group_id, platform_message_id) DO NOTHING`,
		groupID,
		platformID,
		in.SenderID,
		in.SenderName,
		sent.Unix(),
		now.Unix(),
		in.Type,
		text,
		in.ThreadID,
		in.ReplyToMessageID,
	)
	if err != nil {
		return fmt.Errorf("grouphistory: insert message: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("grouphistory: rows affected: %w", err)
	}
	if affected == 0 {
		// Duplicate message; commit group metadata update without attaching or queuing.
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("grouphistory: commit duplicate capture tx: %w", err)
		}
		committed = true
		return nil
	}
	rowID, err := res.LastInsertId()
	if err != nil || rowID == 0 {
		if err != nil {
			return fmt.Errorf("grouphistory: last insert id: %w", err)
		}
		return fmt.Errorf("grouphistory: last insert id returned 0")
	}
	attachments := in.Attachments
	if len(attachments) > maxAttachmentsPerMessage {
		attachments = attachments[:maxAttachmentsPerMessage]
	}
	for _, att := range attachments {
		attID := attachmentID(groupID, platformID, att.Key)
		_, err := tx.Exec(`INSERT OR IGNORE INTO attachments
			(id, message_id, source_attachment_key, name, mime_type, size_bytes, status, created_at)
			VALUES (?, ?, ?, ?, ?, ?, 'pending', ?)`,
			attID, rowID, att.Key, att.Name, att.MIMEType, att.SizeBytes, now.Unix())
		if err != nil {
			return fmt.Errorf("grouphistory: insert attachment: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("grouphistory: commit capture tx: %w", err)
	}
	committed = true
	if len(attachments) == 0 {
		return nil
	}
	s.queueMu.RLock()
	if !s.closed {
		select {
		case s.queue <- captureJob{groupID: groupID, messageRow: rowID, attachments: attachments}:
		default:
			logger.WarnCF("group-history", "attachment queue full; skipping copy", map[string]any{
				"group_id": groupID,
				"row":      rowID,
			})
		}
	}
	s.queueMu.RUnlock()
	return nil
}

func attachmentID(groupID, platformMessageID, key string) string {
	sum := sha256.Sum256([]byte(groupID + "\x00" + platformMessageID + "\x00" + key))
	return "a_" + hex.EncodeToString(sum[:12])
}

func (s *Store) worker() {
	defer s.wg.Done()
	for {
		select {
		case <-s.ctx.Done():
			return
		case job, ok := <-s.queue:
			if !ok {
				return
			}
			s.copyAttachments(job)
		}
	}
}

func (s *Store) copyAttachments(job captureJob) {
	var groupChat string
	if err := s.db.QueryRow(`SELECT platform_group_id FROM groups WHERE id = ?`, job.groupID).
		Scan(&groupChat); err != nil {
		return
	}
	dir := filepath.Join(s.root, "files", job.groupID, fmt.Sprintf("%d", job.messageRow))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		s.markAttachments(job, "failed", err.Error())
		return
	}
	// The capture path uses the platform message ID for attachment IDs;
	// resolve it once from the row to stay consistent without querying per attachment.
	var platformID string
	_ = s.db.QueryRow(`SELECT platform_message_id FROM messages WHERE id = ?`, job.messageRow).Scan(&platformID)
	for _, att := range job.attachments {
		attID := attachmentID(job.groupID, fmt.Sprintf("%d", job.messageRow), att.Key)
		if att.Key == "" {
			attID = attachmentID(job.groupID, fmt.Sprintf("%d", job.messageRow), "media")
		}
		if platformID != "" {
			attID = attachmentID(job.groupID, platformID, att.Key)
		}
		dest := filepath.Join(dir, attID)
		size, err := s.copyOne(att, dest)
		if err != nil {
			s.markAttachment(attID, "failed", err.Error())
			continue
		}
		if size > s.maxFileBytes {
			_ = os.Remove(dest)
			s.markAttachment(attID, "failed", "attachment exceeds archive limit")
			continue
		}
		rel, _ := filepath.Rel(s.root, dest)
		if _, err := s.db.Exec(
			`UPDATE attachments SET status='ready', size_bytes=?, relative_path=?, last_error=NULL WHERE id=?`,
			size,
			rel,
			attID,
		); err != nil {
			logger.WarnCF("group-history", "mark attachment failed", map[string]any{"error": err.Error()})
		}
	}
}

func (s *Store) copyOne(att Attachment, dest string) (int64, error) {
	if att.LocalPath != "" {
		src, err := os.Open(att.LocalPath)
		if err != nil {
			return 0, err
		}
		defer src.Close()
		return s.writeLimited(dest, src)
	}
	if att.Read != nil {
		rc, err := att.Read(s.ctx)
		if err != nil {
			return 0, err
		}
		defer rc.Close()
		return s.writeLimited(dest, rc)
	}
	return 0, errors.New("attachment has no source")
}

func (s *Store) writeLimited(dest string, src io.Reader) (int64, error) {
	f, err := os.OpenFile(dest+".part", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, err
	}
	limited := io.LimitReader(src, s.maxFileBytes+1)
	n, copyErr := io.Copy(f, limited)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(dest + ".part")
		return 0, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dest + ".part")
		return 0, closeErr
	}
	if n > s.maxFileBytes {
		_ = os.Remove(dest + ".part")
		return 0, errors.New("attachment exceeds archive limit")
	}
	if err := os.Rename(dest+".part", dest); err != nil {
		_ = os.Remove(dest + ".part")
		return 0, err
	}
	return n, nil
}

func (s *Store) markAttachments(job captureJob, status, msg string) {
	var platformID string
	_ = s.db.QueryRow(`SELECT platform_message_id FROM messages WHERE id = ?`, job.messageRow).Scan(&platformID)
	for _, att := range job.attachments {
		s.markAttachment(attachmentID(job.groupID, platformID, att.Key), status, msg)
	}
}

func (s *Store) markAttachment(id, status, msg string) {
	if id == "" {
		return
	}
	_, _ = s.db.Exec(`UPDATE attachments SET status=?, last_error=? WHERE id=?`, status, msg, id)
}
