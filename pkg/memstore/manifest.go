package memstore

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const (
	// DependencyTypeUsedIn marks reverse dependencies from entries, personas,
	// or relationship keys to derived artifacts (turns, summaries) that consumed them.
	DependencyTypeUsedIn = "used_in"

	ParentKindEntry        = "entry"
	ParentKindPersona      = "persona"
	ParentKindRelationship = "relationship"

	ChildKindTurn            = "turn"
	ChildKindSeahorseSummary = "seahorse_summary"
)

// ManifestEntryRef records provenance metadata for one memory entry injected
// into a prompt. Snippet is strictly in-memory and never serialized or persisted.
type ManifestEntryRef struct {
	EntryID     string `json:"entry_id"`
	RowRevision int64  `json:"row_revision"`
	DomainID    string `json:"domain_id"`
	Audience    string `json:"audience"`
	Layer       string `json:"layer"`
	Realm       string `json:"realm"`
	Snippet     string `json:"-"`
}

// MemoryUseManifest captures every memory artifact injected into a single
// prompt or summary context so derived artifacts can be traced on forget/revoke.
type MemoryUseManifest struct {
	DomainID         string             `json:"domain_id,omitempty"`
	Purpose          string             `json:"purpose,omitempty"`
	PolicyRevision   int64              `json:"policy_revision,omitempty"`
	UsedEntries      []ManifestEntryRef `json:"used_entries,omitempty"`
	PersonaID        string             `json:"persona_id,omitempty"`
	PersonaVersion   int                `json:"persona_version,omitempty"`
	RelationshipKeys []string           `json:"relationship_keys,omitempty"`
}

// Clone returns a deep copy of the manifest suitable for concurrent handoff.
func (m *MemoryUseManifest) Clone() MemoryUseManifest {
	if m == nil {
		return MemoryUseManifest{}
	}
	out := *m
	if len(m.UsedEntries) > 0 {
		out.UsedEntries = make([]ManifestEntryRef, len(m.UsedEntries))
		copy(out.UsedEntries, m.UsedEntries)
	}
	if len(m.RelationshipKeys) > 0 {
		out.RelationshipKeys = make([]string, len(m.RelationshipKeys))
		copy(out.RelationshipKeys, m.RelationshipKeys)
	}
	return out
}

// IsEmpty reports whether the manifest records no entries, persona, or
// relationship keys.
func (m *MemoryUseManifest) IsEmpty() bool {
	if m == nil {
		return true
	}
	return len(m.UsedEntries) == 0 &&
		strings.TrimSpace(m.PersonaID) == "" &&
		len(m.RelationshipKeys) == 0
}

// Merge combines another manifest into m, deduplicating entries by EntryID and
// relationship keys by exact key.
func (m *MemoryUseManifest) Merge(other MemoryUseManifest) {
	if m == nil {
		return
	}
	if strings.TrimSpace(m.DomainID) == "" {
		m.DomainID = strings.TrimSpace(other.DomainID)
	}
	if strings.TrimSpace(m.Purpose) == "" {
		m.Purpose = strings.TrimSpace(other.Purpose)
	}
	if other.PolicyRevision > m.PolicyRevision {
		m.PolicyRevision = other.PolicyRevision
	}
	if strings.TrimSpace(m.PersonaID) == "" && strings.TrimSpace(other.PersonaID) != "" {
		m.PersonaID = strings.TrimSpace(other.PersonaID)
		m.PersonaVersion = other.PersonaVersion
	}

	if len(other.UsedEntries) > 0 {
		indexByID := make(map[string]int, len(m.UsedEntries))
		for i, ref := range m.UsedEntries {
			indexByID[ref.EntryID] = i
		}
		for _, ref := range other.UsedEntries {
			id := strings.TrimSpace(ref.EntryID)
			if id == "" {
				continue
			}
			ref.EntryID = id
			if idx, exists := indexByID[id]; exists {
				if m.UsedEntries[idx].Snippet == "" && ref.Snippet != "" {
					m.UsedEntries[idx].Snippet = ref.Snippet
				}
				if ref.RowRevision > m.UsedEntries[idx].RowRevision {
					m.UsedEntries[idx].RowRevision = ref.RowRevision
				}
				continue
			}
			indexByID[id] = len(m.UsedEntries)
			m.UsedEntries = append(m.UsedEntries, ref)
		}
	}

	if len(other.RelationshipKeys) > 0 {
		seen := make(map[string]struct{}, len(m.RelationshipKeys))
		for _, key := range m.RelationshipKeys {
			seen[key] = struct{}{}
		}
		for _, key := range other.RelationshipKeys {
			key = strings.TrimSpace(key)
			if key == "" {
				continue
			}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			m.RelationshipKeys = append(m.RelationshipKeys, key)
		}
	}
}

// isPrivateAudience reports whether an audience restricts visibility beyond
// public/shared ("", "all"). Unknown values fail closed as private.
func isPrivateAudience(audience string) bool {
	a := strings.ToLower(strings.TrimSpace(audience))
	return a != "" && a != "all"
}

// HasPrivateEntries reports whether any referenced entry has a non-public audience.
func (m *MemoryUseManifest) HasPrivateEntries() bool {
	if m == nil {
		return false
	}
	for _, ref := range m.UsedEntries {
		if isPrivateAudience(ref.Audience) {
			return true
		}
	}
	return false
}

// PrivateEntries returns copies of all referenced entries with non-public audiences.
func (m *MemoryUseManifest) PrivateEntries() []ManifestEntryRef {
	if m == nil {
		return nil
	}
	var out []ManifestEntryRef
	for _, ref := range m.UsedEntries {
		if isPrivateAudience(ref.Audience) {
			out = append(out, ref)
		}
	}
	return out
}

func manifestEntryRefFromEntry(e Entry, snippet string) ManifestEntryRef {
	return ManifestEntryRef{
		EntryID:     e.ID,
		RowRevision: e.RowRevision,
		DomainID:    e.DomainID,
		Audience:    e.Audience,
		Layer:       e.Layer,
		Realm:       e.Realm,
		Snippet:     snippet,
	}
}

// RecordUseManifest idempotently persists provenance edges for entries, persona,
// and relationship keys into memory_dependencies with dependency_type='used_in'.
// No memory text or snippet is ever written to the database.
func (s *Store) RecordUseManifest(
	ctx context.Context,
	childKind, childID string,
	m MemoryUseManifest,
) error {
	if err := s.checkReady(); err != nil {
		return err
	}
	childKind = strings.TrimSpace(childKind)
	childID = strings.TrimSpace(childID)
	if childKind == "" || childID == "" {
		return fmt.Errorf("memstore: record use manifest requires child_kind and child_id")
	}
	if m.IsEmpty() {
		return nil
	}

	now := time.Now().UnixMilli()
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("memstore: record use manifest begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx,
		`INSERT OR IGNORE INTO memory_dependencies
			(parent_kind, parent_id, parent_revision, child_kind, child_id, dependency_type, created_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("memstore: record use manifest prepare: %w", err)
	}
	defer stmt.Close()

	seenEntries := make(map[string]struct{}, len(m.UsedEntries))
	for _, ref := range m.UsedEntries {
		entryID := strings.TrimSpace(ref.EntryID)
		if entryID == "" {
			continue
		}
		if _, dup := seenEntries[entryID]; dup {
			continue
		}
		seenEntries[entryID] = struct{}{}
		if _, err := stmt.ExecContext(
			ctx,
			ParentKindEntry,
			entryID,
			ref.RowRevision,
			childKind,
			childID,
			DependencyTypeUsedIn,
			now,
		); err != nil {
			return fmt.Errorf("memstore: record entry dependency %q: %w", entryID, err)
		}
	}

	if personaID := strings.TrimSpace(m.PersonaID); personaID != "" {
		if _, err := stmt.ExecContext(
			ctx,
			ParentKindPersona,
			personaID,
			int64(m.PersonaVersion),
			childKind,
			childID,
			DependencyTypeUsedIn,
			now,
		); err != nil {
			return fmt.Errorf("memstore: record persona dependency %q: %w", personaID, err)
		}
	}

	seenRel := make(map[string]struct{}, len(m.RelationshipKeys))
	for _, key := range m.RelationshipKeys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if _, dup := seenRel[key]; dup {
			continue
		}
		seenRel[key] = struct{}{}
		if _, err := stmt.ExecContext(
			ctx,
			ParentKindRelationship,
			key,
			int64(0),
			childKind,
			childID,
			DependencyTypeUsedIn,
			now,
		); err != nil {
			return fmt.Errorf("memstore: record relationship dependency %q: %w", key, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("memstore: record use manifest commit: %w", err)
	}
	return nil
}

// DependentChildrenForEntry returns distinct child IDs that recorded a
// 'used_in' dependency on entryID. An empty childKind returns all child kinds.
func (s *Store) DependentChildrenForEntry(
	ctx context.Context,
	entryID, childKind string,
) ([]string, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}
	entryID = strings.TrimSpace(entryID)
	childKind = strings.TrimSpace(childKind)
	if entryID == "" {
		return nil, nil
	}

	var (
		query string
		args  []any
	)
	if childKind == "" {
		query = `SELECT DISTINCT child_id FROM memory_dependencies
		         WHERE parent_kind=? AND parent_id=? AND dependency_type=?
		         ORDER BY child_id ASC`
		args = []any{ParentKindEntry, entryID, DependencyTypeUsedIn}
	} else {
		query = `SELECT DISTINCT child_id FROM memory_dependencies
		         WHERE parent_kind=? AND parent_id=? AND child_kind=? AND dependency_type=?
		         ORDER BY child_id ASC`
		args = []any{ParentKindEntry, entryID, childKind, DependencyTypeUsedIn}
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("memstore: query dependent children for %q: %w", entryID, err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var childID string
		if err := rows.Scan(&childID); err != nil {
			return nil, fmt.Errorf("memstore: scan dependent child for %q: %w", entryID, err)
		}
		out = append(out, childID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("memstore: iterate dependent children for %q: %w", entryID, err)
	}
	return out, nil
}
