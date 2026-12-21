package memstore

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

	"github.com/sipeed/picoclaw/pkg/logger"
)

// Store is a SQLite-backed long-term memory store.
type Store struct {
	db             *sql.DB
	path           string
	ledger         *ForgetLedger
	ledgerPath     string
	fresh          bool
	ledgerErr      error
	mu             sync.Mutex
	revision       atomic.Int64
	usageMu        sync.Mutex
	usage          map[string]int
	usageLastFlush time.Time
	usageFlushing  bool
	usageWG        sync.WaitGroup
	openedSchema   int
	clock          func() int64
	// pendingMigration marks an existing database that needs an explicit
	// v3→v4 upgrade. Every read/write path fails closed while it is set.
	pendingMigration atomic.Bool

	embedCacheMu              sync.RWMutex
	embedTableExists          bool
	embedTableChecked         bool
	embedTableCheckedRev      int64
	embedChunkTableExists     bool
	embedChunkTableChecked    bool
	embedChunkTableCheckedRev int64
	unchunkedCacheRev         int64
	unchunkedCache            map[string]bool

	recoveryCacheMu    sync.RWMutex
	recoveryCacheValid bool
	recoveryCacheKey   recoveryCacheKey
	recoveryCacheVal   RecoveryStatus

	usageClosed bool
	// companionMoodHalfLife is refreshed by OpenForWorkspace so config changes
	// apply to cached stores without reopening the database.
	companionMoodHalfLife    atomic.Int64
	companionMoodEnabled     atomic.Bool
	relationshipStageEnabled atomic.Bool
	narrativeEnabled         atomic.Bool
	backupRetention          atomic.Int64
}

// ErrMigrationRequired is returned by memory reads and writes while the
// database still needs an explicit schema migration. Opening the store stays
// possible so the migration page and `picoclaw memory migrate` can run.
var ErrMigrationRequired = errors.New(
	"memstore: schema migration required; run `picoclaw memory migrate` or use the memory migration page")

// PendingMigration reports whether the store opened in fail-closed mode
// because the database needs an explicit migration.
func (s *Store) PendingMigration() bool {
	return s != nil && s.pendingMigration.Load()
}

// checkReady gates ordinary memory operations on a migrated schema.
func (s *Store) checkReady() error {
	if s != nil && s.pendingMigration.Load() {
		return ErrMigrationRequired
	}
	return nil
}

// SetClock installs a deterministic clock for tests. Call it before concurrent
// use: the field is read without a lock on hot paths.
func (s *Store) SetClock(fn func() int64) { s.clock = fn }

// now is the single clock used by TTL and event-time logic. Tests override it
// so behaviours never depend on the wall clock of the test host.
func (s *Store) now() int64 {
	if s.clock != nil {
		return s.clock()
	}
	return time.Now().UnixMilli()
}

var schemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS meta (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS entries (
		id TEXT PRIMARY KEY,
		realm TEXT NOT NULL,
		layer TEXT NOT NULL,
		scope TEXT NOT NULL DEFAULT 'user',
		audience TEXT NOT NULL DEFAULT 'all',
		subject TEXT NOT NULL DEFAULT '',
		predicate TEXT NOT NULL DEFAULT '',
		facet TEXT NOT NULL DEFAULT '',
		value TEXT NOT NULL DEFAULT '',
		text TEXT NOT NULL,
		normalized TEXT NOT NULL,
		content_hash TEXT NOT NULL,
		simhash INTEGER NOT NULL DEFAULT 0,
		template_key TEXT NOT NULL DEFAULT '',
		cluster_id TEXT NOT NULL DEFAULT '',
		occurrences INTEGER NOT NULL DEFAULT 1,
		importance REAL NOT NULL DEFAULT 0.5,
		emotional_weight REAL NOT NULL DEFAULT 0,
		valence REAL NOT NULL DEFAULT 0,
		confidence REAL NOT NULL DEFAULT 0.5,
		status TEXT NOT NULL DEFAULT 'active',
		event_at INTEGER,
		expires_at INTEGER,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		last_used_at INTEGER,
		use_count INTEGER NOT NULL DEFAULT 0,
		attributes TEXT NOT NULL DEFAULT '{}',
		event_time_precision TEXT NOT NULL DEFAULT 'unknown',
		event_timezone TEXT NOT NULL DEFAULT '',
		event_time_source TEXT NOT NULL DEFAULT '',
		valid_from INTEGER,
		valid_to INTEGER,
		pinned_core INTEGER NOT NULL DEFAULT 0,
		domain_id TEXT NOT NULL DEFAULT 'legacy_unassigned',
		row_revision INTEGER NOT NULL DEFAULT 1,
		archived_from TEXT NOT NULL DEFAULT '',
		event_start INTEGER,
		event_end INTEGER,
		sensitivity TEXT NOT NULL DEFAULT 'normal',
		qualifiers TEXT NOT NULL DEFAULT '',
		qualifiers_hash TEXT NOT NULL DEFAULT '',
		evidence_status TEXT NOT NULL DEFAULT 'supported',
		freshness TEXT NOT NULL DEFAULT 'unknown'
	)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS ux_entries_hash ON entries(domain_id, content_hash) WHERE status='active'`,
	`CREATE INDEX IF NOT EXISTS ix_entries_key ON entries(realm, subject, predicate, status)`,
	`CREATE INDEX IF NOT EXISTS ix_entries_inject ON entries(status, realm, layer, importance DESC)`,
	`CREATE INDEX IF NOT EXISTS ix_entries_expire ON entries(status, expires_at)`,
	`CREATE INDEX IF NOT EXISTS ix_entries_event ON entries(layer, event_at DESC)`,
	`CREATE INDEX IF NOT EXISTS ix_entries_facet ON entries(realm, subject, predicate, facet, status)`,
	`CREATE INDEX IF NOT EXISTS ix_entries_valid ON entries(status, realm, valid_from, valid_to)`,
	`CREATE INDEX IF NOT EXISTS ix_entries_pinned ON entries(status, pinned_core) WHERE pinned_core=1`,
	`CREATE TABLE IF NOT EXISTS sources (
		id               INTEGER PRIMARY KEY AUTOINCREMENT,
		entry_id         TEXT NOT NULL,
		conversation_id  TEXT NOT NULL DEFAULT '',
		session_key      TEXT NOT NULL DEFAULT '',
		message_id       INTEGER,
		source_id        TEXT NOT NULL DEFAULT '',
		source_type      TEXT NOT NULL DEFAULT 'explicit',
		evidence_text    TEXT NOT NULL DEFAULT '',
		extraction_model TEXT NOT NULL DEFAULT '',
		prompt_version   TEXT NOT NULL DEFAULT '',
		confidence       REAL NOT NULL DEFAULT 1.0,
		user_confirmed   INTEGER NOT NULL DEFAULT 0,
		origin_event_id  TEXT NOT NULL DEFAULT '',
		origin_revision  INTEGER NOT NULL DEFAULT 1,
		confirmation_event_id TEXT NOT NULL DEFAULT '',
		evidence_root    TEXT NOT NULL DEFAULT '',
		created_at       INTEGER NOT NULL,
		UNIQUE(entry_id, source_type, source_id, session_key, origin_event_id),
		FOREIGN KEY (entry_id) REFERENCES entries(id) ON DELETE CASCADE
	)`,
	`CREATE INDEX IF NOT EXISTS ix_sources_entry ON sources(entry_id)`,
	`CREATE INDEX IF NOT EXISTS ix_sources_message ON sources(message_id) WHERE message_id IS NOT NULL`,
	`CREATE INDEX IF NOT EXISTS ix_sources_session ON sources(session_key) WHERE session_key <> ''`,
	`CREATE TABLE IF NOT EXISTS supersedes (
		entry_id TEXT NOT NULL,
		superseded_id TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		PRIMARY KEY (entry_id, superseded_id)
	)`,
	`CREATE TABLE IF NOT EXISTS relationship_state (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL,
		valid_from INTEGER NOT NULL,
		valid_to INTEGER,
		confidence REAL NOT NULL DEFAULT 0.8,
		updated_at INTEGER NOT NULL,
		expires_at INTEGER,
		domain_id TEXT NOT NULL DEFAULT 'legacy_unassigned',
		realm TEXT NOT NULL DEFAULT '',
		audience TEXT NOT NULL DEFAULT '',
		source_event_id TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE TABLE IF NOT EXISTS relationship_state_history (
		key TEXT NOT NULL,
		value TEXT NOT NULL,
		valid_from INTEGER NOT NULL,
		valid_to INTEGER NOT NULL,
		confidence REAL NOT NULL,
		updated_at INTEGER NOT NULL,
		domain_id TEXT NOT NULL DEFAULT 'legacy_unassigned',
		realm TEXT NOT NULL DEFAULT '',
		audience TEXT NOT NULL DEFAULT '',
		source_event_id TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (key, valid_from)
	)`,
	`CREATE TABLE IF NOT EXISTS personas (
		id TEXT NOT NULL,
		name TEXT NOT NULL,
		version INTEGER NOT NULL,
		content TEXT NOT NULL,
		active INTEGER NOT NULL DEFAULT 0,
		realm TEXT NOT NULL DEFAULT 'real',
		audience TEXT NOT NULL DEFAULT 'private',
		scope TEXT NOT NULL DEFAULT 'user',
		domain_id TEXT NOT NULL DEFAULT 'legacy_unassigned',
		created_at INTEGER NOT NULL,
		PRIMARY KEY (id, version)
	)`,
}

// Open opens or creates the SQLite store at path.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("memstore: create dir: %w", err)
	}
	dsn := path
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("memstore: open: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	for _, pragma := range []string{
		"PRAGMA busy_timeout=5000",
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=NORMAL",
		"PRAGMA foreign_keys=ON",
	} {
		if _, err := db.Exec(pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("memstore: %s: %w", pragma, err)
		}
	}
	fresh, err := isFreshDatabase(db)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("memstore: inspect database: %w", err)
	}
	s := &Store{db: db, path: path, fresh: fresh, usage: make(map[string]int), usageLastFlush: time.Now()}
	s.companionMoodHalfLife.Store(12)
	if fresh {
		// Base and v4 objects are created in one transaction. A crash at any
		// point leaves no partially initialized "v4" database.
		if err := s.bootstrapFresh(context.Background()); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	if err := s.loadRevision(); err != nil {
		_ = db.Close()
		return nil, err
	}
	s.openedSchema = s.schemaVersionLocked(context.Background())
	if !fresh {
		if err := s.checkReadiness(context.Background()); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	// Forgetting must be journaled before the main database changes. A
	// missing or damaged ledger on an existing v4 database is recorded as a
	// degraded state instead of silently creating a new identity: reads stay
	// available, while Forget and ReplayForget fail closed because s.ledger is
	// nil. A v3 database being migrated may create its first ledger.
	if err := s.ensureLedger(); err != nil {
		s.ledgerErr = err
	}
	warnChmodFailure("memory.db", os.Chmod(path, 0o600))
	return s, nil
}

func warnChmodFailure(role string, err error) {
	if err == nil {
		return
	}
	logger.WarnCF("memstore", "failed to restrict file permissions", map[string]any{
		"role":  role,
		"error": err.Error(),
	})
}

// isFreshDatabase reports whether the file has no memory schema at all.
// Existing databases are never touched during Open: migrating them is an
// explicit, user-confirmed step.
func isFreshDatabase(db *sql.DB) (bool, error) {
	var n int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'`).Scan(&n); err != nil {
		return false, err
	}
	return n == 0, nil
}

// bootstrapFresh creates the complete Schema v4 for an empty database in one
// transaction: base tables, governance tables/columns, indexes, FTS, metadata
// and the isolated legacy domain.
func (s *Store) bootstrapFresh(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	fts := s.detectFTS(ctx)
	// The base schema already contains the complete entries, relationship and
	// sources shapes. The v4 tables are still missing and their ALTER columns
	// must run after CREATE, so those plan maps stay false.
	plan := v4Plan{
		entryCols:     map[string]bool{},
		relCols:       map[string]bool{},
		relHistCols:   map[string]bool{},
		opCols:        map[string]bool{},
		clusterCols:   map[string]bool{},
		summaryCols:   map[string]bool{},
		personaCols:   map[string]bool{},
		sourceCols:    map[string]bool{},
		missingTables: map[string]bool{},
	}
	for _, c := range append(append([]string{}, v3EntryColumns...), v4EntryColumns...) {
		plan.entryCols[c] = true
	}
	for _, c := range v4RelationshipColumns {
		plan.relCols[c] = true
		plan.relHistCols[c] = true
	}
	for _, c := range v4PersonaColumns {
		plan.personaCols[c] = true
	}
	for _, c := range []string{
		"entry_id", "conversation_id", "session_key", "message_id", "source_id",
		"source_type", "evidence_text", "extraction_model", "prompt_version",
		"confidence", "user_confirmed", "created_at",
	} {
		plan.sourceCols[c] = true
	}
	plan.sourcesHasOrigin = true
	for _, t := range v4Tables {
		plan.missingTables[t] = true
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, stmt := range schemaStatements {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("memstore: fresh schema: %w", err)
		}
	}
	if err := s.migrateToV4Locked(ctx, tx, plan, fts); err != nil {
		return err
	}
	if err := s.setMetaLocked(ctx, tx, "revision", "0"); err != nil {
		return err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return err
	}
	if err := s.setMetaLocked(ctx, tx, "schema_version", fmt.Sprintf("%d", CurrentSchemaVersion)); err != nil {
		return err
	}
	if err := s.setMetaLocked(ctx, tx, "fts_tokenizer", fts.tokenizer); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.openedSchema = CurrentSchemaVersion
	s.pendingMigration.Store(false)
	s.invalidateEmbeddingCache()
	return nil
}

// checkReadiness decides whether an existing database may be used as-is. A
// v3 database (or a v4 database missing objects) opens in fail-closed mode:
// reads and writes return ErrMigrationRequired until the owner migrates.
// Unsupported versions are rejected outright.
func (s *Store) checkReadiness(ctx context.Context) error {
	version := s.schemaVersionLocked(ctx)
	if version > CurrentSchemaVersion {
		return fmt.Errorf(
			"memstore: database schema v%d is newer than this build (v%d); upgrade PicoClaw before using it",
			version, CurrentSchemaVersion)
	}
	if version < MinMigratableSchemaVersion {
		return fmt.Errorf(
			"memstore: database schema v%d is not supported by this build; run a 0.6.x build once to upgrade it to v3, then retry",
			version,
		)
	}
	tokenizer := s.metaValueLocked(ctx, "fts_tokenizer")
	fts := ftsPlan{available: tokenizer != "none", tokenizer: tokenizer}
	plan := s.planV4(ctx)
	if version == CurrentSchemaVersion && plan.complete() && s.ftsCompleteLocked(ctx, fts) {
		s.pendingMigration.Store(false)
		return nil
	}
	s.pendingMigration.Store(true)
	return nil
}

func (s *Store) loadRevision() error {
	var raw string
	err := s.db.QueryRow(`SELECT value FROM meta WHERE key='revision'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		// A database with rows but no meta predates v3. This build only
		// migrates v3 → v4, so refuse instead of stamping it as current.
		var legacyRows int
		if countErr := s.db.QueryRow(`SELECT COUNT(*) FROM entries`).Scan(&legacyRows); countErr != nil {
			return fmt.Errorf("memstore: database %s is missing the base entries table: %w", s.path, countErr)
		}
		if legacyRows > 0 {
			return fmt.Errorf(
				"memstore: database %s has entries but no schema metadata; it predates v3 and must be upgraded with a 0.6.x build first",
				s.path,
			)
		}
		// Only the revision is initialized here. schema_version is written by
		// the v4 bootstrap transaction after every object exists.
		if _, err := s.db.Exec(`INSERT INTO meta(key,value) VALUES('revision','0')`); err != nil {
			return fmt.Errorf("memstore: init meta: %w", err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("memstore: read revision: %w", err)
	}
	var rev int64
	fmt.Sscanf(raw, "%d", &rev)
	s.revision.Store(rev)
	return nil
}

// Close checkpoints the WAL and closes the database. Checkpointing keeps the
// workspace portable: only memory.db needs to be copied.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	s.usageMu.Lock()
	s.usageClosed = true
	s.usageMu.Unlock()
	s.usageWG.Wait()
	s.flushUsage(context.Background())
	_, _ = s.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	if s.ledger != nil {
		_ = s.ledger.Close()
	}
	return s.db.Close()
}

// Path returns the database file path.
func (s *Store) Path() string { return s.path }

// Revision changes on every write and is used for prompt cache invalidation.
func (s *Store) Revision() int64 {
	if s == nil {
		return 0
	}
	return s.revision.Load()
}

func (s *Store) bumpRevision(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx,
		`UPDATE meta SET value = CAST(CAST(value AS INTEGER)+1 AS TEXT) WHERE key='revision'`); err != nil {
		return err
	}
	s.revision.Add(1)
	return nil
}

var entryColumns = `id, realm, layer, scope, audience, subject, predicate, facet, value, text,
	normalized, content_hash, simhash, template_key, cluster_id, occurrences,
	importance, emotional_weight, valence, confidence, status, event_at, expires_at,
	created_at, updated_at, last_used_at, use_count, attributes,
	event_time_precision, event_timezone, event_time_source, valid_from, valid_to, pinned_core,
	domain_id, row_revision, archived_from, event_start, event_end, sensitivity,
	qualifiers, qualifiers_hash, evidence_status, freshness`

// entryPlaceholders is derived from entryColumns so the INSERT can never drift
// out of sync with the SELECT list (the old hardcoded 28 "?" bug).
var entryPlaceholders = func() string {
	n := strings.Count(entryColumns, ",") + 1
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}()

func normalizeRealm(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case RealmFictional:
		return RealmFictional
	case RealmWork:
		return RealmWork
	case RealmUnknown:
		return RealmUnknown
	default:
		return RealmReal
	}
}

func normalizeLayer(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case LayerPersona, LayerProfile, LayerRelationship, LayerEpisodic, LayerProcedural, LayerBoundary:
		return strings.ToLower(strings.TrimSpace(v))
	default:
		return LayerProfile
	}
}

func clamp01(v float64) float64 { return clamp(v, 0, 1) }

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// newID returns a sortable unique ID.
func newID() string {
	return fmt.Sprintf("mem_%d_%s", time.Now().UnixNano(), randomHex(6))
}
