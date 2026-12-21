package memstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sipeed/picoclaw/pkg/logger"
	_ "modernc.org/sqlite"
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
			version)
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
				"memstore: database %s has entries but no schema metadata; it predates v3 and must be upgraded with a 0.6.x build first", s.path)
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

type scanner interface {
	Scan(dest ...any) error
}

func scanEntry(row scanner) (Entry, error) {
	var e Entry
	var simhash int64
	var eventAt, expiresAt, lastUsed, validFrom, validTo sql.NullInt64
	var eventStart, eventEnd sql.NullInt64
	var pinned int
	var attrs string
	err := row.Scan(
		&e.ID, &e.Realm, &e.Layer, &e.Scope, &e.Audience, &e.Subject, &e.Predicate, &e.Facet,
		&e.Value, &e.Text, &e.Normalized, &e.ContentHash, &simhash, &e.TemplateKey,
		&e.ClusterID, &e.Occurrences, &e.Importance, &e.EmotionalWeight, &e.Valence,
		&e.Confidence, &e.Status, &eventAt, &expiresAt, &e.CreatedAt, &e.UpdatedAt,
		&lastUsed, &e.UseCount, &attrs,
		&e.EventTimePrecision, &e.EventTimezone, &e.EventTimeSource,
		&validFrom, &validTo, &pinned,
		&e.DomainID, &e.RowRevision, &e.ArchivedFrom, &eventStart, &eventEnd,
		&e.Sensitivity, &e.Qualifiers, &e.QualifiersHash, &e.EvidenceStatus, &e.Freshness,
	)
	if err != nil {
		return Entry{}, err
	}
	e.Simhash = simhash
	if eventAt.Valid {
		v := eventAt.Int64
		e.EventAt = &v
	}
	if expiresAt.Valid {
		v := expiresAt.Int64
		e.ExpiresAt = &v
	}
	if lastUsed.Valid {
		v := lastUsed.Int64
		e.LastUsedAt = &v
	}
	if validFrom.Valid {
		v := validFrom.Int64
		e.ValidFrom = &v
	}
	if validTo.Valid {
		v := validTo.Int64
		e.ValidTo = &v
	}
	if eventStart.Valid {
		v := eventStart.Int64
		e.EventStart = &v
	}
	if eventEnd.Valid {
		v := eventEnd.Int64
		e.EventEnd = &v
	}
	e.PinnedCore = pinned == 1
	e.Attributes = map[string]any{}
	if attrs != "" && attrs != "{}" {
		_ = json.Unmarshal([]byte(attrs), &e.Attributes)
	}
	return e, nil
}

// prepareAddInput validates and fills write defaults shared by Add and
// Correct. Secrets are rejected here, before any transaction starts.
func prepareAddInput(in *AddInput) error {
	if strings.TrimSpace(in.Text) == "" {
		return fmt.Errorf("memstore: empty text")
	}
	// Secrets are a storage-level invariant, not a policy applied by one
	// caller: tools, API handlers, extraction and imports all pass through Add.
	if strings.TrimSpace(in.Sensitivity) == SensitivitySecret ||
		SensitivityForText(in.Text) == SensitivitySecret {
		return fmt.Errorf("memstore: credentials and secrets are never stored in long-term memory")
	}
	in.Realm = normalizeRealm(in.Realm)
	in.Layer = normalizeLayer(in.Layer)
	in.Predicate = normalizePredicateTraced(in.Predicate, &in.Attributes)
	in.Facet = strings.TrimSpace(in.Facet)
	if in.Scope == "" {
		in.Scope = "user"
	}
	if in.Audience == "" {
		in.Audience = "all"
	}
	if strings.TrimSpace(in.DomainID) == "" {
		in.DomainID = DomainLegacyUnassigned
	}
	if strings.TrimSpace(in.Sensitivity) == "" {
		in.Sensitivity = "normal"
	}
	if strings.TrimSpace(in.EvidenceStatus) == "" {
		in.EvidenceStatus = EvidenceSupported
	}
	if strings.TrimSpace(in.Freshness) == "" {
		in.Freshness = FreshnessUnknown
	}
	if in.Confidence <= 0 {
		in.Confidence = 0.7
	}
	if in.EventTimePrecision == "" {
		in.EventTimePrecision = PrecisionUnknown
	}
	if in.EventTimeSource == "" {
		if in.SourceType == SourceInferred {
			in.EventTimeSource = "model_inferred"
		} else {
			in.EventTimeSource = "user_stated"
		}
	}
	return nil
}

// forgottenTx reports whether text was permanently forgotten. Both the main
// operation log and the independent ledger are checked so a restored backup
// cannot be used to re-learn the same content.
func (s *Store) forgottenTx(ctx context.Context, tx *sql.Tx, hash, text string) (bool, error) {
	var forgotten int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM memory_operations WHERE operation IN ('forget','replay_forget') AND content_hash=?`,
		hash).Scan(&forgotten); err != nil {
		return false, err
	}
	if forgotten > 0 {
		return true, nil
	}
	if s.ledger != nil {
		digest, _, _ := s.ledger.Digest(text)
		ok, err := s.ledger.HasDigest(ctx, digest)
		if err != nil {
			return false, err
		}
		return ok, nil
	}
	return false, nil
}

func (s *Store) validateOriginTx(ctx context.Context, tx *sql.Tx, in AddInput) error {
	eventID := strings.TrimSpace(in.OriginEventID)
	if eventID == "" {
		return nil
	}
	var available int
	var domainID string
	var revision int64
	if err := tx.QueryRowContext(ctx,
		`SELECT available,domain_id,origin_revision FROM memory_origin_events WHERE event_id=?`,
		eventID).Scan(&available, &domainID, &revision); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("memstore: origin event %q was not recorded by the host", eventID)
		}
		return err
	}
	if available != 1 {
		return fmt.Errorf("memstore: origin event %q is unavailable", eventID)
	}
	if domainID != in.DomainID {
		return fmt.Errorf("memstore: origin event domain %q does not match write domain %q", domainID, in.DomainID)
	}
	if in.OriginRevision > 0 && in.OriginRevision != revision {
		return fmt.Errorf("memstore: origin event revision %d does not match recorded %d", in.OriginRevision, revision)
	}
	return nil
}

func (s *Store) prepareEvidenceRoot(in *AddInput) error {
	if strings.TrimSpace(in.EvidenceRoot) != "" {
		if _, ok := parseEvidenceRoot(in.EvidenceRoot); !ok {
			return fmt.Errorf("memstore: malformed evidence root")
		}
		return nil
	}
	if strings.TrimSpace(in.EvidenceText) == "" {
		return nil
	}
	sourced := in.SourceType == SourceInferred || in.SessionKey != "" || in.OriginEventID != ""
	if s.ledger == nil {
		if sourced {
			return fmt.Errorf("memstore: sourced write needs a healthy forget ledger for its evidence root")
		}
		return nil
	}
	rootType := strings.TrimSpace(in.EvidenceRootType)
	if rootType == "" {
		rootType = "manual.evidence"
	}
	digest, keyID, _ := s.ledger.Digest(in.EvidenceText)
	root, err := encodeEvidenceRoot(rootType, keyID, digest)
	if err != nil {
		return err
	}
	in.EvidenceRoot = root
	return nil
}

// Add inserts or merges a memory after exact/near duplicate and conflict checks.
func (s *Store) Add(ctx context.Context, in AddInput) (*AddResult, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}
	if err := prepareAddInput(&in); err != nil {
		return nil, err
	}
	if err := s.prepareEvidenceRoot(&in); err != nil {
		return nil, err
	}
	now := time.Now().UnixMilli()
	norm := Normalize(in.Text)
	hash := ContentHash(norm)
	sim := SimHash(norm)

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := s.validateOriginTx(ctx, tx, in); err != nil {
		return nil, err
	}
	// 0. forget tombstone: a forgotten sentence must not come back just because
	// the next turn extracts the same words again. The independent ledger is
	// checked too, so a restored backup cannot re-learn it either.
	if !in.BypassForgetTombstone {
		blocked, err := s.forgottenTx(ctx, tx, hash, in.Text)
		if err != nil {
			return nil, err
		}
		if blocked {
			return &AddResult{Action: "blocked_forget"}, nil
		}
	}

	// 1. exact duplicate within the same domain, including pending/archived
	// rows so repeated imports cannot create copies of the same memory. The
	// domain filter is what keeps identical text in another permission
	// partition independent (FR-03/B03).
	var existingID, existingStatus string
	explicitSupersede := strings.TrimSpace(in.SupersedesID) != ""
	if !explicitSupersede {
		err = tx.QueryRowContext(ctx,
			`SELECT id, status FROM entries WHERE content_hash=? AND domain_id=?
		 ORDER BY CASE status WHEN 'active' THEN 0 WHEN 'pending_review' THEN 1 ELSE 2 END
		 LIMIT 1`, hash, in.DomainID).Scan(&existingID, &existingStatus)
		if err == nil {
			if err := mergeInto(ctx, tx, existingID, in, now); err != nil {
				return nil, err
			}
			if err := s.bumpRevision(ctx, tx); err != nil {
				return nil, err
			}
			if err := tx.Commit(); err != nil {
				return nil, err
			}
			e, _ := s.Get(ctx, existingID)
			return &AddResult{Action: "duplicate", Entry: e, ExistingID: existingID}, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}

		// 2. template fold, same domain only.
		if in.TemplateKey != "" {
			err = tx.QueryRowContext(ctx,
				`SELECT id FROM entries WHERE template_key=? AND domain_id=? AND status IN ('active','pending_review') LIMIT 1`,
				in.TemplateKey, in.DomainID).Scan(&existingID)
			if err == nil {
				if err := mergeInto(ctx, tx, existingID, in, now); err != nil {
					return nil, err
				}
				if err := s.bumpRevision(ctx, tx); err != nil {
					return nil, err
				}
				if err := tx.Commit(); err != nil {
					return nil, err
				}
				e, _ := s.Get(ctx, existingID)
				return &AddResult{Action: "merged", Entry: e, ExistingID: existingID}, nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
		}

		// 3. near duplicate within the same domain/realm/layer.
		rows, err := tx.QueryContext(ctx,
			`SELECT id, normalized, simhash FROM entries
		 WHERE status IN ('active','pending_review') AND domain_id=? AND realm=? AND layer=?
		 ORDER BY updated_at DESC LIMIT 300`,
			in.DomainID, in.Realm, in.Layer)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, candidateNorm string
			var candidateSim int64
			if err := rows.Scan(&id, &candidateNorm, &candidateSim); err != nil {
				_ = rows.Close()
				return nil, err
			}
			// Chinese bigram Jaccard: 0.75 merges paraphrases such as
			// "避开花生" / "请避开" without collapsing unrelated short facts.
			if Jaccard(norm, candidateNorm) >= 0.75 || Hamming(sim, candidateSim) <= 3 {
				_ = rows.Close()
				if err := mergeInto(ctx, tx, id, in, now); err != nil {
					return nil, err
				}
				if err := s.bumpRevision(ctx, tx); err != nil {
					return nil, err
				}
				if err := tx.Commit(); err != nil {
					return nil, err
				}
				e, _ := s.Get(ctx, id)
				return &AddResult{Action: "merged", Entry: e, ExistingID: id}, nil
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}

	// 4. conflict: explicit supersede wins; automatic supersede is limited to
	// scalar profile facts with an explicit facet. A pinned core entry is never
	// replaced automatically: the new value waits for review instead.
	supersededID, pinnedBlockID, err := resolveSupersededID(ctx, tx, in, now)
	if err != nil {
		return nil, err
	}

	status := writeStatus(in, pinnedBlockID)
	e, err := buildAndInsertEntryTx(ctx, tx, in, now, status, supersededID, pinnedBlockID)
	if err != nil {
		return nil, err
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation:     "add",
		TargetEntryID: e.ID,
		ContentHash:   e.ContentHash,
		Reason:        "memory add",
		AffectedCount: 1,
		CreatedAt:     now,
		ReasonCode:    "add",
	}); err != nil {
		return nil, err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	action := "added"
	if supersededID != "" {
		action = "superseded"
	}
	if pinnedBlockID != "" {
		action = "pending_review"
	}
	return &AddResult{Action: action, Entry: e, ExistingID: supersededID}, nil
}

func writeStatus(in AddInput, pinnedBlockID string) string {
	status := strings.TrimSpace(in.ForceStatus)
	if status == "" {
		switch {
		case pinnedBlockID != "":
			status = StatusPending
		case in.Realm == RealmUnknown:
			status = StatusPending
		default:
			status = StatusActive
		}
	}
	return status
}

// buildAndInsertEntryTx writes the replacement entry plus its supersede edge,
// contradiction edge and source inside the caller's transaction. Correct uses
// the same helper so the new version and its audit edge commit atomically.
func buildAndInsertEntryTx(
	ctx context.Context,
	tx *sql.Tx,
	in AddInput,
	now int64,
	status, supersededID, pinnedBlockID string,
) (*Entry, error) {
	norm := Normalize(in.Text)
	hash := ContentHash(norm)
	sim := SimHash(norm)
	e := Entry{
		ID:              newID(),
		Realm:           in.Realm,
		Layer:           in.Layer,
		Scope:           in.Scope,
		Audience:        in.Audience,
		Subject:         strings.TrimSpace(in.Subject),
		Predicate:       strings.TrimSpace(in.Predicate),
		Facet:           strings.TrimSpace(in.Facet),
		Value:           strings.TrimSpace(in.Value),
		Text:            strings.TrimSpace(in.Text),
		Normalized:      norm,
		ContentHash:     hash,
		Simhash:         sim,
		TemplateKey:     in.TemplateKey,
		Occurrences:     1,
		Importance:      clamp01(in.Importance),
		EmotionalWeight: clamp01(in.EmotionalWeight),
		Valence:         clamp(in.Valence, -1, 1),
		Confidence:      clamp01(in.Confidence),
		Status:          status,
		EventAt:         in.EventAt,
		ExpiresAt:       in.ExpiresAt,
		CreatedAt:       now,
		UpdatedAt:       now,
		Attributes:      in.Attributes,

		EventTimePrecision: in.EventTimePrecision,
		EventTimezone:      in.EventTimezone,
		EventTimeSource:    in.EventTimeSource,
		ValidFrom:          in.ValidFrom,
		ValidTo:            in.ValidTo,
		PinnedCore:         in.PinnedCore,

		DomainID:       in.DomainID,
		RowRevision:    1,
		EventStart:     in.EventStart,
		EventEnd:       in.EventEnd,
		Sensitivity:    in.Sensitivity,
		Qualifiers:     strings.TrimSpace(in.Qualifiers),
		EvidenceStatus: in.EvidenceStatus,
		Freshness:      in.Freshness,
	}
	if e.Qualifiers != "" {
		e.QualifiersHash = ContentHash(Normalize(e.Qualifiers))
	}
	if e.Importance == 0 {
		e.Importance = 0.5
	}
	attrs, _ := json.Marshal(e.Attributes)
	if e.Attributes == nil {
		attrs = []byte("{}")
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO entries (`+entryColumns+`)
		VALUES (`+entryPlaceholders+`)`,
		e.ID, e.Realm, e.Layer, e.Scope, e.Audience, e.Subject, e.Predicate, e.Facet, e.Value,
		e.Text, e.Normalized, e.ContentHash, e.Simhash, e.TemplateKey, e.ClusterID,
		e.Occurrences, e.Importance, e.EmotionalWeight, e.Valence, e.Confidence,
		e.Status, e.EventAt, e.ExpiresAt, e.CreatedAt, e.UpdatedAt, e.LastUsedAt,
		e.UseCount, string(attrs),
		e.EventTimePrecision, e.EventTimezone, e.EventTimeSource,
		e.ValidFrom, e.ValidTo, boolInt(e.PinnedCore),
		e.DomainID, e.RowRevision, e.ArchivedFrom, e.EventStart, e.EventEnd,
		e.Sensitivity, e.Qualifiers, e.QualifiersHash, e.EvidenceStatus, e.Freshness); err != nil {
		return nil, err
	}
	if supersededID != "" {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO supersedes(entry_id,superseded_id,created_at) VALUES(?,?,?)`,
			e.ID, supersededID, now); err != nil {
			return nil, err
		}
		if err := insertRelation(ctx, tx, Relation{
			SourceID: e.ID, TargetID: supersededID, RelationType: RelSupersedes,
			Confidence: 1, SourceType: SourceExplicit, CreatedAt: now,
		}); err != nil {
			return nil, err
		}
	}
	if pinnedBlockID != "" {
		if err := insertRelation(ctx, tx, Relation{
			SourceID: e.ID, TargetID: pinnedBlockID, RelationType: RelContradicts,
			Confidence: 0.8, SourceType: SourceInferred, CreatedAt: now,
		}); err != nil {
			return nil, err
		}
	}
	if err := insertSource(ctx, tx, e.ID, in, now); err != nil {
		return nil, err
	}
	return &e, nil
}

// resolveSupersededID returns the entry that the new write replaces and, when
// an automatic conflict hit a pinned core entry, the pinned entry that blocked
// the replacement. Pinned entries can only be replaced through Correct.
func resolveSupersededID(ctx context.Context, tx *sql.Tx, in AddInput, now int64) (string, string, error) {
	if id := strings.TrimSpace(in.SupersedesID); id != "" {
		var status, domainID string
		var pinned int
		if err := tx.QueryRowContext(ctx, `SELECT status, pinned_core, domain_id FROM entries WHERE id=?`, id).
			Scan(&status, &pinned, &domainID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return "", "", fmt.Errorf("memstore: supersedes target %q not found", id)
			}
			return "", "", err
		}
		if domainID != in.DomainID {
			return "", "", fmt.Errorf("memstore: cannot supersede an entry across permission domains")
		}
		if status != StatusActive {
			return "", "", fmt.Errorf("memstore: supersedes target %q is not active", id)
		}
		if pinned == 1 && !in.Force {
			return "", "", fmt.Errorf("memstore: entry %q is pinned_core, use memory.correct with force", id)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE entries SET status='superseded', valid_to=?, row_revision=row_revision+1, updated_at=? WHERE id=?`, now, now, id); err != nil {
			return "", "", err
		}
		return id, "", nil
	}

	if in.Layer != LayerProfile || strings.TrimSpace(in.Facet) == "" ||
		strings.TrimSpace(in.Value) == "" || strings.TrimSpace(in.Subject) == "" ||
		!isScalarPredicate(in.Predicate) {
		return "", "", nil
	}

	var oldID, oldValue string
	var oldPinned int
	err := tx.QueryRowContext(ctx,
		`SELECT id, value, pinned_core FROM entries
		 WHERE status='active' AND domain_id=? AND realm=? AND subject=? AND predicate=? AND facet=?
		 ORDER BY updated_at DESC LIMIT 1`,
		in.DomainID, in.Realm, in.Subject, in.Predicate, in.Facet).Scan(&oldID, &oldValue, &oldPinned)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	if Normalize(oldValue) == Normalize(in.Value) {
		return "", "", nil
	}
	if oldPinned == 1 {
		return "", oldID, nil
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE entries SET status='superseded', valid_to=?, row_revision=row_revision+1, updated_at=? WHERE id=?`, now, now, oldID); err != nil {
		return "", "", err
	}
	return oldID, "", nil
}

func mergeInto(ctx context.Context, tx *sql.Tx, id string, in AddInput, now int64) error {
	if _, err := tx.ExecContext(ctx,
		`UPDATE entries SET occurrences=occurrences+1, updated_at=?,
		 importance=MAX(importance,?), confidence=MAX(confidence,?)
		 WHERE id=?`, now, clamp01(in.Importance), clamp01(in.Confidence), id); err != nil {
		return err
	}
	return insertSource(ctx, tx, id, in, now)
}

func insertSource(ctx context.Context, tx *sql.Tx, entryID string, in AddInput, now int64) error {
	sourceType := in.SourceType
	if sourceType == "" {
		sourceType = SourceManual
	}
	confidence := in.Confidence
	if confidence <= 0 {
		confidence = 0.8
	}
	originRevision := in.OriginRevision
	if originRevision <= 0 {
		originRevision = 1
	}
	_, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO sources(entry_id,conversation_id,session_key,message_id,
			source_id,source_type,evidence_text,extraction_model,prompt_version,
			confidence,user_confirmed,origin_event_id,origin_revision,
			confirmation_event_id,evidence_root,created_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		entryID, in.ConversationID, in.SessionKey, in.MessageID,
		in.SourceID, sourceType, truncateRunes(strings.TrimSpace(in.EvidenceText), 120),
		in.ModelID, in.PromptVersion, confidence, boolInt(in.SourceConfirmed),
		in.OriginEventID, originRevision, in.ConfirmationEventID, in.EvidenceRoot, now)
	return err
}

// insertRelation stores a typed edge, ignoring duplicates.
func insertRelation(ctx context.Context, tx *sql.Tx, r Relation) error {
	if r.Confidence <= 0 {
		r.Confidence = 1
	}
	if r.SourceType == "" {
		r.SourceType = SourceInferred
	}
	_, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO memory_relations
			(source_id,target_id,relation_type,confidence,source_type,created_at)
		 VALUES(?,?,?,?,?,?)`,
		r.SourceID, r.TargetID, r.RelationType, r.Confidence, r.SourceType, r.CreatedAt)
	return err
}

// Get loads one entry with its sources.
func (s *Store) Get(ctx context.Context, id string) (*Entry, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}

	row := s.db.QueryRowContext(ctx, `SELECT `+entryColumns+` FROM entries WHERE id=?`, id)
	e, err := scanEntry(row)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id,entry_id,conversation_id,session_key,message_id,source_id,source_type,
		        evidence_text,extraction_model,prompt_version,confidence,user_confirmed,
		        origin_event_id,origin_revision,confirmation_event_id,evidence_root,created_at
		 FROM sources WHERE entry_id=? ORDER BY created_at`, id)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var src Source
			var messageID sql.NullInt64
			var confirmed int
			if err := rows.Scan(
				&src.ID, &src.EntryID, &src.ConversationID, &src.SessionKey, &messageID,
				&src.SourceID, &src.SourceType, &src.EvidenceText, &src.ExtractionModel,
				&src.PromptVersion, &src.Confidence, &confirmed,
				&src.OriginEventID, &src.OriginRevision, &src.ConfirmationEventID,
				&src.EvidenceRoot, &src.CreatedAt,
			); err == nil {
				if messageID.Valid {
					v := messageID.Int64
					src.MessageID = &v
				}
				src.UserConfirmed = confirmed == 1
				e.Sources = append(e.Sources, src)
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return &e, nil
}

// List returns filtered entries ordered by importance and recency.
func (s *Store) List(ctx context.Context, opts SearchOptions) ([]Entry, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}

	where := []string{"1=1"}
	args := []any{}
	if opts.Realm != "" {
		where = append(where, "realm=?")
		args = append(args, opts.Realm)
	}
	if isSharedChatKind(opts.ChatKindHint) {
		where = append(where, "realm='real'")
	}
	if opts.Layer != "" {
		where = append(where, "layer=?")
		args = append(args, opts.Layer)
	}
	if opts.Status != "" {
		where = append(where, "status=?")
		args = append(args, opts.Status)
	}
	if opts.Scope != "" {
		where = append(where, "scope=?")
		args = append(args, opts.Scope)
	}
	if opts.Audience != "" {
		where = append(where, "audience=?")
		args = append(args, opts.Audience)
	}
	if opts.Predicate != "" {
		where = append(where, "predicate=?")
		args = append(args, opts.Predicate)
	}
	if opts.DomainID != "" {
		where = append(where, "domain_id=?")
		args = append(args, opts.DomainID)
	}
	if opts.Facet != "" {
		where = append(where, "facet=?")
		args = append(args, opts.Facet)
	}
	if opts.ExcludeExpired {
		where = append(where, "(expires_at IS NULL OR expires_at > ?)")
		args = append(args, s.now())
	}
	if opts.ChatKindHint != "" || opts.Channel != "" {
		audience, audienceArgs := audienceSQLFor(
			opts.ChatKindHint, opts.Channel, opts.PrivateChannelExclusions)
		where = append(where, audience)
		args = append(args, audienceArgs...)
	}
	if q := strings.TrimSpace(opts.Query); q != "" {
		where = append(where, "(text LIKE ? OR value LIKE ? OR subject LIKE ? OR predicate LIKE ? OR facet LIKE ?)")
		like := "%" + q + "%"
		args = append(args, like, like, like, like, like)
	}
	limit := opts.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	offset := opts.Offset
	if offset < 0 {
		offset = 0
	}
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+entryColumns+` FROM entries e WHERE `+strings.Join(where, " AND ")+
			` ORDER BY importance DESC, updated_at DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ExportEntries pages through List so an explicit export is not silently
// truncated by the request-path limit (List caps at 500). It is for CLI/API
// export only, not for prompt retrieval.
func (s *Store) ExportEntries(ctx context.Context, opts SearchOptions) ([]Entry, error) {
	const pageSize = 500
	var out []Entry
	for {
		opts.Limit = pageSize
		opts.Offset = len(out)
		page, err := s.List(ctx, opts)
		if err != nil {
			return nil, err
		}
		out = append(out, page...)
		if len(page) < pageSize {
			return out, nil
		}
	}
}

// Update applies editable metadata to an entry. Content changes go through
// Correct so a correction gets a version and its own evidence; pinned_core
// entries refuse text/audience/status changes unless force is set (B02).
func (s *Store) Update(ctx context.Context, id string, in AddInput) (*Entry, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}

	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()

	old, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	textChanged := strings.TrimSpace(in.Text) != "" && strings.TrimSpace(in.Text) != old.Text
	if textChanged {
		return nil, fmt.Errorf("memstore: Update cannot change text; use Correct")
	}
	if in.ForceStatus != "" && in.ForceStatus != old.Status {
		return nil, fmt.Errorf("memstore: Update cannot change lifecycle status; use SetStatus or a governed plan")
	}
	if in.PinnedCore && !old.PinnedCore {
		return nil, fmt.Errorf("memstore: pinned core changes require explicit owner approval")
	}
	if old.PinnedCore && !in.Force {
		switch {
		case textChanged:
			return nil, fmt.Errorf("memstore: entry %q is pinned_core; content changes need correct with force", id)
		case in.Audience != "" && in.Audience != old.Audience:
			return nil, fmt.Errorf("memstore: entry %q is pinned_core; audience changes need explicit approval", id)
		case in.Scope != "" && in.Scope != old.Scope:
			return nil, fmt.Errorf("memstore: entry %q is pinned_core; scope changes need explicit approval", id)
		case in.ForceStatus != "" && in.ForceStatus != old.Status:
			return nil, fmt.Errorf("memstore: entry %q is pinned_core; status changes need explicit approval", id)
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	sets := []string{"updated_at=?", "row_revision=row_revision+1"}
	args := []any{now}
	if textChanged {
		norm := Normalize(in.Text)
		hash := ContentHash(norm)
		var clash string
		err := tx.QueryRowContext(ctx,
			`SELECT id FROM entries WHERE domain_id=? AND content_hash=? AND id<>? AND status='active' LIMIT 1`,
			old.DomainID, hash, id).Scan(&clash)
		if err == nil {
			return nil, fmt.Errorf("memstore: content already exists in this domain as %q", clash)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		sets = append(sets, "text=?", "normalized=?", "content_hash=?", "simhash=?")
		args = append(args, strings.TrimSpace(in.Text), norm, hash, SimHash(norm))
	}
	if in.Realm != "" {
		sets = append(sets, "realm=?")
		args = append(args, normalizeRealm(in.Realm))
	}
	if in.Layer != "" {
		sets = append(sets, "layer=?")
		args = append(args, normalizeLayer(in.Layer))
	}
	if in.Audience != "" {
		sets = append(sets, "audience=?")
		args = append(args, in.Audience)
	}
	if in.Scope != "" {
		sets = append(sets, "scope=?")
		args = append(args, in.Scope)
	}
	if in.Subject != "" {
		sets = append(sets, "subject=?")
		args = append(args, strings.TrimSpace(in.Subject))
	}
	if in.Predicate != "" {
		orig := strings.TrimSpace(in.Predicate)
		normalized := NormalizePredicate(orig)
		sets = append(sets, "predicate=?")
		args = append(args, normalized)
		if normalized == "待分类" && orig != "" && orig != "待分类" {
			attrs := map[string]any{}
			var existing string
			_ = tx.QueryRowContext(ctx, `SELECT attributes FROM entries WHERE id=?`, id).Scan(&existing)
			_ = json.Unmarshal([]byte(existing), &attrs)
			if _, ok := attrs["original_predicate"]; !ok {
				attrs["original_predicate"] = orig
			}
			raw, _ := json.Marshal(attrs)
			sets = append(sets, "attributes=?")
			args = append(args, string(raw))
		}
	}
	if in.Attributes != nil {
		raw, _ := json.Marshal(in.Attributes)
		sets = append(sets, "attributes=?")
		args = append(args, string(raw))
	}
	if in.PinnedCore {
		sets = append(sets, "pinned_core=?")
		args = append(args, boolInt(true))
	}
	if in.ValidFrom != nil {
		sets = append(sets, "valid_from=?")
		args = append(args, *in.ValidFrom)
	}
	if in.ValidTo != nil {
		sets = append(sets, "valid_to=?")
		args = append(args, *in.ValidTo)
	}
	if in.Facet != "" {
		sets = append(sets, "facet=?")
		args = append(args, strings.TrimSpace(in.Facet))
	}
	if in.Value != "" {
		sets = append(sets, "value=?")
		args = append(args, strings.TrimSpace(in.Value))
	}
	if in.Importance > 0 {
		sets = append(sets, "importance=?")
		args = append(args, clamp01(in.Importance))
	}
	if in.EmotionalWeight > 0 {
		sets = append(sets, "emotional_weight=?")
		args = append(args, clamp01(in.EmotionalWeight))
	}
	if in.ExpiresAt != nil {
		sets = append(sets, "expires_at=?")
		args = append(args, *in.ExpiresAt)
	}
	if in.ForceStatus != "" {
		sets = append(sets, "status=?")
		args = append(args, in.ForceStatus)
	}
	args = append(args, id)
	if _, err := tx.ExecContext(ctx, `UPDATE entries SET `+strings.Join(sets, ",")+` WHERE id=?`, args...); err != nil {
		return nil, err
	}
	if textChanged || in.Audience != "" || in.Scope != "" || in.ForceStatus != "" ||
		in.Realm != "" || in.Layer != "" {
		if err := s.invalidateSummariesForEntryTx(ctx, tx, id, "update"); err != nil {
			return nil, err
		}
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation: "update", TargetEntryID: id, Reason: "metadata update",
		AffectedCount: 1, CreatedAt: now, ReasonCode: "metadata_update",
	}); err != nil {
		return nil, err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// SetStatus changes an entry's lifecycle status through an audited transition.
func (s *Store) SetStatus(ctx context.Context, id, status string) error {
	if err := s.checkReady(); err != nil {
		return err
	}
	switch status {
	case StatusActive, StatusPending, StatusArchived, StatusSuperseded:
	default:
		return fmt.Errorf("memstore: unsupported entry status %q", status)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := s.now()
	res, err := tx.ExecContext(ctx,
		`UPDATE entries SET status=?, row_revision=row_revision+1, updated_at=? WHERE id=?`,
		status, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("memstore: entry %q not found", id)
	}
	if err := s.invalidateSummariesForEntryTx(ctx, tx, id, "status"); err != nil {
		return err
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation: "status", TargetEntryID: id, Reason: "lifecycle status update",
		AffectedCount: 1, CreatedAt: now, ReasonCode: "status_" + status,
	}); err != nil {
		return err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Overview returns dashboard counters.
func (s *Store) Overview(ctx context.Context) (Overview, error) {
	var o Overview
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM entries GROUP BY status`)
	if err != nil {
		return o, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return o, err
		}
		o.Total += n
		switch status {
		case StatusActive:
			o.Active = n
		case StatusPending:
			o.Pending = n
		case StatusSuperseded:
			o.Superseded = n
		case StatusArchived:
			o.Archived = n
		}
	}
	o.Revision = s.Revision()
	if st, err := os.Stat(s.path); err == nil {
		o.DBSize = st.Size()
	}
	return o, rows.Err()
}

// Review returns entries needing human attention.
func (s *Store) Review(ctx context.Context, kind string) ([]Entry, error) {
	if kind == "conflict" {
		rows, err := s.db.QueryContext(ctx,
			`SELECT `+entryColumns+` FROM entries
			 WHERE status='active' AND subject<>'' AND predicate<>''
			   AND (realm, subject, predicate) IN (
			     SELECT realm, subject, predicate FROM entries
			     WHERE status='active' AND subject<>'' AND predicate<>''
			     GROUP BY realm, subject, predicate HAVING COUNT(*) > 1)
			 ORDER BY realm, subject, predicate, updated_at DESC LIMIT 200`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []Entry
		for rows.Next() {
			e, err := scanEntry(rows)
			if err != nil {
				return nil, err
			}
			out = append(out, e)
		}
		return out, rows.Err()
	}
	return s.List(ctx, SearchOptions{Status: StatusPending, Limit: 200})
}

// ResolveReview applies a review decision.
func (s *Store) ResolveReview(ctx context.Context, id, action, targetID string) error {
	switch action {
	case "approve":
		return s.SetStatus(ctx, id, StatusActive)
	case "archive":
		return s.SetStatus(ctx, id, StatusArchived)
	case "approve_fictional":
		return s.approveReviewWithRealm(ctx, id, RealmFictional, action)
	case "approve_work":
		return s.approveReviewWithRealm(ctx, id, RealmWork, action)
	case "merge":
		return s.mergeReview(ctx, id, targetID)
	default:
		return fmt.Errorf("memstore: unknown action %q", action)
	}
}

func (s *Store) approveReviewWithRealm(ctx context.Context, id, realm, action string) error {
	if err := s.checkReady(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := s.now()
	res, err := tx.ExecContext(ctx,
		`UPDATE entries SET realm=?, status=?, row_revision=row_revision+1, updated_at=? WHERE id=?`,
		realm, StatusActive, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("memstore: memory not found")
	}
	if err := s.invalidateSummariesForEntryTx(ctx, tx, id, "resolve_review"); err != nil {
		return err
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation:     "resolve_review",
		TargetEntryID: id,
		Reason:        action,
		AffectedCount: 1,
		CreatedAt:     now,
		ReasonCode:    action,
	}); err != nil {
		return err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) mergeReview(ctx context.Context, id, targetID string) error {
	if err := s.checkReady(); err != nil {
		return err
	}
	if targetID == "" {
		return fmt.Errorf("memstore: merge needs target_id")
	}
	if targetID == id {
		return fmt.Errorf("memstore: merge target cannot equal source")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var exists string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM entries WHERE id=?`, targetID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("memstore: merge target %q not found", targetID)
		}
		return err
	}
	now := s.now()
	res, err := tx.ExecContext(ctx,
		`UPDATE entries SET status=?, row_revision=row_revision+1, updated_at=? WHERE id=?`,
		StatusSuperseded, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("memstore: memory not found")
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO supersedes(entry_id,superseded_id,created_at) VALUES(?,?,?)`,
		targetID, id, now); err != nil {
		return err
	}
	if err := s.invalidateSummariesForEntryTx(ctx, tx, id, "merge"); err != nil {
		return err
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation:          "merge",
		TargetEntryID:      id,
		ReplacementEntryID: targetID,
		Reason:             "merge into " + targetID,
		AffectedCount:      1,
		CreatedAt:          now,
		ReasonCode:         "merge",
	}); err != nil {
		return err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Compact archives expired entries and old low-value episodic memories.
func (s *Store) Compact(ctx context.Context, retentionDays int) (int, error) {
	if err := s.checkReady(); err != nil {
		return 0, err
	}

	now := time.Now().UnixMilli()
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE entries SET status='archived', updated_at=? WHERE status='active' AND expires_at IS NOT NULL AND expires_at < ?`,
		now, now)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if retentionDays > 0 {
		cutoff := time.Now().AddDate(0, 0, -retentionDays).UnixMilli()
		res2, err := tx.ExecContext(ctx,
			`UPDATE entries SET status='archived', updated_at=?
			 WHERE status='active' AND layer='episodic' AND importance < 0.5 AND updated_at < ?`,
			now, cutoff)
		if err != nil {
			return int(n), err
		}
		n2, _ := res2.RowsAffected()
		n += n2
	}
	if err := s.logOperation(ctx, tx, OperationLog{
		Operation:     "compact",
		AffectedCount: int(n),
		CreatedAt:     now,
	}); err != nil {
		return int(n), err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return int(n), err
	}
	return int(n), tx.Commit()
}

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
