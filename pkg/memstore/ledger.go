package memstore

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ForgetLedger is the independent, append-only journal for accepted forget
// obligations. It deliberately lives outside memory.db: restoring an older
// database (or losing its outbox) must not resurrect forgotten content.
//
// The ledger never stores memory text. Selectors are versioned HMAC digests;
// target manifests only carry identifiers and locating hints.
type ForgetLedger struct {
	db        *sql.DB
	path      string
	uuid      string
	keyID     string
	key       []byte
	keys      map[string][]byte
	mu        sync.RWMutex
	changeSeq atomic.Int64
}

// OriginRetraction is a durable journal record proving a trusted source event
// was retracted. Replaying it on restore keeps older backups from resurrecting
// retracted origins.
type OriginRetraction struct {
	Seq           int64  `json:"seq"`
	LedgerUUID    string `json:"ledger_uuid"`
	EventID       string `json:"event_id"`
	DomainID      string `json:"domain_id,omitempty"`
	LocatorDigest string `json:"locator_digest,omitempty"`
	KeyID         string `json:"key_id,omitempty"`
	Status        string `json:"status"`
	CreatedAt     int64  `json:"created_at"`
	UpdatedAt     int64  `json:"updated_at,omitempty"`
}

// ChangeSeq increases after every committed write to forget_journal or
// forget_receipts, allowing callers to invalidate read caches safely.
func (l *ForgetLedger) ChangeSeq() int64 {
	if l == nil {
		return 0
	}
	return l.changeSeq.Load()
}

// ForgetIntent is one journal row.
type ForgetIntent struct {
	Seq            int64  `json:"seq"`
	LedgerUUID     string `json:"ledger_uuid"`
	RequestID      string `json:"request_id"`
	Namespace      string `json:"namespace,omitempty"`
	DomainID       string `json:"domain_id,omitempty"`
	ScopeJSON      string `json:"scope_json,omitempty"`
	SelectorType   string `json:"selector_type"`
	SelectorDigest string `json:"selector_digest"`
	HashVersion    string `json:"hash_version"`
	KeyID          string `json:"key_id,omitempty"`
	TargetManifest string `json:"target_manifest,omitempty"`
	Status         string `json:"status"`
	AppliedSeq     int64  `json:"applied_seq,omitempty"`
	BlockedReason  string `json:"blocked_reason,omitempty"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at,omitempty"`
}

// ForgetManifestVersionV2 adds per-target domain and revision proofs. The
// legacy EntryIDs field remains populated for older binaries and for cleanup
// jobs that only need the target IDs.
const ForgetManifestVersionV2 = 2

// ForgetTarget is one replay target with the proof captured at preview time.
// An empty expected revision marks a legacy target that can only be replayed
// after its content HMAC matches the ledger selector.
type ForgetTarget struct {
	EntryID          string `json:"entry_id"`
	DomainID         string `json:"domain_id,omitempty"`
	ExpectedRevision int64  `json:"expected_revision,omitempty"`
}

// ForgetTargetManifest is the minimal set of identifiers needed to replay a
// cleanup without the deleted rows: entry ids, relationship-state keys,
// content digests (never text) and message locators.
type ForgetTargetManifest struct {
	Version          int             `json:"version,omitempty"`
	Targets          []ForgetTarget  `json:"targets,omitempty"`
	EntryIDs         []string        `json:"entry_ids,omitempty"`
	RelationshipKeys []string        `json:"relationship_keys,omitempty"`
	CapsuleIDs       []string        `json:"capsule_ids,omitempty"`
	OriginEventIDs   []string        `json:"origin_event_ids,omitempty"`
	Locators         []SourceLocator `json:"locators,omitempty"`
}

// LedgerPathFor derives the ledger path next to the database file.
func LedgerPathFor(dbPath string) string {
	return filepath.Join(filepath.Dir(dbPath), "forget-ledger.db")
}

// OpenForgetLedger opens or creates the independent ledger. The HMAC key is
// generated once, stored in the ledger, and never leaves the host.
func OpenForgetLedger(path string) (*ForgetLedger, error) {
	return openForgetLedger(path, true)
}

// OpenExistingForgetLedger opens a ledger that must already exist and carry a
// complete identity. A missing or damaged ledger is an error: silently creating
// a new empty identity would invalidate every historical HMAC selector.
func OpenExistingForgetLedger(path string) (*ForgetLedger, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("memstore: empty ledger path")
	}
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("memstore: forget ledger missing: %w", err)
	}
	return openForgetLedger(path, false)
}

func openForgetLedger(path string, allowCreate bool) (*ForgetLedger, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("memstore: empty ledger path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("memstore: ledger dir: %w", err)
	}
	dsn := path
	separator := "?"
	if strings.Contains(dsn, "?") {
		separator = "&"
	}
	dsn += separator + "_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("memstore: ledger open: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	for _, pragma := range []string{
		"PRAGMA busy_timeout=5000",
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=FULL", // the ledger must survive a host crash
	} {
		var err error
		for attempt := 0; attempt < 20; attempt++ {
			_, err = db.Exec(pragma)
			if err == nil || !strings.Contains(err.Error(), "database is locked") {
				break
			}
			// Ledger open has no caller context; cap the retry sleep so callers
			// are never blocked for long when the ledger is busy.
			time.Sleep(time.Duration(attempt+1) * 10 * time.Millisecond)
		}
		if err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("memstore: ledger %s: %w", pragma, err)
		}
	}
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS ledger_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS forget_journal (
			seq INTEGER PRIMARY KEY AUTOINCREMENT,
			ledger_uuid TEXT NOT NULL,
			request_id TEXT NOT NULL,
			namespace TEXT NOT NULL DEFAULT '',
			domain_id TEXT NOT NULL DEFAULT '',
			scope_json TEXT NOT NULL DEFAULT '{}',
			selector_type TEXT NOT NULL,
			selector_digest TEXT NOT NULL,
			hash_version TEXT NOT NULL DEFAULT 'hmac-sha256-v1',
			key_id TEXT NOT NULL DEFAULT '',
			target_manifest TEXT NOT NULL DEFAULT '{}',
			status TEXT NOT NULL DEFAULT 'pending',
			applied_seq INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS ix_forget_journal_status ON forget_journal(status, seq)`,
		`CREATE INDEX IF NOT EXISTS ix_forget_journal_digest ON forget_journal(selector_digest)`,
		`CREATE TABLE IF NOT EXISTS forget_receipts (
			ledger_uuid TEXT NOT NULL,
			intent_seq INTEGER NOT NULL,
			request_id TEXT NOT NULL,
			backend TEXT NOT NULL,
			locator_key TEXT NOT NULL,
			state TEXT NOT NULL,
			reason_code TEXT NOT NULL DEFAULT '',
			attempts INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL,
			PRIMARY KEY(intent_seq, backend, locator_key)
		)`,
		`CREATE INDEX IF NOT EXISTS ix_forget_receipts_request ON forget_receipts(request_id, state)`,
		`CREATE INDEX IF NOT EXISTS ix_forget_receipts_state ON forget_receipts(state, updated_at)`,
		`CREATE TABLE IF NOT EXISTS ledger_keys (
			key_id TEXT PRIMARY KEY,
			hmac_key TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'active',
			created_at INTEGER NOT NULL,
			retired_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS origin_retractions (
			seq INTEGER PRIMARY KEY AUTOINCREMENT,
			ledger_uuid TEXT NOT NULL,
			event_id TEXT NOT NULL UNIQUE,
			domain_id TEXT NOT NULL DEFAULT '',
			locator_digest TEXT NOT NULL DEFAULT '',
			key_id TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'pending',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS ix_origin_retractions_status ON origin_retractions(status, seq)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("memstore: ledger schema: %w", err)
		}
	}
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("memstore: ledger column transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	existingColumns := map[string]bool{}
	rows, err := tx.Query(`PRAGMA table_info(forget_journal)`)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("memstore: ledger column plan: %w", err)
	}
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			_ = rows.Close()
			_ = db.Close()
			return nil, fmt.Errorf("memstore: ledger column scan: %w", err)
		}
		existingColumns[name] = true
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		_ = db.Close()
		return nil, fmt.Errorf("memstore: ledger column iterate: %w", err)
	}
	if err := rows.Close(); err != nil {
		_ = db.Close()
		return nil, err
	}
	for _, column := range []struct {
		name       string
		definition string
	}{
		{"blocked_reason", "TEXT NOT NULL DEFAULT ''"},
		{"updated_at", "INTEGER NOT NULL DEFAULT 0"},
	} {
		if existingColumns[column.name] {
			continue
		}
		if _, err := tx.Exec(
			`ALTER TABLE forget_journal ADD COLUMN ` + column.name + ` ` + column.definition,
		); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("memstore: ledger column %s: %w", column.name, err)
		}
	}
	if err := tx.Commit(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("memstore: ledger column commit: %w", err)
	}
	warnChmodFailure("forget-ledger.db", os.Chmod(path, 0o600))

	l := &ForgetLedger{db: db, path: path}
	if err := l.loadOrCreateIdentity(allowCreate); err != nil {
		_ = db.Close()
		return nil, err
	}
	return l, nil
}

func (l *ForgetLedger) loadOrCreateIdentity(allowCreate bool) error {
	tx, err := l.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var uuid, keyB64, keyID string
	if err := tx.QueryRow(
		`SELECT
		   COALESCE(MAX(CASE WHEN key='ledger_uuid' THEN value END),''),
		   COALESCE(MAX(CASE WHEN key='hmac_key' THEN value END),''),
		   COALESCE(MAX(CASE WHEN key='key_id' THEN value END),'')
		 FROM ledger_meta WHERE key IN ('ledger_uuid','hmac_key','key_id')`).
		Scan(&uuid, &keyB64, &keyID); err != nil {
		return err
	}
	if uuid != "" && keyB64 != "" && keyID != "" {
		key, decErr := base64.StdEncoding.DecodeString(keyB64)
		if decErr != nil || len(key) != 32 {
			return fmt.Errorf(
				"memstore: forget ledger identity is corrupt (unreadable HMAC key); restore the ledger backup",
			)
		}
		keyRing := map[string][]byte{keyID: key}
		rows, err := tx.Query(`SELECT key_id, hmac_key, status FROM ledger_keys`)
		if err != nil {
			return fmt.Errorf("memstore: load ledger keys: %w", err)
		}
		rowCount := 0
		hasMetaKeyRow := false
		activeKeyID := ""
		for rows.Next() {
			var rowKeyID, rowKeyB64, rowStatus string
			if err := rows.Scan(&rowKeyID, &rowKeyB64, &rowStatus); err != nil {
				_ = rows.Close()
				return fmt.Errorf("memstore: scan ledger key: %w", err)
			}
			rowKey, err := base64.StdEncoding.DecodeString(rowKeyB64)
			if err != nil || len(rowKey) != 32 {
				_ = rows.Close()
				return fmt.Errorf("memstore: forget ledger key %q is corrupt", rowKeyID)
			}
			rowCount++
			keyRing[rowKeyID] = rowKey
			if rowKeyID == keyID {
				hasMetaKeyRow = true
			}
			if rowStatus == "active" {
				activeKeyID = rowKeyID
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fmt.Errorf("memstore: iterate ledger keys: %w", err)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if rowCount > 0 && (!hasMetaKeyRow || (activeKeyID != "" && activeKeyID != keyID)) {
			return fmt.Errorf("memstore: forget ledger identity is corrupt (active key_id mismatch)")
		}
		if allowCreate && rowCount == 0 {
			if _, err := tx.Exec(
				`INSERT OR IGNORE INTO ledger_keys(key_id, hmac_key, status, created_at, retired_at)
				 VALUES(?, ?, 'active', ?, 0)`,
				keyID, keyB64, time.Now().UnixMilli(),
			); err != nil {
				return fmt.Errorf("memstore: backfill active ledger key: %w", err)
			}
			if err := tx.Commit(); err != nil {
				return err
			}
		} else if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			return err
		}
		l.uuid, l.keyID, l.key, l.keys = uuid, keyID, key, keyRing
		return nil
	}
	if uuid != "" || keyB64 != "" || keyID != "" {
		return fmt.Errorf("memstore: forget ledger identity is incomplete; restore the ledger backup")
	}
	var journalRows int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM forget_journal`).Scan(&journalRows); err != nil {
		return err
	}
	if !allowCreate || journalRows > 0 {
		return fmt.Errorf(
			"memstore: forget ledger has no usable identity and %d journal row(s); refusing to create a new identity",
			journalRows)
	}

	// First use of a brand-new ledger: issue the identity exactly once. The
	// ledger DSN uses _txlock=immediate, so concurrent first opens serialize
	// here and the second one observes the committed identity above.
	newUUID := randomUUID()
	newKey := make([]byte, 32)
	if _, err := rand.Read(newKey); err != nil {
		return fmt.Errorf("memstore: ledger key: %w", err)
	}
	newKeyID := "k_" + newUUID[:8]
	now := time.Now().UnixMilli()
	newKeyB64 := base64.StdEncoding.EncodeToString(newKey)
	for k, v := range map[string]string{
		"ledger_uuid": newUUID,
		"hmac_key":    newKeyB64,
		"key_id":      newKeyID,
		"created_at":  fmt.Sprintf("%d", now),
	} {
		if _, err := tx.Exec(
			`INSERT INTO ledger_meta(key,value) VALUES(?,?)`, k, v); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(
		`INSERT INTO ledger_keys(key_id, hmac_key, status, created_at, retired_at)
		 VALUES(?, ?, 'active', ?, 0)`,
		newKeyID, newKeyB64, now,
	); err != nil {
		return fmt.Errorf("memstore: persist initial ledger key: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	l.uuid, l.keyID, l.key = newUUID, newKeyID, newKey
	l.keys = map[string][]byte{newKeyID: newKey}
	return nil
}

// Close flushes WAL and closes the ledger.
func (l *ForgetLedger) Close() error {
	if l == nil || l.db == nil {
		return nil
	}
	_, _ = l.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	return l.db.Close()
}

// Path returns the ledger file path.
func (l *ForgetLedger) Path() string { return l.path }

// UUID returns the stable ledger identity.
func (l *ForgetLedger) UUID() string { return l.uuid }

// KeyID returns the active HMAC key id, recorded in each tombstone.
func (l *ForgetLedger) KeyID() string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.keyID
}

// KeyIDs returns all known HMAC key ids (active and retired) in sorted order.
func (l *ForgetLedger) KeyIDs() []string {
	if l == nil {
		return nil
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.keyIDsLocked()
}

func (l *ForgetLedger) keyIDsLocked() []string {
	if len(l.keys) == 0 {
		if l.keyID == "" {
			return nil
		}
		return []string{l.keyID}
	}
	out := make([]string, 0, len(l.keys))
	for id := range l.keys {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Digest returns the versioned HMAC of normalized text using the active key.
// The digest is what Add uses to block re-learning; the text itself is never stored.
func (l *ForgetLedger) Digest(text string) (digest, keyID, hashVersion string) {
	l.mu.RLock()
	key := l.key
	activeID := l.keyID
	l.mu.RUnlock()
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(Normalize(text)))
	return hex.EncodeToString(mac.Sum(nil)), activeID, "hmac-sha256-v1"
}

// DigestWithKey computes the versioned HMAC of normalized text using the
// specified key id from the ledger keyring. An empty keyID selects the active
// key; an unknown keyID returns ok=false.
func (l *ForgetLedger) DigestWithKey(keyID, text string) (digest, resolvedKeyID, hashVersion string, ok bool) {
	if l == nil {
		return "", "", "", false
	}
	l.mu.RLock()
	resolvedKeyID = strings.TrimSpace(keyID)
	if resolvedKeyID == "" {
		resolvedKeyID = l.keyID
	}
	key, exists := l.keys[resolvedKeyID]
	if !exists && resolvedKeyID == l.keyID && len(l.key) > 0 {
		key = l.key
		exists = true
	}
	l.mu.RUnlock()
	if !exists || len(key) == 0 {
		return "", "", "", false
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(Normalize(text)))
	return hex.EncodeToString(mac.Sum(nil)), resolvedKeyID, "hmac-sha256-v1", true
}

// HasDigestAcrossKeys reports whether text matches any forgotten digest created
// with any active or retired key in the ledger keyring.
func (l *ForgetLedger) HasDigestAcrossKeys(ctx context.Context, text string) (bool, error) {
	if l == nil || l.db == nil {
		return false, nil
	}
	norm := []byte(Normalize(text))
	l.mu.RLock()
	digests := make([]string, 0, len(l.keys)+1)
	seen := map[string]bool{}
	for _, key := range l.keys {
		if len(key) == 0 {
			continue
		}
		mac := hmac.New(sha256.New, key)
		mac.Write(norm)
		d := hex.EncodeToString(mac.Sum(nil))
		if !seen[d] {
			seen[d] = true
			digests = append(digests, d)
		}
	}
	if len(digests) == 0 && len(l.key) > 0 {
		mac := hmac.New(sha256.New, l.key)
		mac.Write(norm)
		digests = append(digests, hex.EncodeToString(mac.Sum(nil)))
	}
	l.mu.RUnlock()
	if len(digests) == 0 {
		return false, nil
	}
	placeholders := make([]string, len(digests))
	args := make([]any, len(digests))
	for i, d := range digests {
		placeholders[i] = "?"
		args[i] = d
	}
	var one int
	err := l.db.QueryRowContext(
		ctx,
		`SELECT 1 FROM forget_journal WHERE selector_digest IN (`+strings.Join(placeholders, ",")+`) LIMIT 1`,
		args...,
	).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// RotateKey retires the current active HMAC key and generates a new 32-byte
// active key in one transaction. All retired keys remain in ledger_keys so
// historical tombstones, replay proofs and backups stay verifiable.
func (l *ForgetLedger) RotateKey(ctx context.Context) (oldKeyID, newKeyID string, err error) {
	if l == nil || l.db == nil {
		return "", "", fmt.Errorf("memstore: forget ledger unavailable")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	oldKeyID = l.keyID
	oldKey := l.key
	newKey := make([]byte, 32)
	if _, err := rand.Read(newKey); err != nil {
		return "", "", fmt.Errorf("memstore: generate rotated ledger key: %w", err)
	}
	for {
		candidate := "k_" + randomUUID()[:8]
		if _, exists := l.keys[candidate]; !exists && candidate != oldKeyID {
			newKeyID = candidate
			break
		}
	}
	now := time.Now().UnixMilli()
	oldKeyB64 := base64.StdEncoding.EncodeToString(oldKey)
	newKeyB64 := base64.StdEncoding.EncodeToString(newKey)

	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return "", "", fmt.Errorf("memstore: begin key rotation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(
		ctx,
		`INSERT OR IGNORE INTO ledger_keys(key_id, hmac_key, status, created_at, retired_at)
		 VALUES(?, ?, 'retired', ?, ?)`,
		oldKeyID, oldKeyB64, now, now,
	); err != nil {
		return "", "", fmt.Errorf("memstore: preserve old ledger key: %w", err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE ledger_keys SET status='retired', retired_at=? WHERE key_id=? AND status='active'`,
		now, oldKeyID,
	); err != nil {
		return "", "", fmt.Errorf("memstore: retire old ledger key: %w", err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO ledger_keys(key_id, hmac_key, status, created_at, retired_at)
		 VALUES(?, ?, 'active', ?, 0)`,
		newKeyID, newKeyB64, now,
	); err != nil {
		return "", "", fmt.Errorf("memstore: insert new ledger key: %w", err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE ledger_meta SET value=? WHERE key='hmac_key'`, newKeyB64,
	); err != nil {
		return "", "", fmt.Errorf("memstore: update ledger hmac_key: %w", err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE ledger_meta SET value=? WHERE key='key_id'`, newKeyID,
	); err != nil {
		return "", "", fmt.Errorf("memstore: update ledger key_id: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", "", fmt.Errorf("memstore: commit key rotation: %w", err)
	}
	if l.keys == nil {
		l.keys = map[string][]byte{}
	}
	l.keys[oldKeyID] = oldKey
	l.keys[newKeyID] = newKey
	l.keyID = newKeyID
	l.key = newKey
	l.changeSeq.Add(1)
	return oldKeyID, newKeyID, nil
}

// RecordIntent persists a forget obligation before the main database is
// touched. A failure here means the obligation was never accepted.
func (l *ForgetLedger) RecordIntent(ctx context.Context, in ForgetIntent) (ForgetIntent, error) {
	if strings.TrimSpace(in.RequestID) == "" {
		in.RequestID = randomUUID()
	}
	if strings.TrimSpace(in.SelectorType) == "" || strings.TrimSpace(in.SelectorDigest) == "" {
		return ForgetIntent{}, fmt.Errorf("memstore: ledger intent needs selector type and digest")
	}
	if in.HashVersion == "" {
		in.HashVersion = "hmac-sha256-v1"
	}
	if in.ScopeJSON == "" {
		in.ScopeJSON = "{}"
	}
	if in.TargetManifest == "" {
		in.TargetManifest = "{}"
	}
	in.LedgerUUID = l.uuid
	in.Status = "pending"
	in.CreatedAt = time.Now().UnixMilli()

	l.mu.Lock()
	defer l.mu.Unlock()
	if in.KeyID == "" {
		in.KeyID = l.keyID
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return ForgetIntent{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var existing ForgetIntent
	err = tx.QueryRowContext(ctx,
		`SELECT seq,ledger_uuid,request_id,namespace,domain_id,scope_json,selector_type,
		        selector_digest,hash_version,key_id,target_manifest,status,applied_seq,created_at,
		        blocked_reason,updated_at
		 FROM forget_journal WHERE request_id=? ORDER BY seq LIMIT 1`, in.RequestID).
		Scan(&existing.Seq, &existing.LedgerUUID, &existing.RequestID, &existing.Namespace,
			&existing.DomainID, &existing.ScopeJSON, &existing.SelectorType,
			&existing.SelectorDigest, &existing.HashVersion, &existing.KeyID,
			&existing.TargetManifest, &existing.Status, &existing.AppliedSeq, &existing.CreatedAt,
			&existing.BlockedReason, &existing.UpdatedAt)
	if err == nil {
		if existing.DomainID != in.DomainID || existing.SelectorDigest != in.SelectorDigest ||
			existing.TargetManifest != in.TargetManifest {
			return ForgetIntent{}, fmt.Errorf(
				"memstore: request_id %q already names a different forget intent",
				in.RequestID,
			)
		}
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return ForgetIntent{}, err
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO forget_journal
		 (ledger_uuid,request_id,namespace,domain_id,scope_json,selector_type,selector_digest,
		  hash_version,key_id,target_manifest,status,applied_seq,created_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?,'pending',0,?)`,
		in.LedgerUUID, in.RequestID, in.Namespace, in.DomainID, in.ScopeJSON,
		in.SelectorType, in.SelectorDigest, in.HashVersion, in.KeyID,
		in.TargetManifest, in.CreatedAt)
	if err != nil {
		return ForgetIntent{}, err
	}
	in.Seq, _ = res.LastInsertId()
	if err := tx.Commit(); err != nil {
		return ForgetIntent{}, err
	}
	l.changeSeq.Add(1)
	return in, nil
}

// MarkApplied records that the main database finished applying this intent.
// It refuses blocked or unknown rows instead of silently reporting a successful
// bookkeeping update on an intent that must remain under review.
func (l *ForgetLedger) MarkApplied(ctx context.Context, seq, appliedSeq int64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	res, err := l.db.ExecContext(ctx,
		`UPDATE forget_journal SET status='applied', applied_seq=?, blocked_reason='', updated_at=?
		 WHERE seq=? AND status IN ('pending','applied')`,
		appliedSeq, time.Now().UnixMilli(), seq)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("memstore: forget intent %d is not markable applied", seq)
	}
	l.changeSeq.Add(1)
	return nil
}

// MarkBlocked keeps an obligation alive when cleanup cannot finish.
func (l *ForgetLedger) MarkBlocked(ctx context.Context, seq int64, reason string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	res, err := l.db.ExecContext(ctx,
		`UPDATE forget_journal SET status='blocked', blocked_reason=?, updated_at=?
		 WHERE seq=? AND status IN ('pending','blocked')`,
		truncateRunes(strings.TrimSpace(reason), 200), time.Now().UnixMilli(), seq)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("memstore: forget intent %d is not markable blocked", seq)
	}
	l.changeSeq.Add(1)
	return nil
}

// Pending returns obligations that were accepted but not applied.
func (l *ForgetLedger) Pending(ctx context.Context) ([]ForgetIntent, error) {
	return l.queryIntents(ctx,
		`SELECT seq,ledger_uuid,request_id,namespace,domain_id,scope_json,selector_type,
		        selector_digest,hash_version,key_id,target_manifest,status,applied_seq,created_at,
		        blocked_reason,updated_at
		 FROM forget_journal WHERE status='pending' ORDER BY seq`)
}

// AllIntents returns every journal intent in sequence order. Replay must not
// silently stop after an arbitrary recent window.
func (l *ForgetLedger) AllIntents(ctx context.Context) ([]ForgetIntent, error) {
	return l.queryIntents(ctx,
		`SELECT seq,ledger_uuid,request_id,namespace,domain_id,scope_json,selector_type,
		        selector_digest,hash_version,key_id,target_manifest,status,applied_seq,created_at,
		        blocked_reason,updated_at
		 FROM forget_journal ORDER BY seq`)
}

// Recent returns the newest intents for the dashboard.
func (l *ForgetLedger) Recent(ctx context.Context, limit int) ([]ForgetIntent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	return l.queryIntents(ctx,
		`SELECT seq,ledger_uuid,request_id,namespace,domain_id,scope_json,selector_type,
		        selector_digest,hash_version,key_id,target_manifest,status,applied_seq,created_at,
		        blocked_reason,updated_at
		 FROM forget_journal ORDER BY seq DESC LIMIT ?`, limit)
}

func (l *ForgetLedger) queryIntents(ctx context.Context, q string, args ...any) ([]ForgetIntent, error) {
	rows, err := l.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ForgetIntent{}
	for rows.Next() {
		var in ForgetIntent
		if err := rows.Scan(&in.Seq, &in.LedgerUUID, &in.RequestID, &in.Namespace, &in.DomainID,
			&in.ScopeJSON, &in.SelectorType, &in.SelectorDigest, &in.HashVersion, &in.KeyID,
			&in.TargetManifest, &in.Status, &in.AppliedSeq, &in.CreatedAt,
			&in.BlockedReason, &in.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

// IntentByRequestID returns the authoritative obligation for a cleanup job.
func (l *ForgetLedger) IntentByRequestID(ctx context.Context, requestID string) (*ForgetIntent, error) {
	rows, err := l.queryIntents(ctx,
		`SELECT seq,ledger_uuid,request_id,namespace,domain_id,scope_json,selector_type,
		        selector_digest,hash_version,key_id,target_manifest,status,applied_seq,created_at,
		        blocked_reason,updated_at
		 FROM forget_journal WHERE request_id=? ORDER BY seq LIMIT 1`, requestID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// ForgetReceipt is the durable per-backend, per-locator cleanup state. It
// contains locator digests and reason codes, never source text.
type ForgetReceipt struct {
	LedgerUUID string `json:"ledger_uuid"`
	IntentSeq  int64  `json:"intent_seq"`
	RequestID  string `json:"request_id"`
	Backend    string `json:"backend"`
	LocatorKey string `json:"locator_key"`
	State      string `json:"state"`
	ReasonCode string `json:"reason_code,omitempty"`
	Attempts   int    `json:"attempts"`
	UpdatedAt  int64  `json:"updated_at"`
}

// ReceiptsForRequest returns persisted locator receipts for a cleanup job's
// request ID, across all replayed/successor attempts.
func (l *ForgetLedger) ReceiptsForRequest(ctx context.Context, requestID string) ([]ForgetReceipt, error) {
	rows, err := l.db.QueryContext(ctx,
		`SELECT ledger_uuid,intent_seq,request_id,backend,locator_key,state,reason_code,attempts,updated_at
		 FROM forget_receipts WHERE request_id=? ORDER BY backend,locator_key`, requestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ForgetReceipt{}
	for rows.Next() {
		var r ForgetReceipt
		if err := rows.Scan(&r.LedgerUUID, &r.IntentSeq, &r.RequestID, &r.Backend,
			&r.LocatorKey, &r.State, &r.ReasonCode, &r.Attempts, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReceiptSummaryForJob returns receipt counts by state for the dashboard. It
// never exposes locator keys or source text.
func (s *Store) ReceiptSummaryForJob(ctx context.Context, jobID string) (map[string]int, error) {
	if s.ledger == nil {
		return nil, fmt.Errorf("memstore: forget ledger unavailable")
	}
	var requestID string
	if err := s.db.QueryRowContext(ctx,
		`SELECT input_fingerprint FROM memory_jobs WHERE job_id=?`, jobID).Scan(&requestID); err != nil {
		return nil, err
	}
	receipts, err := s.ledger.ReceiptsForRequest(ctx, requestID)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, receipt := range receipts {
		out[receipt.State]++
	}
	return out, nil
}

func (l *ForgetLedger) ReceiptsForIntent(ctx context.Context, seq int64) ([]ForgetReceipt, error) {
	rows, err := l.db.QueryContext(ctx,
		`SELECT ledger_uuid,intent_seq,request_id,backend,locator_key,state,reason_code,attempts,updated_at
		 FROM forget_receipts WHERE intent_seq=? ORDER BY backend,locator_key`, seq)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ForgetReceipt{}
	for rows.Next() {
		var r ForgetReceipt
		if err := rows.Scan(&r.LedgerUUID, &r.IntentSeq, &r.RequestID, &r.Backend,
			&r.LocatorKey, &r.State, &r.ReasonCode, &r.Attempts, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SaveReceipts atomically upserts the latest outcome of one cleanup attempt.
func (l *ForgetLedger) SaveReceipts(
	ctx context.Context,
	intent ForgetIntent,
	receipts []LocatorReceipt,
	attempt int,
) error {
	if len(receipts) == 0 {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UnixMilli()
	for _, receipt := range receipts {
		if strings.TrimSpace(receipt.Backend) == "" || strings.TrimSpace(receipt.LocatorKey) == "" ||
			strings.TrimSpace(receipt.State) == "" {
			return fmt.Errorf("memstore: cleanup receipt needs backend, locator and state")
		}
		var storedAttempts int
		err := tx.QueryRowContext(ctx,
			`SELECT attempts FROM forget_receipts WHERE intent_seq=? AND backend=? AND locator_key=?`,
			intent.Seq, receipt.Backend, receipt.LocatorKey).Scan(&storedAttempts)
		if err == nil && storedAttempts > attempt {
			return fmt.Errorf("memstore: stale cleanup receipt attempt %d (current %d)", attempt, storedAttempts)
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO forget_receipts
			 (ledger_uuid,intent_seq,request_id,backend,locator_key,state,reason_code,attempts,updated_at)
			 VALUES(?,?,?,?,?,?,?,?,?)
			 ON CONFLICT(intent_seq,backend,locator_key) DO UPDATE SET
			   state=excluded.state, reason_code=excluded.reason_code,
			   attempts=excluded.attempts, updated_at=excluded.updated_at
			 WHERE excluded.attempts >= forget_receipts.attempts`,
			l.uuid, intent.Seq, intent.RequestID, receipt.Backend, receipt.LocatorKey,
			receipt.State, truncateRunes(receipt.ReasonCode, 80), attempt, now); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	l.changeSeq.Add(1)
	return nil
}

// HasDigest reports whether a digest was ever forgotten. It is the cross-
// backup guard used by Add before learning the same sentence again.
func (l *ForgetLedger) HasDigest(ctx context.Context, digest string) (bool, error) {
	if l == nil || digest == "" {
		return false, nil
	}
	var one int
	err := l.db.QueryRowContext(ctx,
		`SELECT 1 FROM forget_journal WHERE selector_digest=? LIMIT 1`, digest).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// AllDigests returns every forgotten digest for replay against a restored DB.
func (l *ForgetLedger) AllDigests(ctx context.Context) ([]string, error) {
	rows, err := l.db.QueryContext(ctx,
		`SELECT DISTINCT selector_digest FROM forget_journal WHERE selector_digest<>'' ORDER BY seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (l *ForgetLedger) watermark(ctx context.Context) (maxSeq, maxAppliedSeq, pending int64, err error) {
	err = l.db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(seq),0),
		        COALESCE(MAX(CASE WHEN status='applied' THEN applied_seq END),0),
		        COALESCE(SUM(CASE WHEN status='pending' THEN 1 ELSE 0 END),0)
		 FROM forget_journal`).Scan(&maxSeq, &maxAppliedSeq, &pending)
	return maxSeq, maxAppliedSeq, pending, err
}

// VerifyLedgerBackup compares a ledger backup with the active ledger identity.
// Restoring a database with a ledger from another identity would make every
// historical HMAC selector unusable, so this check is explicit.
func (s *Store) VerifyLedgerBackup(backupPath string) (map[string]any, error) {
	if s == nil || s.ledger == nil {
		return nil, fmt.Errorf("memstore: active forget ledger unavailable")
	}
	data, err := os.ReadFile(backupPath)
	if err != nil {
		return nil, fmt.Errorf("memstore: read ledger backup: %w", err)
	}
	// Verify a copy so a read-only backup directory and sidecar files are not
	// touched by opening the ledger in WAL mode. Keep the copy beside the
	// ledger (or database) instead of the shared system temp directory.
	baseDir := filepath.Dir(s.ledgerPath)
	if strings.TrimSpace(s.ledgerPath) == "" {
		baseDir = filepath.Dir(s.path)
	}
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return nil, err
	}
	tmpDir, err := os.MkdirTemp(baseDir, ".picoclaw-ledger-verify-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)
	if err := os.Chmod(tmpDir, 0o700); err != nil {
		return nil, err
	}
	tmpPath := filepath.Join(tmpDir, "forget-ledger.db")
	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		return nil, err
	}
	backup, err := OpenExistingForgetLedger(tmpPath)
	if err != nil {
		return nil, err
	}
	defer backup.Close()
	activeKeyIDs := s.ledger.KeyIDs()
	backupKeyIDs := backup.KeyIDs()
	match := backup.UUID() == s.ledger.UUID() && keySetContains(activeKeyIDs, backup.KeyID())
	backupSeq, backupApplied, backupPending, err := backup.watermark(context.Background())
	if err != nil {
		return nil, err
	}
	activeSeq, activeApplied, activePending, err := s.ledger.watermark(context.Background())
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"backup_uuid":        backup.UUID(),
		"backup_key_id":      backup.KeyID(),
		"backup_key_ids":     backupKeyIDs,
		"backup_max_seq":     backupSeq,
		"backup_applied_seq": backupApplied,
		"backup_pending":     backupPending,
		"active_uuid":        s.ledger.UUID(),
		"active_key_id":      s.ledger.KeyID(),
		"active_key_ids":     activeKeyIDs,
		"active_max_seq":     activeSeq,
		"active_applied_seq": activeApplied,
		"active_pending":     activePending,
		"identity_match":     match,
		"match":              match,
		"watermark_equal":    backupSeq == activeSeq && backupPending == activePending,
		"backup_is_older":    backupSeq < activeSeq,
		"backup_is_newer":    backupSeq > activeSeq,
	}
	if !match {
		return out, fmt.Errorf("memstore: ledger backup identity does not match the active ledger")
	}
	return out, nil
}

// BackupTo writes a consistent snapshot of the ledger (including committed WAL
// pages) without copying a live SQLite file. The destination must not exist.
func (l *ForgetLedger) BackupTo(ctx context.Context, dst string) error {
	if l == nil || l.db == nil {
		return fmt.Errorf("memstore: forget ledger unavailable")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, err := l.db.ExecContext(ctx, `VACUUM INTO ?`, dst); err != nil {
		return fmt.Errorf("memstore: backup ledger: %w", err)
	}
	if err := os.Chmod(dst, 0o600); err != nil {
		return fmt.Errorf("memstore: chmod ledger backup: %w", err)
	}
	return nil
}

func randomUUID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// ensureLedger opens the ledger for a store, once. A store without a healthy
// ledger runs in degraded mode: reads still work, destructive writes fail
// closed because the obligation could not be journaled.
func (s *Store) ensureLedger() error {
	if s.ledger != nil {
		return nil
	}
	path := s.ledgerPath
	if path == "" {
		path = LedgerPathFor(s.path)
	}
	if _, err := os.Stat(path); err == nil {
		l, err := OpenExistingForgetLedger(path)
		if err != nil {
			return err
		}
		s.ledger = l
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("memstore: inspect forget ledger: %w", err)
	}
	// Only a brand-new database or a v3 database being upgraded may create its
	// first ledger. An existing v4 database that lost its ledger must restore
	// the backup instead of silently issuing a new identity.
	if !s.fresh && s.openedSchema >= CurrentSchemaVersion {
		return fmt.Errorf(
			"memstore: forget ledger missing at %s; restore the ledger backup before destructive forget", path)
	}
	l, err := OpenForgetLedger(path)
	if err != nil {
		return err
	}
	s.ledger = l
	return nil
}

// ForgetLedgerRef returns the opened ledger, or nil when it is unavailable.
func (s *Store) ForgetLedgerRef() *ForgetLedger { return s.ledger }

// LedgerHealth reports ledger availability for the dashboard. A missing
// ledger is a degraded state, never "healthy".
func (s *Store) LedgerHealth(ctx context.Context) (map[string]any, error) {
	out := map[string]any{"available": false}
	if s.ledger == nil {
		reason := "ledger not opened"
		if s.ledgerErr != nil {
			reason = s.ledgerErr.Error()
		}
		out["reason"] = reason
		return out, nil
	}
	out["available"] = true
	out["path"] = s.ledger.Path()
	out["ledger_uuid"] = s.ledger.UUID()
	out["key_id"] = s.ledger.KeyID()
	out["key_ids"] = s.ledger.KeyIDs()
	pending, err := s.ledger.Pending(ctx)
	if err != nil {
		out["available"] = false
		out["reason"] = err.Error()
		return out, nil
	}
	out["pending"] = len(pending)
	return out, nil
}

// MarshalManifest is a helper that keeps manifest JSON deterministic.
func MarshalManifest(m ForgetTargetManifest) string {
	data, _ := json.Marshal(m)
	return string(data)
}

// ParseManifest decodes a stored manifest. A manifest with targets derives the
// legacy entry_ids field so older cleanup code can still locate the targets;
// a legacy manifest derives unversioned targets with no revision proof.
func ParseManifest(raw string) (ForgetTargetManifest, error) {
	var m ForgetTargetManifest
	if strings.TrimSpace(raw) == "" {
		return m, nil
	}
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return m, err
	}
	if m.Version < 0 || m.Version > ForgetManifestVersionV2 {
		return m, fmt.Errorf("memstore: unsupported forget manifest version %d", m.Version)
	}
	seen := map[string]bool{}
	entryIDs := make([]string, 0, len(m.EntryIDs)+len(m.Targets))
	for _, id := range m.EntryIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		entryIDs = append(entryIDs, id)
	}
	if len(m.Targets) > 0 {
		targetSeen := map[string]bool{}
		for i := range m.Targets {
			m.Targets[i].EntryID = strings.TrimSpace(m.Targets[i].EntryID)
			m.Targets[i].DomainID = strings.TrimSpace(m.Targets[i].DomainID)
			if m.Targets[i].EntryID == "" {
				return m, fmt.Errorf("memstore: forget manifest target has no entry id")
			}
			if targetSeen[m.Targets[i].EntryID] {
				return m, fmt.Errorf("memstore: duplicate forget manifest target %q", m.Targets[i].EntryID)
			}
			targetSeen[m.Targets[i].EntryID] = true
			if !seen[m.Targets[i].EntryID] {
				seen[m.Targets[i].EntryID] = true
				entryIDs = append(entryIDs, m.Targets[i].EntryID)
			}
		}
	} else {
		m.Targets = make([]ForgetTarget, 0, len(entryIDs))
		for _, id := range entryIDs {
			m.Targets = append(m.Targets, ForgetTarget{EntryID: id})
		}
	}
	m.EntryIDs = entryIDs
	return m, nil
}

// RecordOriginRetraction persists a source retraction obligation before the
// main database is mutated. Replaying the same event_id is idempotent.
func (l *ForgetLedger) RecordOriginRetraction(
	ctx context.Context,
	eventID, domainID, locatorDigest, keyID string,
) (OriginRetraction, error) {
	if l == nil || l.db == nil {
		return OriginRetraction{}, fmt.Errorf("memstore: forget ledger unavailable")
	}
	eventID = strings.TrimSpace(eventID)
	if eventID == "" {
		return OriginRetraction{}, fmt.Errorf("memstore: origin retraction needs event id")
	}
	domainID = strings.TrimSpace(domainID)
	if domainID == "" {
		domainID = DomainLegacyUnassigned
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if strings.TrimSpace(keyID) == "" {
		keyID = l.keyID
	}
	now := time.Now().UnixMilli()
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return OriginRetraction{}, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(
		ctx,
		`INSERT OR IGNORE INTO origin_retractions
		 (ledger_uuid, event_id, domain_id, locator_digest, key_id, status, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, 'pending', ?, ?)`,
		l.uuid, eventID, domainID, strings.TrimSpace(locatorDigest), strings.TrimSpace(keyID), now, now,
	)
	if err != nil {
		return OriginRetraction{}, fmt.Errorf("memstore: record origin retraction: %w", err)
	}
	inserted, _ := res.RowsAffected()
	var out OriginRetraction
	if err := tx.QueryRowContext(
		ctx,
		`SELECT seq, ledger_uuid, event_id, domain_id, locator_digest, key_id, status, created_at, updated_at
		 FROM origin_retractions WHERE event_id=?`,
		eventID,
	).Scan(
		&out.Seq, &out.LedgerUUID, &out.EventID, &out.DomainID,
		&out.LocatorDigest, &out.KeyID, &out.Status, &out.CreatedAt, &out.UpdatedAt,
	); err != nil {
		return OriginRetraction{}, fmt.Errorf("memstore: load origin retraction: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return OriginRetraction{}, err
	}
	if inserted > 0 {
		l.changeSeq.Add(1)
	}
	return out, nil
}

// MarkOriginRetractionApplied marks a recorded retraction as applied to the
// active main database.
func (l *ForgetLedger) MarkOriginRetractionApplied(ctx context.Context, eventID string) error {
	if l == nil || l.db == nil {
		return fmt.Errorf("memstore: forget ledger unavailable")
	}
	eventID = strings.TrimSpace(eventID)
	if eventID == "" {
		return fmt.Errorf("memstore: origin retraction needs event id")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	res, err := l.db.ExecContext(
		ctx,
		`UPDATE origin_retractions SET status='applied', updated_at=? WHERE event_id=?`,
		time.Now().UnixMilli(), eventID,
	)
	if err != nil {
		return fmt.Errorf("memstore: mark origin retraction applied: %w", err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		l.changeSeq.Add(1)
	}
	return nil
}

// ListOriginRetractions returns origin retractions ordered by seq. An empty
// status returns both pending and applied retractions.
func (l *ForgetLedger) ListOriginRetractions(ctx context.Context, status string) ([]OriginRetraction, error) {
	if l == nil || l.db == nil {
		return nil, fmt.Errorf("memstore: forget ledger unavailable")
	}
	status = strings.TrimSpace(status)
	var (
		rows *sql.Rows
		err  error
	)
	if status == "" {
		rows, err = l.db.QueryContext(
			ctx,
			`SELECT seq, ledger_uuid, event_id, domain_id, locator_digest, key_id, status, created_at, updated_at
			 FROM origin_retractions ORDER BY seq`,
		)
	} else {
		rows, err = l.db.QueryContext(
			ctx,
			`SELECT seq, ledger_uuid, event_id, domain_id, locator_digest, key_id, status, created_at, updated_at
			 FROM origin_retractions WHERE status=? ORDER BY seq`,
			status,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("memstore: list origin retractions: %w", err)
	}
	defer rows.Close()
	out := []OriginRetraction{}
	for rows.Next() {
		var r OriginRetraction
		if err := rows.Scan(
			&r.Seq, &r.LedgerUUID, &r.EventID, &r.DomainID,
			&r.LocatorDigest, &r.KeyID, &r.Status, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("memstore: scan origin retraction: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
