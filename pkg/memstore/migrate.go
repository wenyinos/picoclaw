package memstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// CurrentSchemaVersion is the schema version expected by this build.
//
// PicoClaw 0.7 migrates v3 databases to v4 and nothing else: the 0.4/0.5
// migration chain (v1 → v2 → v3) was removed on purpose. A database that is
// still on v1 or v2 must be opened once with a 0.6.x build, which upgrades it
// to v3; this build then migrates v3 → v4 without replaying old segments.
const CurrentSchemaVersion = 4

// MinMigratableSchemaVersion is the oldest schema this build accepts.
const MinMigratableSchemaVersion = 3

// MigrationStatus describes whether the database needs a schema or data
// migration. It is safe to call while the service is running.
type MigrationStatus struct {
	SchemaVersion          int    `json:"schema_version"`
	CurrentVersion         int    `json:"current_version"`
	NeedsMigration         bool   `json:"needs_migration"`
	NeedsSchemaMigration   bool   `json:"needs_schema_migration"`
	NeedsDataMigration     bool   `json:"needs_data_migration"`
	EmptyPredicate         int    `json:"empty_predicate"`
	EmptyRelationshipFacet int    `json:"empty_relationship_facet"`
	Relationship           int    `json:"relationship"`
	Personas               int    `json:"personas"`
	PinnedCore             int    `json:"pinned_core"`
	Relations              int    `json:"relations"`
	FTSRows                int    `json:"fts_rows"`
	FTSTokenizer           string `json:"fts_tokenizer,omitempty"`
	Total                  int    `json:"total"`
	Active                 int    `json:"active"`
	DBPath                 string `json:"db_path"`
	DBSize                 int64  `json:"db_size"`
	Backup                 string `json:"backup,omitempty"`
	LastMigrationAt        int64  `json:"last_migration_at,omitempty"`

	// V4 additions.
	Domains      int `json:"domains"`
	OriginEvents int `json:"origin_events"`
	Jobs         int `json:"jobs"`
	Dependencies int `json:"dependencies"`

	// OptionalMigrations lists add-on objects that an explicit migrate would
	// create (currently entry_embeddings for semantic retrieval). Their absence
	// never blocks startup, and they are not part of NeedsSchemaMigration.
	OptionalMigrations []string `json:"optional_migrations,omitempty"`
}

// MigrationReport is returned after applying the migration chain.
type MigrationReport struct {
	PreviousSchemaVersion int    `json:"previous_schema_version"`
	SchemaVersion         int    `json:"schema_version"`
	Total                 int    `json:"total"`
	Active                int    `json:"active"`
	Backup                string `json:"backup"`
	FTSTokenizer          string `json:"fts_tokenizer"`
	FTSRows               int    `json:"fts_rows"`

	// Legacy field names stay for the dashboard that still renders them; the
	// v3 data-repair segments no longer run, so they are always zero.
	EmptyPredicate          int `json:"empty_predicate"`
	UpdatedPredicates       int `json:"updated_predicates"`
	MappedRelationships     int `json:"mapped_relationships"`
	MappedPredicates        int `json:"mapped_predicates"`
	Reclassified            int `json:"reclassified"`
	Restored                int `json:"restored"`
	BackfilledSources       int `json:"backfilled_sources"`
	DroppedOrphanSources    int `json:"dropped_orphan_sources"`
	DroppedOrphanSupersedes int `json:"dropped_orphan_supersedes"`

	// V4 additions.
	SourcesRebuilt    int `json:"sources_rebuilt"`
	DomainsCreated    int `json:"domains_created"`
	EntriesWithDomain int `json:"entries_with_domain"`
	JobsScheduled     int `json:"jobs_scheduled"`
}

func (s *Store) schemaVersionLocked(ctx context.Context) int {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key='schema_version'`).Scan(&raw)
	if err != nil {
		return 0
	}
	var v int
	_, _ = fmt.Sscanf(raw, "%d", &v)
	return v
}

func (s *Store) metaValueLocked(ctx context.Context, key string) string {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key=?`, key).Scan(&raw); err != nil {
		return ""
	}
	return raw
}

func (s *Store) setMetaLocked(ctx context.Context, tx *sql.Tx, key, value string) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO meta(key,value) VALUES(?,?)
		 ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (s *Store) tableExistsLocked(ctx context.Context, table string) bool {
	var one int
	err := s.db.QueryRowContext(ctx,
		`SELECT 1 FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&one)
	return err == nil
}

func (s *Store) triggerExistsLocked(ctx context.Context, trigger string) bool {
	var one int
	err := s.db.QueryRowContext(ctx,
		`SELECT 1 FROM sqlite_master WHERE type='trigger' AND name=?`, trigger).Scan(&one)
	return err == nil
}

func (s *Store) tableColumnsLocked(ctx context.Context, table string) map[string]bool {
	cols := map[string]bool{}
	rows, err := s.db.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
	if err != nil {
		return cols
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			return cols
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		return cols
	}
	return cols
}

func (s *Store) hasColumnLocked(ctx context.Context, table, column string) bool {
	return s.tableColumnsLocked(ctx, table)[column]
}

// tableSQLLocked returns the CREATE statement recorded in sqlite_master.
func (s *Store) tableSQLLocked(ctx context.Context, table string) string {
	var sqlText string
	if err := s.db.QueryRowContext(ctx,
		`SELECT sql FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&sqlText); err != nil {
		return ""
	}
	return sqlText
}

// backupWithRotation writes a VACUUM INTO snapshot under memory/backups,
// including the independent forget ledger, and keeps only the newest two
// snapshots of each. The ledger is part of the recovery contract: restoring an
// old database without its newest ledger can resurrect forgotten content.
func (s *Store) backupWithRotation(ctx context.Context, label string) (string, error) {
	dir := filepath.Join(filepath.Dir(s.path), "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("memstore: create backup dir: %w", err)
	}
	if s.ledger == nil {
		return "", fmt.Errorf("memstore: backup requires a healthy forget ledger: %v", s.ledgerErr)
	}
	stamp := time.Now().Format("20060102-150405")
	base := filepath.Join(dir, "memory.db.bak-"+stamp)
	dst := base
	for i := 1; ; i++ {
		if _, err := os.Stat(dst); errors.Is(err, os.ErrNotExist) {
			break
		} else if err != nil {
			return "", fmt.Errorf("memstore: stat backup destination: %w", err)
		}
		dst = fmt.Sprintf("%s-%d", base, i)
	}
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, dst); err != nil {
		return "", fmt.Errorf("memstore: backup %s: %w", label, err)
	}
	warnChmodFailure("memory.db.bak", os.Chmod(dst, 0o600))

	ledgerBase := filepath.Join(dir, "forget-ledger.db.bak-"+stamp)
	ledgerDst := ledgerBase
	for i := 1; ; i++ {
		if _, err := os.Stat(ledgerDst); errors.Is(err, os.ErrNotExist) {
			break
		} else if err != nil {
			return "", fmt.Errorf("memstore: stat ledger backup destination: %w", err)
		}
		ledgerDst = fmt.Sprintf("%s-%d", ledgerBase, i)
	}
	if err := s.ledger.BackupTo(ctx, ledgerDst); err != nil {
		return "", fmt.Errorf("memstore: backup ledger: %w", err)
	}
	s.rotateBackups(dir, 2)
	return dst, nil
}

func (s *Store) rotateBackups(dir string, keep int) {
	for _, pattern := range []string{"memory.db.bak-*", "forget-ledger.db.bak-*"} {
		files, _ := filepath.Glob(filepath.Join(dir, pattern))
		sort.Sort(sort.Reverse(sort.StringSlice(files)))
		for i, f := range files {
			if i >= keep {
				_ = os.Remove(f)
			}
		}
	}
}

type ftsPlan struct {
	available bool
	tokenizer string
}

// detectFTS probes FTS5 and the trigram tokenizer before the transaction. A
// build without trigram falls back to unicode61 instead of failing migration.
func (s *Store) detectFTS(ctx context.Context) ftsPlan {
	var enabled int
	if err := s.db.QueryRowContext(ctx,
		`SELECT sqlite_compileoption_used('ENABLE_FTS5')`).Scan(&enabled); err != nil || enabled != 1 {
		return ftsPlan{tokenizer: "none"}
	}
	if _, err := s.db.ExecContext(ctx,
		`CREATE VIRTUAL TABLE IF NOT EXISTS _trigram_probe USING fts5(content, tokenize="trigram")`); err == nil {
		_, _ = s.db.ExecContext(ctx, `DROP TABLE IF EXISTS _trigram_probe`)
		return ftsPlan{available: true, tokenizer: "trigram"}
	}
	return ftsPlan{available: true, tokenizer: "unicode61"}
}

func (s *Store) ftsCompleteLocked(ctx context.Context, fts ftsPlan) bool {
	if !fts.available {
		return true
	}
	return s.tableExistsLocked(ctx, "entries_fts") &&
		s.triggerExistsLocked(ctx, "entries_ai") &&
		s.triggerExistsLocked(ctx, "entries_ad") &&
		s.triggerExistsLocked(ctx, "entries_au")
}

// MigrationStatus reports whether the database still needs schema or data
// migration. It is safe to call while the service is running.
func (s *Store) MigrationStatus(ctx context.Context) (MigrationStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	version := s.schemaVersionLocked(ctx)
	tokenizer := s.metaValueLocked(ctx, "fts_tokenizer")
	fts := ftsPlan{available: tokenizer != "none", tokenizer: tokenizer}
	plan := s.planV4(ctx)

	st := MigrationStatus{
		SchemaVersion:        version,
		CurrentVersion:       CurrentSchemaVersion,
		NeedsSchemaMigration: version != CurrentSchemaVersion || !plan.complete() || !s.ftsCompleteLocked(ctx, fts),
		DBPath:               s.path,
		Backup:               s.metaValueLocked(ctx, "last_migration_backup"),
		FTSTokenizer:         tokenizer,
	}
	if raw := s.metaValueLocked(ctx, "last_migration_at"); raw != "" {
		_, _ = fmt.Sscanf(raw, "%d", &st.LastMigrationAt)
	}
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM entries`).Scan(&st.Total)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM entries WHERE status='active'`).Scan(&st.Active)
	_ = s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM entries WHERE TRIM(predicate)=''`).Scan(&st.EmptyPredicate)
	_ = s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM entries WHERE status='active' AND layer='relationship' AND TRIM(facet)=''`).
		Scan(&st.EmptyRelationshipFacet)
	_ = s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM entries WHERE status='active' AND layer='relationship'`).Scan(&st.Relationship)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM personas`).Scan(&st.Personas)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM entries WHERE pinned_core=1`).Scan(&st.PinnedCore)
	if s.tableExistsLocked(ctx, "memory_relations") {
		st.Relations, _ = s.countLocked(ctx, "memory_relations")
	}
	if s.tableExistsLocked(ctx, "entries_fts") {
		_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM entries_fts`).Scan(&st.FTSRows)
	}
	if s.tableExistsLocked(ctx, "memory_domains") {
		st.Domains, _ = s.countLocked(ctx, "memory_domains")
	}
	if !s.tableExistsLocked(ctx, "entry_embeddings") {
		st.OptionalMigrations = append(st.OptionalMigrations, "entry_embeddings")
	}
	if !s.tableExistsLocked(ctx, "entry_embedding_chunks") {
		st.OptionalMigrations = append(st.OptionalMigrations, "entry_embedding_chunks")
	}
	if s.tableExistsLocked(ctx, "memory_origin_events") {
		st.OriginEvents, _ = s.countLocked(ctx, "memory_origin_events")
	}
	if s.tableExistsLocked(ctx, "memory_jobs") {
		st.Jobs, _ = s.countLocked(ctx, "memory_jobs")
	}
	if s.tableExistsLocked(ctx, "memory_dependencies") {
		st.Dependencies, _ = s.countLocked(ctx, "memory_dependencies")
	}
	if info, err := os.Stat(s.path); err == nil {
		st.DBSize = info.Size()
	}
	// Empty predicates are a data-quality signal, not an actionable schema
	// migration. Keeping this false prevents a permanent banner that the v4
	// segment cannot clear.
	st.NeedsDataMigration = false
	st.NeedsMigration = st.NeedsSchemaMigration
	return st, nil
}

func (s *Store) countLocked(ctx context.Context, table string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&n)
	return n, err
}

// ApplyMigration upgrades a v3 database to v4. It is the `picoclaw memory
// migrate` entry point and never deletes entries.
func (s *Store) ApplyMigration(ctx context.Context) (MigrationReport, error) {
	previous := s.openedSchema
	if previous == 0 {
		previous = s.schemaVersionLocked(ctx)
	}
	if err := s.migrateSchema(ctx); err != nil {
		return MigrationReport{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// `memory migrate` is an explicit maintenance command: it always leaves a
	// VACUUM INTO snapshot, even when the schema was already current, so an
	// operator has a rollback point. A stale meta path is not trusted.
	backupPath := s.metaValueLocked(ctx, "last_migration_backup")
	needBackup := strings.TrimSpace(backupPath) == ""
	if !needBackup {
		if _, statErr := os.Stat(backupPath); statErr != nil {
			needBackup = true
		}
	}
	if needBackup {
		backup, err := s.backupWithRotation(ctx, "migrate")
		if err != nil {
			return MigrationReport{}, err
		}
		if _, err := s.db.ExecContext(ctx,
			`INSERT INTO meta(key,value) VALUES('last_migration_backup',?)
			 ON CONFLICT(key) DO UPDATE SET value=excluded.value`, backup); err != nil {
			return MigrationReport{}, fmt.Errorf("memstore: persist last_migration_backup: %w", err)
		}
	}

	report := MigrationReport{PreviousSchemaVersion: previous}
	s.pendingMigration.Store(false)
	report.SchemaVersion = s.schemaVersionLocked(ctx)
	report.Backup = s.metaValueLocked(ctx, "last_migration_backup")
	report.FTSTokenizer = s.metaValueLocked(ctx, "fts_tokenizer")
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM entries`).Scan(&report.Total)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM entries WHERE status='active'`).Scan(&report.Active)
	_ = s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM entries WHERE TRIM(predicate)=''`).Scan(&report.EmptyPredicate)
	if report.FTSTokenizer != "none" {
		_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM entries_fts`).Scan(&report.FTSRows)
	}
	_ = s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM entries WHERE domain_id <> 'legacy_unassigned'`).Scan(&report.EntriesWithDomain)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sources`).Scan(&report.SourcesRebuilt)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM memory_domains`).Scan(&report.DomainsCreated)
	return report, nil
}

// RepairPreviewData reports how many rows a v4 self-heal would touch. It does
// not write anything. The v3 hard-coded data repairs are gone with the v3
// migration chain.
func (s *Store) RepairPreviewData(ctx context.Context) (map[string]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]int{}
	queries := map[string]string{
		"empty_predicate":      `SELECT COUNT(*) FROM entries WHERE TRIM(predicate)=''`,
		"uncategorized_active": `SELECT COUNT(*) FROM entries WHERE status='active' AND predicate='待分类'`,
		"unsourced":            `SELECT COUNT(*) FROM entries e WHERE NOT EXISTS (SELECT 1 FROM sources s WHERE s.entry_id=e.id)`,
		"legacy_unassigned":    `SELECT COUNT(*) FROM entries WHERE domain_id='legacy_unassigned'`,
		"stale_schema":         `SELECT COUNT(*) FROM meta WHERE key='schema_version' AND value <> '4'`,
	}
	for key, q := range queries {
		var n int
		if err := s.db.QueryRowContext(ctx, q).Scan(&n); err != nil {
			return nil, err
		}
		out[key] = n
	}
	return out, nil
}

// repairMissingDefaultDomain restores only the known default domain row after
// an explicit backup. It never assigns an owner, guesses another domain or
// creates business tables.
func (s *Store) repairMissingDefaultDomain(ctx context.Context) error {
	var tableCount int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='memory_domains'`).
		Scan(&tableCount); err != nil {
		return err
	}
	if tableCount == 0 {
		return nil // migrateSchema creates the table and its default row.
	}
	var domainCount int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM memory_domains WHERE domain_id=?`,
		DomainLegacyUnassigned).Scan(&domainCount); err != nil {
		return err
	}
	if domainCount > 0 {
		return nil
	}
	backup, err := s.backupWithRotation(ctx, "default-domain")
	if err != nil {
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
	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO memory_domains
		 (domain_id,owner_principal_id,scope_key,status,policy_epoch,created_at,updated_at)
		 VALUES(?,'','','active',1,?,?)`,
		DomainLegacyUnassigned, now, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO meta(key,value) VALUES('last_migration_backup',?)
		 ON CONFLICT(key) DO UPDATE SET value=excluded.value`, backup); err != nil {
		return err
	}
	return tx.Commit()
}

// RepairData re-runs the idempotent v4 segment: it heals missing columns,
// tables, indexes and the FTS projection without deleting data.
func (s *Store) RepairData(ctx context.Context) (MigrationReport, error) {
	previous := s.schemaVersionLocked(ctx)
	report := MigrationReport{PreviousSchemaVersion: previous}
	if err := s.repairMissingDefaultDomain(ctx); err != nil {
		return MigrationReport{}, err
	}
	if err := s.migrateSchema(ctx); err != nil {
		return MigrationReport{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// migrateSchema created the required pre-change snapshot when any v4
	// repair was necessary. Never take the backup after mutating the database.
	report.SchemaVersion = s.schemaVersionLocked(ctx)
	s.pendingMigration.Store(false)
	report.Backup = s.metaValueLocked(ctx, "last_migration_backup")
	report.FTSTokenizer = s.metaValueLocked(ctx, "fts_tokenizer")
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM entries`).Scan(&report.Total)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM entries WHERE status='active'`).Scan(&report.Active)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sources`).Scan(&report.SourcesRebuilt)
	return report, nil
}

// BackupCount returns how many rotated backups exist.
func (s *Store) BackupCount() int {
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(s.path), "backups", "memory.db.bak-*"))
	return len(files)
}

// Tokenizer returns the FTS tokenizer recorded in meta.
func (s *Store) Tokenizer(ctx context.Context) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.TrimSpace(s.metaValueLocked(ctx, "fts_tokenizer"))
}
