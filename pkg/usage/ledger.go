package usage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
)

const (
	defaultQueueCapacity = 512
	defaultBusyTimeoutMS = 5000
	dbFileMode           = 0o600
	dbDirMode            = 0o700
	dateLayoutUTC        = "2006-01-02"
)

// Record represents one LLM token usage accounting record.
type Record struct {
	Timestamp           time.Time `json:"timestamp"`
	Provider            string    `json:"provider"`
	Model               string    `json:"model"`
	AgentID             string    `json:"agent_id"`
	Channel             string    `json:"channel"`
	SessionKey          string    `json:"session_key"`
	Purpose             string    `json:"purpose"`
	PromptTokens        int       `json:"prompt_tokens"`
	CompletionTokens    int       `json:"completion_tokens"`
	TotalTokens         int       `json:"total_tokens"`
	CacheReadTokens     int       `json:"cache_read_tokens"`
	CacheCreationTokens int       `json:"cache_creation_tokens"`
}

// Bucket aggregates token usage for one grouping dimension (model/provider/purpose).
type Bucket struct {
	Key                 string `json:"key"`
	Requests            int64  `json:"requests"`
	PromptTokens        int64  `json:"prompt_tokens"`
	CompletionTokens    int64  `json:"completion_tokens"`
	TotalTokens         int64  `json:"total_tokens"`
	CacheReadTokens     int64  `json:"cache_read_tokens"`
	CacheCreationTokens int64  `json:"cache_creation_tokens"`
}

// Summary aggregates token usage over a requested time window.
type Summary struct {
	Window              string   `json:"window"`
	SinceUnixMS         int64    `json:"since_unix_ms,omitempty"`
	Requests            int64    `json:"requests"`
	PromptTokens        int64    `json:"prompt_tokens"`
	CompletionTokens    int64    `json:"completion_tokens"`
	TotalTokens         int64    `json:"total_tokens"`
	CacheReadTokens     int64    `json:"cache_read_tokens"`
	CacheCreationTokens int64    `json:"cache_creation_tokens"`
	DailyTotalTokens    int64    `json:"daily_total_tokens"`
	ByModel             []Bucket `json:"by_model"`
	ByProvider          []Bucket `json:"by_provider"`
	ByPurpose           []Bucket `json:"by_purpose"`
}

// Ledger persists token usage events in a standalone SQLite database.
type Ledger struct {
	db      *sql.DB
	path    string
	nowFn   func() time.Time
	queue   chan writeItem
	done    chan struct{}
	closeMu sync.Mutex
	closed  bool
	dropped atomic.Int64

	dailyMu    sync.Mutex
	dailyDay   string
	dailyTotal int64
}

type writeItem struct {
	rec   Record
	flush chan struct{}
}

// DefaultDBPath returns <home>/state/token-usage.db.
func DefaultDBPath(home string) string {
	return filepath.Join(home, "state", "token-usage.db")
}

// Open opens or creates the standalone token usage SQLite ledger at path.
func Open(path string) (*Ledger, error) {
	return openWithClock(path, time.Now)
}

func openWithClock(path string, nowFn func() time.Time) (*Ledger, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("usage: empty database path")
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	if err := os.MkdirAll(filepath.Dir(path), dbDirMode); err != nil {
		return nil, fmt.Errorf("usage: create state dir: %w", err)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("usage: open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	for _, pragma := range []string{
		fmt.Sprintf("PRAGMA busy_timeout=%d", defaultBusyTimeoutMS),
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=NORMAL",
	} {
		if _, err := db.Exec(pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("usage: %s: %w", pragma, err)
		}
	}

	if err := initSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}

	if err := ensureFileMode(path, dbFileMode); err != nil {
		_ = db.Close()
		return nil, err
	}

	l := &Ledger{
		db:    db,
		path:  path,
		nowFn: nowFn,
		queue: make(chan writeItem, defaultQueueCapacity),
		done:  make(chan struct{}),
	}

	today := nowFn().UTC()
	l.dailyDay = today.Format(dateLayoutUTC)
	if total, err := queryDayTotal(context.Background(), db, today); err == nil {
		l.dailyTotal = total
	}

	go l.runWriter()
	return l, nil
}

func initSchema(db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS token_usage (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			timestamp INTEGER NOT NULL,
			provider TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			agent_id TEXT NOT NULL DEFAULT '',
			channel TEXT NOT NULL DEFAULT '',
			session_key TEXT NOT NULL DEFAULT '',
			purpose TEXT NOT NULL DEFAULT '',
			prompt_tokens INTEGER NOT NULL DEFAULT 0,
			completion_tokens INTEGER NOT NULL DEFAULT 0,
			total_tokens INTEGER NOT NULL DEFAULT 0,
			cache_read_tokens INTEGER NOT NULL DEFAULT 0,
			cache_creation_tokens INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS idx_token_usage_ts ON token_usage(timestamp)`,
		`CREATE INDEX IF NOT EXISTS idx_token_usage_model ON token_usage(model)`,
		`CREATE INDEX IF NOT EXISTS idx_token_usage_purpose ON token_usage(purpose)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("usage: init schema: %w", err)
		}
	}
	return nil
}

func ensureFileMode(path string, mode os.FileMode) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("usage: stat database: %w", err)
	}
	if err := os.Chmod(path, mode); err != nil {
		return fmt.Errorf("usage: chmod database: %w", err)
	}
	return nil
}

func (l *Ledger) normalizeRecord(rec Record) Record {
	if rec.Timestamp.IsZero() {
		rec.Timestamp = l.nowFn()
	}
	rec.Provider = strings.TrimSpace(rec.Provider)
	rec.Model = strings.TrimSpace(rec.Model)
	rec.AgentID = strings.TrimSpace(rec.AgentID)
	rec.Channel = strings.TrimSpace(rec.Channel)
	rec.SessionKey = strings.TrimSpace(rec.SessionKey)
	rec.Purpose = strings.TrimSpace(rec.Purpose)
	if rec.Purpose == "" {
		rec.Purpose = "chat"
	}
	if rec.TotalTokens <= 0 && (rec.PromptTokens > 0 || rec.CompletionTokens > 0) {
		rec.TotalTokens = rec.PromptTokens + rec.CompletionTokens
	}
	return rec
}

func (l *Ledger) addDailyTokens(ts time.Time, tokens int64) {
	if tokens <= 0 {
		return
	}
	nowDay := l.nowFn().UTC().Format(dateLayoutUTC)
	recDay := ts.UTC().Format(dateLayoutUTC)
	l.dailyMu.Lock()
	defer l.dailyMu.Unlock()
	if l.dailyDay != nowDay {
		l.dailyDay = nowDay
		l.dailyTotal = 0
	}
	if recDay == nowDay {
		l.dailyTotal += tokens
	}
}

// DailyTotal returns the accumulated tokens recorded for the current UTC day.
func (l *Ledger) DailyTotal() int64 {
	if l == nil {
		return 0
	}
	nowDay := l.nowFn().UTC().Format(dateLayoutUTC)
	l.dailyMu.Lock()
	defer l.dailyMu.Unlock()
	if l.dailyDay != nowDay {
		l.dailyDay = nowDay
		l.dailyTotal = 0
	}
	return l.dailyTotal
}

// Dropped returns how many async writes were dropped because the queue was full.
func (l *Ledger) Dropped() int64 {
	if l == nil {
		return 0
	}
	return l.dropped.Load()
}

// Record enqueues one usage record asynchronously without blocking hot paths.
func (l *Ledger) Record(rec Record) {
	if l == nil {
		return
	}
	rec = l.normalizeRecord(rec)
	if rec.TotalTokens <= 0 && rec.PromptTokens <= 0 && rec.CompletionTokens <= 0 &&
		rec.CacheReadTokens <= 0 && rec.CacheCreationTokens <= 0 {
		return
	}
	l.addDailyTokens(rec.Timestamp, int64(rec.TotalTokens))

	l.closeMu.Lock()
	if l.closed {
		l.closeMu.Unlock()
		return
	}
	select {
	case l.queue <- writeItem{rec: rec}:
	default:
		l.dropped.Add(1)
	}
	l.closeMu.Unlock()
}

// RecordSync writes one usage record synchronously to SQLite.
func (l *Ledger) RecordSync(ctx context.Context, rec Record) error {
	if l == nil {
		return nil
	}
	rec = l.normalizeRecord(rec)
	if rec.TotalTokens <= 0 && rec.PromptTokens <= 0 && rec.CompletionTokens <= 0 &&
		rec.CacheReadTokens <= 0 && rec.CacheCreationTokens <= 0 {
		return nil
	}
	if err := insertRecord(ctx, l.db, rec); err != nil {
		return err
	}
	l.addDailyTokens(rec.Timestamp, int64(rec.TotalTokens))
	return nil
}

// Flush blocks until all previously queued async writes have been persisted.
func (l *Ledger) Flush() {
	if l == nil {
		return
	}
	ack := make(chan struct{})
	l.closeMu.Lock()
	if l.closed {
		l.closeMu.Unlock()
		return
	}
	l.queue <- writeItem{flush: ack}
	l.closeMu.Unlock()
	<-ack
}

// Close flushes queued records and closes the SQLite database.
func (l *Ledger) Close() error {
	if l == nil {
		return nil
	}
	l.closeMu.Lock()
	if l.closed {
		l.closeMu.Unlock()
		return nil
	}
	l.closed = true
	close(l.queue)
	l.closeMu.Unlock()

	<-l.done
	if err := l.db.Close(); err != nil {
		return fmt.Errorf("usage: close sqlite: %w", err)
	}
	return nil
}

func (l *Ledger) runWriter() {
	defer close(l.done)
	for item := range l.queue {
		if item.flush != nil {
			close(item.flush)
			continue
		}
		_ = insertRecord(context.Background(), l.db, item.rec)
	}
}

func insertRecord(ctx context.Context, db *sql.DB, rec Record) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO token_usage (
			timestamp, provider, model, agent_id, channel, session_key, purpose,
			prompt_tokens, completion_tokens, total_tokens, cache_read_tokens, cache_creation_tokens
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		rec.Timestamp.UTC().UnixMilli(),
		rec.Provider,
		rec.Model,
		rec.AgentID,
		rec.Channel,
		rec.SessionKey,
		rec.Purpose,
		rec.PromptTokens,
		rec.CompletionTokens,
		rec.TotalTokens,
		rec.CacheReadTokens,
		rec.CacheCreationTokens,
	)
	if err != nil {
		return fmt.Errorf("usage: insert record: %w", err)
	}
	return nil
}

// QuerySummary aggregates usage from the live ledger for the given window ("24h", "7d", "30d", "all").
func (l *Ledger) QuerySummary(ctx context.Context, window string) (*Summary, error) {
	if l == nil {
		return emptySummary(normalizeWindow(window)), nil
	}
	return querySummaryDB(ctx, l.db, window, l.nowFn())
}

// QuerySummaryFromFile opens path in read-only mode and returns aggregated usage.
// If the database file does not exist yet, an empty summary is returned without error.
func QuerySummaryFromFile(ctx context.Context, path, window string) (*Summary, error) {
	return querySummaryFromFileWithClock(ctx, path, window, time.Now())
}

func querySummaryFromFileWithClock(ctx context.Context, path, window string, now time.Time) (*Summary, error) {
	normalized := normalizeWindow(window)
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return emptySummary(normalized), nil
		}
		return nil, fmt.Errorf("usage: stat database: %w", err)
	}
	dsn := "file:" + filepath.ToSlash(path) + "?mode=ro"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("usage: open readonly sqlite: %w", err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, fmt.Sprintf("PRAGMA busy_timeout=%d", defaultBusyTimeoutMS)); err != nil {
		return nil, fmt.Errorf("usage: set busy_timeout: %w", err)
	}
	return querySummaryDB(ctx, db, normalized, now)
}

func normalizeWindow(window string) string {
	switch strings.ToLower(strings.TrimSpace(window)) {
	case "", "24h", "1d":
		return "24h"
	case "7d":
		return "7d"
	case "30d":
		return "30d"
	case "all":
		return "all"
	default:
		return "24h"
	}
}

func windowSinceUnixMS(window string, now time.Time) int64 {
	switch window {
	case "24h":
		return now.UTC().Add(-24 * time.Hour).UnixMilli()
	case "7d":
		return now.UTC().Add(-7 * 24 * time.Hour).UnixMilli()
	case "30d":
		return now.UTC().Add(-30 * 24 * time.Hour).UnixMilli()
	case "all":
		return 0
	default:
		return now.UTC().Add(-24 * time.Hour).UnixMilli()
	}
}

func emptySummary(window string) *Summary {
	return &Summary{
		Window:     window,
		ByModel:    []Bucket{},
		ByProvider: []Bucket{},
		ByPurpose:  []Bucket{},
	}
}

func queryDayTotal(ctx context.Context, db *sql.DB, now time.Time) (int64, error) {
	u := now.UTC()
	start := time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC).UnixMilli()
	var total int64
	err := db.QueryRowContext(
		ctx,
		`SELECT COALESCE(SUM(total_tokens), 0) FROM token_usage WHERE timestamp >= ?`,
		start,
	).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("usage: query daily total: %w", err)
	}
	return total, nil
}

func querySummaryDB(ctx context.Context, db *sql.DB, window string, now time.Time) (*Summary, error) {
	normalized := normalizeWindow(window)
	since := windowSinceUnixMS(normalized, now)
	summary := emptySummary(normalized)
	summary.SinceUnixMS = since

	err := db.QueryRowContext(ctx, `
		SELECT
			COUNT(*),
			COALESCE(SUM(prompt_tokens), 0),
			COALESCE(SUM(completion_tokens), 0),
			COALESCE(SUM(total_tokens), 0),
			COALESCE(SUM(cache_read_tokens), 0),
			COALESCE(SUM(cache_creation_tokens), 0)
		FROM token_usage
		WHERE timestamp >= ?
	`, since).Scan(
		&summary.Requests,
		&summary.PromptTokens,
		&summary.CompletionTokens,
		&summary.TotalTokens,
		&summary.CacheReadTokens,
		&summary.CacheCreationTokens,
	)
	if err != nil {
		return nil, fmt.Errorf("usage: query totals: %w", err)
	}

	daily, err := queryDayTotal(ctx, db, now)
	if err != nil {
		return nil, err
	}
	summary.DailyTotalTokens = daily

	if summary.ByModel, err = queryBuckets(ctx, db, "model", since); err != nil {
		return nil, err
	}
	if summary.ByProvider, err = queryBuckets(ctx, db, "provider", since); err != nil {
		return nil, err
	}
	if summary.ByPurpose, err = queryBuckets(ctx, db, "purpose", since); err != nil {
		return nil, err
	}

	return summary, nil
}

func queryBuckets(ctx context.Context, db *sql.DB, column string, since int64) ([]Bucket, error) {
	var query string
	switch column {
	case "model":
		query = `
			SELECT COALESCE(NULLIF(model, ''), 'unknown'),
				COUNT(*),
				COALESCE(SUM(prompt_tokens), 0),
				COALESCE(SUM(completion_tokens), 0),
				COALESCE(SUM(total_tokens), 0),
				COALESCE(SUM(cache_read_tokens), 0),
				COALESCE(SUM(cache_creation_tokens), 0)
			FROM token_usage
			WHERE timestamp >= ?
			GROUP BY 1
			ORDER BY SUM(total_tokens) DESC, 1 ASC
			LIMIT 50`
	case "provider":
		query = `
			SELECT COALESCE(NULLIF(provider, ''), 'unknown'),
				COUNT(*),
				COALESCE(SUM(prompt_tokens), 0),
				COALESCE(SUM(completion_tokens), 0),
				COALESCE(SUM(total_tokens), 0),
				COALESCE(SUM(cache_read_tokens), 0),
				COALESCE(SUM(cache_creation_tokens), 0)
			FROM token_usage
			WHERE timestamp >= ?
			GROUP BY 1
			ORDER BY SUM(total_tokens) DESC, 1 ASC
			LIMIT 50`
	case "purpose":
		query = `
			SELECT COALESCE(NULLIF(purpose, ''), 'chat'),
				COUNT(*),
				COALESCE(SUM(prompt_tokens), 0),
				COALESCE(SUM(completion_tokens), 0),
				COALESCE(SUM(total_tokens), 0),
				COALESCE(SUM(cache_read_tokens), 0),
				COALESCE(SUM(cache_creation_tokens), 0)
			FROM token_usage
			WHERE timestamp >= ?
			GROUP BY 1
			ORDER BY SUM(total_tokens) DESC, 1 ASC
			LIMIT 50`
	default:
		return nil, fmt.Errorf("usage: unsupported bucket column %q", column)
	}

	rows, err := db.QueryContext(ctx, query, since)
	if err != nil {
		return nil, fmt.Errorf("usage: query buckets by %s: %w", column, err)
	}
	defer func() { _ = rows.Close() }()

	buckets := []Bucket{}
	for rows.Next() {
		var b Bucket
		if err := rows.Scan(
			&b.Key,
			&b.Requests,
			&b.PromptTokens,
			&b.CompletionTokens,
			&b.TotalTokens,
			&b.CacheReadTokens,
			&b.CacheCreationTokens,
		); err != nil {
			return nil, fmt.Errorf("usage: scan bucket by %s: %w", column, err)
		}
		buckets = append(buckets, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("usage: iterate buckets by %s: %w", column, err)
	}
	return buckets, nil
}
