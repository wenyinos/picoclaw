package memstore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sipeed/picoclaw/pkg/logger"
)

// LedgerObligationProof is the immutable identity plus current state of one
// forget obligation. It contains digests and identifiers only, never text.
type LedgerObligationProof struct {
	Seq            int64  `json:"seq"`
	RequestID      string `json:"request_id"`
	DomainID       string `json:"domain_id,omitempty"`
	ScopeJSON      string `json:"scope_json,omitempty"`
	SelectorType   string `json:"selector_type"`
	SelectorDigest string `json:"selector_digest"`
	HashVersion    string `json:"hash_version"`
	KeyID          string `json:"key_id"`
	TargetManifest string `json:"target_manifest"`
	Status         string `json:"status"`
	AppliedSeq     int64  `json:"applied_seq,omitempty"`
	CreatedAt      int64  `json:"created_at"`
}

// LedgerSnapshotProof is a comparable view of a ledger plus its obligations.
type LedgerSnapshotProof struct {
	UUID             string                  `json:"ledger_uuid"`
	KeyID            string                  `json:"ledger_key_id"`
	KeyIDs           []string                `json:"key_ids,omitempty"`
	MaxSeq           int64                   `json:"max_seq"`
	Pending          int64                   `json:"pending"`
	Blocked          int64                   `json:"blocked"`
	Applied          int64                   `json:"applied"`
	ObligationDigest string                  `json:"obligation_digest,omitempty"`
	Obligations      []LedgerObligationProof `json:"obligations,omitempty"`
}

// LedgerPairingProof is the compact ledger side of a backup pairing proof.
type LedgerPairingProof struct {
	UUID             string   `json:"ledger_uuid"`
	KeyID            string   `json:"ledger_key_id"`
	KeyIDs           []string `json:"key_ids,omitempty"`
	MaxSeq           int64    `json:"max_seq"`
	Pending          int64    `json:"pending"`
	Blocked          int64    `json:"blocked"`
	Applied          int64    `json:"applied"`
	ObligationDigest string   `json:"obligation_digest,omitempty"`
}

// MemoryPairProof records that the memory snapshot and ledger snapshot were
// taken at the same logical point while both databases were write-locked.
type MemoryPairProof struct {
	SchemaVersion  int                `json:"schema_version"`
	MemoryRevision int64              `json:"memory_revision"`
	Ledger         LedgerPairingProof `json:"ledger"`
}

func effectiveKeyIDs(activeKeyID string, keyIDs []string) []string {
	if len(keyIDs) == 0 {
		if activeKeyID == "" {
			return nil
		}
		return []string{activeKeyID}
	}
	seen := make(map[string]bool, len(keyIDs)+1)
	out := make([]string, 0, len(keyIDs)+1)
	for _, id := range keyIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if activeKeyID != "" && !seen[activeKeyID] {
		out = append(out, activeKeyID)
	}
	return out
}

func keySetContains(keyIDs []string, target string) bool {
	target = strings.TrimSpace(target)
	if target == "" {
		return false
	}
	for _, id := range keyIDs {
		if strings.TrimSpace(id) == target {
			return true
		}
	}
	return false
}

func (s LedgerSnapshotProof) Pairing() LedgerPairingProof {
	return LedgerPairingProof{
		UUID: s.UUID, KeyID: s.KeyID, KeyIDs: append([]string(nil), s.KeyIDs...), MaxSeq: s.MaxSeq,
		Pending: s.Pending, Blocked: s.Blocked, Applied: s.Applied,
		ObligationDigest: s.ObligationDigest,
	}
}

func (p LedgerPairingProof) matches(s LedgerSnapshotProof) bool {
	if p.UUID != s.UUID || p.KeyID != s.KeyID || p.MaxSeq != s.MaxSeq ||
		p.Pending != s.Pending || p.Blocked != s.Blocked || p.Applied != s.Applied ||
		(p.ObligationDigest != "" && p.ObligationDigest != s.ObligationDigest) {
		return false
	}
	if len(p.KeyIDs) > 0 {
		snapKeys := effectiveKeyIDs(s.KeyID, s.KeyIDs)
		for _, id := range p.KeyIDs {
			if !keySetContains(snapKeys, id) {
				return false
			}
		}
	}
	return true
}

func obligationDigest(obligations []LedgerObligationProof) string {
	raw, _ := json.Marshal(obligations)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Snapshot returns the ledger identity, counts and every obligation in seq
// order.
func (l *ForgetLedger) Snapshot(ctx context.Context) (LedgerSnapshotProof, error) {
	if l == nil || l.db == nil {
		return LedgerSnapshotProof{}, fmt.Errorf("memstore: forget ledger unavailable")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	rows, err := l.db.QueryContext(ctx,
		`SELECT seq,request_id,domain_id,scope_json,selector_type,selector_digest,
		        hash_version,key_id,target_manifest,status,applied_seq,created_at
		 FROM forget_journal ORDER BY seq`)
	if err != nil {
		return LedgerSnapshotProof{}, err
	}
	defer rows.Close()
	out := LedgerSnapshotProof{
		UUID:        l.uuid,
		KeyID:       l.keyID,
		KeyIDs:      l.keyIDsLocked(),
		Obligations: []LedgerObligationProof{},
	}
	for rows.Next() {
		var o LedgerObligationProof
		if err := rows.Scan(&o.Seq, &o.RequestID, &o.DomainID, &o.ScopeJSON, &o.SelectorType,
			&o.SelectorDigest, &o.HashVersion, &o.KeyID, &o.TargetManifest, &o.Status,
			&o.AppliedSeq, &o.CreatedAt); err != nil {
			return LedgerSnapshotProof{}, err
		}
		out.Obligations = append(out.Obligations, o)
		if o.Seq > out.MaxSeq {
			out.MaxSeq = o.Seq
		}
		switch o.Status {
		case "pending":
			out.Pending++
		case "blocked":
			out.Blocked++
		case "applied":
			out.Applied++
		}
	}
	if err := rows.Err(); err != nil {
		return LedgerSnapshotProof{}, err
	}
	out.ObligationDigest = obligationDigest(out.Obligations)
	return out, nil
}

// ReadLedgerSnapshotFile opens an existing ledger file and returns its
// snapshot. The caller is responsible for treating failures as fatal.
func ReadLedgerSnapshotFile(ctx context.Context, path string) (LedgerSnapshotProof, error) {
	ledger, err := OpenExistingForgetLedger(path)
	if err != nil {
		return LedgerSnapshotProof{}, err
	}
	snap, snapErr := ledger.Snapshot(ctx)
	closeErr := ledger.Close()
	if snapErr != nil {
		return LedgerSnapshotProof{}, snapErr
	}
	if closeErr != nil {
		return LedgerSnapshotProof{}, closeErr
	}
	return snap, nil
}

func obligationStatusRank(status string) int {
	switch status {
	case "pending":
		return 0
	case "blocked":
		return 1
	case "applied":
		return 2
	default:
		return -1
	}
}

func sameObligationIdentity(a, b LedgerObligationProof) bool {
	return a.Seq == b.Seq && a.RequestID == b.RequestID && a.DomainID == b.DomainID &&
		a.ScopeJSON == b.ScopeJSON && a.SelectorType == b.SelectorType &&
		a.SelectorDigest == b.SelectorDigest && a.HashVersion == b.HashVersion &&
		a.KeyID == b.KeyID && a.TargetManifest == b.TargetManifest && a.CreatedAt == b.CreatedAt
}

// CompareLedgerSnapshots verifies that archive carries the same ledger UUID,
// a key id present in the active ledger keyring, and every active obligation
// at an equal or newer state.
func CompareLedgerSnapshots(archive, active LedgerSnapshotProof) error {
	if archive.UUID == "" || archive.KeyID == "" {
		return fmt.Errorf("memstore: archive ledger has no usable identity")
	}
	if archive.UUID != active.UUID {
		return fmt.Errorf("memstore: backup forget ledger identity differs from the active ledger")
	}
	activeKeys := effectiveKeyIDs(active.KeyID, active.KeyIDs)
	if !keySetContains(activeKeys, archive.KeyID) {
		return fmt.Errorf("memstore: backup forget ledger identity differs from the active ledger")
	}
	for _, obligation := range archive.Obligations {
		if obligation.KeyID != "" && !keySetContains(activeKeys, obligation.KeyID) {
			return fmt.Errorf(
				"memstore: backup forget ledger obligation %d references unknown key %q",
				obligation.Seq,
				obligation.KeyID,
			)
		}
	}
	bySeq := make(map[int64]LedgerObligationProof, len(archive.Obligations))
	for _, obligation := range archive.Obligations {
		bySeq[obligation.Seq] = obligation
	}
	for _, current := range active.Obligations {
		previous, ok := bySeq[current.Seq]
		if !ok {
			return fmt.Errorf(
				"memstore: backup forget ledger is older than the active forget ledger (missing obligation %d)",
				current.Seq,
			)
		}
		if !sameObligationIdentity(previous, current) {
			return fmt.Errorf(
				"memstore: backup forget ledger obligation %d differs from the active ledger",
				current.Seq,
			)
		}
		archiveRank, activeRank := obligationStatusRank(previous.Status), obligationStatusRank(current.Status)
		if archiveRank < 0 || activeRank < 0 || archiveRank < activeRank {
			return fmt.Errorf(
				"memstore: backup forget ledger obligation %d is older than the active ledger",
				current.Seq,
			)
		}
		if current.Status == "applied" && previous.Status == "applied" &&
			previous.AppliedSeq < current.AppliedSeq {
			return fmt.Errorf("memstore: backup forget ledger applied state for obligation %d is older", current.Seq)
		}
	}
	return nil
}

// IsUninitializedInstall reports whether the target has no memory database,
// no ledger and no historical obligations. A fresh Store may have created an
// empty identity on open; that still counts as uninitialized only while it has
// never held an obligation or entry.
func IsUninitializedInstall(ctx context.Context, dbPath string) (bool, error) {
	ledgerPath := LedgerPathFor(dbPath)
	if _, err := os.Stat(dbPath); err == nil {
		entries, err := countSQLiteEntries(dbPath)
		if err != nil {
			return false, err
		}
		if entries > 0 {
			return false, nil
		}
		operations, err := countSQLiteTable(dbPath, "memory_operations")
		if err != nil {
			return false, err
		}
		if operations > 0 {
			return false, nil
		}
		if _, err := os.Stat(ledgerPath); err == nil {
			snap, err := ReadLedgerSnapshotFile(ctx, ledgerPath)
			if err != nil {
				return false, err
			}
			if len(snap.Obligations) > 0 {
				return false, nil
			}
			return true, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
		return true, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if _, err := os.Stat(ledgerPath); err == nil {
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	return true, nil
}

func countSQLiteTable(path, table string) (int, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return 0, nil
		}
		return 0, err
	}
	return n, nil
}

// CountAppliedObligationsMissingProof returns how many applied intents have no
// matching forget operation in the main database. The operation row is written
// in the same transaction as the deletion, so its presence is the proof that
// the main phase committed.
func CountAppliedObligationsMissingProof(ctx context.Context, db *sql.DB, snap LedgerSnapshotProof) ([]string, error) {
	applied := make([]string, 0)
	for _, obligation := range snap.Obligations {
		if obligation.Status == "applied" {
			applied = append(applied, obligation.RequestID)
		}
	}
	if len(applied) == 0 {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx,
		`SELECT DISTINCT request_id FROM memory_operations
		 WHERE operation IN ('forget','replay_forget') AND request_id <> ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	proven := map[string]bool{}
	for rows.Next() {
		var requestID string
		if err := rows.Scan(&requestID); err != nil {
			return nil, err
		}
		proven[requestID] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var missing []string
	for _, requestID := range applied {
		if !proven[requestID] {
			missing = append(missing, requestID)
		}
	}
	return missing, nil
}

// VacuumInto writes a consistent SQLite snapshot using a fresh connection.
func VacuumInto(ctx context.Context, src, dst string) error {
	if _, err := os.Stat(src); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	_ = os.Remove(dst)
	db, err := sql.Open("sqlite", src)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, `PRAGMA busy_timeout=5000`); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, dst); err != nil {
		return err
	}
	return os.Chmod(dst, 0o600)
}

// SnapshotMemoryPair takes memory and ledger snapshots at one logical point.
// Both databases hold an IMMEDIATE write transaction for the whole operation,
// so no other writer on either database can commit between the snapshots.
func SnapshotMemoryPair(ctx context.Context, dbPath, memoryDst, ledgerDst string) (MemoryPairProof, error) {
	dbPath = filepath.Clean(dbPath)
	ledgerPath := LedgerPathFor(dbPath)
	if _, err := os.Stat(dbPath); err != nil {
		return MemoryPairProof{}, fmt.Errorf("memstore: memory database unavailable: %w", err)
	}
	if _, err := os.Stat(ledgerPath); err != nil {
		return MemoryPairProof{}, fmt.Errorf("memstore: forget ledger unavailable: %w", err)
	}
	lockConn := func(path string) (*sql.DB, *sql.Conn, error) {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			return nil, nil, err
		}
		db.SetMaxOpenConns(1)
		if _, err := db.ExecContext(ctx, `PRAGMA busy_timeout=5000`); err != nil {
			_ = db.Close()
			return nil, nil, err
		}
		conn, err := db.Conn(ctx)
		if err != nil {
			_ = db.Close()
			return nil, nil, err
		}
		if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
			_ = conn.Close()
			_ = db.Close()
			return nil, nil, err
		}
		return db, conn, nil
	}
	memDB, memConn, err := lockConn(dbPath)
	if err != nil {
		return MemoryPairProof{}, fmt.Errorf("memstore: lock memory database for snapshot: %w", err)
	}
	defer func() {
		if _, rollbackErr := memConn.ExecContext(context.Background(), `ROLLBACK`); rollbackErr != nil {
			logger.WarnCF("memstore", "snapshot memory rollback failed", map[string]any{"error": rollbackErr.Error()})
		}
		_ = memConn.Close()
		_ = memDB.Close()
	}()
	ledDB, ledConn, err := lockConn(ledgerPath)
	if err != nil {
		return MemoryPairProof{}, fmt.Errorf("memstore: lock forget ledger for snapshot: %w", err)
	}
	defer func() {
		if _, rollbackErr := ledConn.ExecContext(context.Background(), `ROLLBACK`); rollbackErr != nil {
			logger.WarnCF("memstore", "snapshot ledger rollback failed", map[string]any{"error": rollbackErr.Error()})
		}
		_ = ledConn.Close()
		_ = ledDB.Close()
	}()
	if err := VacuumInto(ctx, dbPath, memoryDst); err != nil {
		return MemoryPairProof{}, fmt.Errorf("memstore: snapshot memory db: %w", err)
	}
	if err := VacuumInto(ctx, ledgerPath, ledgerDst); err != nil {
		return MemoryPairProof{}, fmt.Errorf("memstore: snapshot forget ledger: %w", err)
	}
	schema, err := inspectSQLiteSchema(memoryDst)
	if err != nil {
		return MemoryPairProof{}, fmt.Errorf("memstore: inspect memory snapshot: %w", err)
	}
	revision, err := readMemoryRevision(memoryDst)
	if err != nil {
		return MemoryPairProof{}, fmt.Errorf("memstore: read memory snapshot revision: %w", err)
	}
	ledgerSnap, err := ReadLedgerSnapshotFile(ctx, ledgerDst)
	if err != nil {
		return MemoryPairProof{}, fmt.Errorf("memstore: inspect ledger snapshot: %w", err)
	}
	return MemoryPairProof{
		SchemaVersion: schema, MemoryRevision: revision, Ledger: ledgerSnap.Pairing(),
	}, nil
}

func readMemoryRevision(path string) (int64, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var raw string
	err = db.QueryRow(`SELECT value FROM meta WHERE key='revision'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var revision int64
	if _, err := fmt.Sscanf(raw, "%d", &revision); err != nil {
		return 0, err
	}
	return revision, nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// SchemaVersionAt reads the schema version recorded in a SQLite memory file
// without opening a Store or mutating it.
func SchemaVersionAt(path string) (int, error) {
	return inspectSQLiteSchema(path)
}

// ValidateMemorySnapshot performs the structural checks that must pass before
// a restored v4 database can be installed. Schema v3 is validated after the
// explicit migration step.
func ValidateMemorySnapshot(ctx context.Context, dbPath string) error {
	schema, err := inspectSQLiteSchema(dbPath)
	if err != nil {
		return fmt.Errorf("memstore: inspect snapshot schema: %w", err)
	}
	if schema != CurrentSchemaVersion {
		return nil
	}
	st, err := Open(dbPath)
	if err != nil {
		return fmt.Errorf("memstore: open restored memory database: %w", err)
	}
	defer st.Close()
	if st.PendingMigration() {
		return fmt.Errorf("memstore: restored v4 memory database is missing required schema objects")
	}
	status, err := st.RecoveryStatus(ctx)
	if err != nil {
		return fmt.Errorf("memstore: evaluate restored memory database: %w", err)
	}
	if !status.SchemaReady || !status.DomainRegistryOK || !status.LedgerReady || status.AppliedUnverified > 0 {
		return fmt.Errorf("memstore: restored memory database is structurally invalid (%s)",
			strings.Join(status.Issues, ","))
	}
	return nil
}

// InspectRestoredMemory validates the structure of a restored database and
// returns its readiness. Structural failures return an error (the caller must
// roll back); pending cleanup/intent obligations are reported through
// health.Ready=false without an error.
func InspectRestoredMemory(ctx context.Context, dbPath string) (*RestoreHealth, error) {
	st, err := Open(dbPath)
	if err != nil {
		return nil, fmt.Errorf("memstore: open restored memory database: %w", err)
	}
	if st.PendingMigration() {
		_ = st.Close()
		return nil, fmt.Errorf("memstore: restored memory database is missing required schema objects")
	}
	status, statusErr := st.RecoveryStatus(ctx)
	closeErr := st.Close()
	if statusErr != nil {
		return nil, fmt.Errorf("memstore: evaluate restored memory database: %w", statusErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("memstore: close restored memory database: %w", closeErr)
	}
	health := &RestoreHealth{
		Ready: status.Ready, SchemaReady: status.SchemaReady, LedgerReady: status.LedgerReady,
		DomainRegistryOK: status.DomainRegistryOK, AppliedUnverified: status.AppliedUnverified,
		PendingIntents: status.PendingIntents, BlockedIntents: status.BlockedIntents,
		PendingCleanup: status.PendingCleanup, BlockedCleanup: status.BlockedCleanup,
		Issues: append([]string(nil), status.Issues...),
	}
	if !status.SchemaReady || !status.DomainRegistryOK || !status.LedgerReady || status.AppliedUnverified > 0 {
		return health, fmt.Errorf("memstore: restored memory database is structurally invalid (%s)",
			strings.Join(status.Issues, ","))
	}
	return health, nil
}

// VerifyMemoryPairProof checks that extracted snapshot files match the pairing
// proof recorded at backup time.
func VerifyMemoryPairProof(ctx context.Context, dbPath string, proof MemoryPairProof) error {
	schema, err := inspectSQLiteSchema(dbPath)
	if err != nil {
		return err
	}
	if schema != proof.SchemaVersion {
		return fmt.Errorf("memstore: memory snapshot schema %d does not match manifest %d", schema, proof.SchemaVersion)
	}
	revision, err := readMemoryRevision(dbPath)
	if err != nil {
		return err
	}
	if revision != proof.MemoryRevision {
		return fmt.Errorf(
			"memstore: memory snapshot revision %d does not match manifest %d",
			revision,
			proof.MemoryRevision,
		)
	}
	ledgerSnap, err := ReadLedgerSnapshotFile(ctx, LedgerPathFor(dbPath))
	if err != nil {
		return fmt.Errorf("memstore: read ledger snapshot: %w", err)
	}
	if !proof.Ledger.matches(ledgerSnap) {
		return fmt.Errorf("memstore: ledger snapshot does not match the recorded pairing proof")
	}
	return nil
}

// ValidateRestoreLedgerAgainstActive compares an archive ledger snapshot with
// the active installation's ledger. It returns whether the archive would
// replace the active ledger identity. Missing, corrupt, or unprovable active
// state is rejected; only a truly uninitialized installation may adopt a
// different ledger identity.
func ValidateRestoreLedgerAgainstActive(
	ctx context.Context,
	activeDBPath string,
	archive LedgerSnapshotProof,
) (bool, error) {
	activeDBPath = filepath.Clean(activeDBPath)
	ledgerPath := LedgerPathFor(activeDBPath)
	dbExists := fileExists(activeDBPath)
	ledgerExists := fileExists(ledgerPath)
	if !ledgerExists {
		if dbExists {
			return false, fmt.Errorf("memstore: active forget ledger is missing; refusing regular restore")
		}
		return true, nil
	}
	activeSnap, err := ReadLedgerSnapshotFile(ctx, ledgerPath)
	if err != nil {
		return false, fmt.Errorf("memstore: active forget ledger unavailable: %w", err)
	}
	if activeSnap.UUID == archive.UUID &&
		keySetContains(effectiveKeyIDs(activeSnap.KeyID, activeSnap.KeyIDs), archive.KeyID) {
		if err := CompareLedgerSnapshots(archive, activeSnap); err != nil {
			return false, err
		}
		return false, nil
	}
	if !dbExists {
		if len(activeSnap.Obligations) > 0 {
			return false, fmt.Errorf("memstore: backup forget ledger identity differs from the active ledger")
		}
		return true, nil
	}
	entries, err := countSQLiteEntries(activeDBPath)
	if err != nil {
		return false, fmt.Errorf("memstore: inspect active memory database: %w", err)
	}
	ops, err := countSQLiteTable(activeDBPath, "memory_operations")
	if err != nil {
		return false, fmt.Errorf("memstore: inspect active memory operations: %w", err)
	}
	if entries > 0 || ops > 0 || len(activeSnap.Obligations) > 0 {
		return false, fmt.Errorf("memstore: backup forget ledger identity differs from the active ledger")
	}
	return true, nil
}
