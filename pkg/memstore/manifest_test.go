package memstore

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestMemoryUseManifest_MergeAndPrivacy(t *testing.T) {
	var empty MemoryUseManifest
	if !empty.IsEmpty() {
		t.Fatal("expected empty manifest")
	}

	m := MemoryUseManifest{
		DomainID:       "personal",
		Purpose:        "fixed_context",
		PolicyRevision: 2,
		UsedEntries: []ManifestEntryRef{
			{
				EntryID:     "e1",
				RowRevision: 1,
				DomainID:    "personal",
				Audience:    "private",
				Layer:       LayerProfile,
				Realm:       RealmReal,
				Snippet:     "secret profile snippet",
			},
			{
				EntryID:     "e2",
				RowRevision: 1,
				DomainID:    "personal",
				Audience:    "all",
				Layer:       LayerBoundary,
				Realm:       RealmReal,
				Snippet:     "public boundary",
			},
		},
		PersonaID:        "p1",
		PersonaVersion:   3,
		RelationshipKeys: []string{"nickname"},
	}

	other := MemoryUseManifest{
		DomainID:       "ignored",
		Purpose:        "retrieval_context",
		PolicyRevision: 5,
		UsedEntries: []ManifestEntryRef{
			{
				EntryID:     "e1",
				RowRevision: 2,
				DomainID:    "personal",
				Audience:    "private",
				Layer:       LayerProfile,
				Realm:       RealmReal,
				Snippet:     "newer snippet",
			},
			{
				EntryID:     "e3",
				RowRevision: 4,
				DomainID:    "personal",
				Audience:    "channel:telegram",
				Layer:       LayerEpisodic,
				Realm:       RealmReal,
				Snippet:     "channel only",
			},
		},
		PersonaID:        "p2",
		PersonaVersion:   9,
		RelationshipKeys: []string{"nickname", "birthday"},
	}

	m.Merge(other)
	if m.IsEmpty() {
		t.Fatal("expected non-empty merged manifest")
	}
	if m.DomainID != "personal" || m.Purpose != "fixed_context" || m.PolicyRevision != 5 {
		t.Fatalf("unexpected header after merge: %+v", m)
	}
	if m.PersonaID != "p1" || m.PersonaVersion != 3 {
		t.Fatalf("expected original persona preserved, got %q v%d", m.PersonaID, m.PersonaVersion)
	}
	if len(m.UsedEntries) != 3 {
		t.Fatalf("expected 3 deduplicated entries, got %d", len(m.UsedEntries))
	}
	if m.UsedEntries[0].RowRevision != 2 {
		t.Fatalf("expected higher row revision preserved for e1, got %d", m.UsedEntries[0].RowRevision)
	}
	if len(m.RelationshipKeys) != 2 {
		t.Fatalf("expected 2 deduplicated relationship keys, got %v", m.RelationshipKeys)
	}
	if !m.HasPrivateEntries() {
		t.Fatal("expected private entries detected")
	}
	priv := m.PrivateEntries()
	if len(priv) != 2 || priv[0].EntryID != "e1" || priv[1].EntryID != "e3" {
		t.Fatalf("unexpected private entries: %+v", priv)
	}

	encoded, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if strings.Contains(string(encoded), "secret profile snippet") ||
		strings.Contains(string(encoded), "public boundary") {
		t.Fatalf("json output leaked snippet: %s", string(encoded))
	}
}

func TestStore_RecordUseManifestAndForget(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	added, err := s.Add(ctx, AddInput{
		Text:     "用户周末喜欢在公园散步",
		Layer:    LayerProfile,
		Audience: "private",
		DomainID: DomainLegacyUnassigned,
	})
	if err != nil || added.Entry == nil {
		t.Fatalf("Add: %+v, %v", added, err)
	}
	entryID := added.Entry.ID

	manifest := MemoryUseManifest{
		DomainID: DomainLegacyUnassigned,
		UsedEntries: []ManifestEntryRef{
			{
				EntryID:     entryID,
				RowRevision: added.Entry.RowRevision,
				DomainID:    added.Entry.DomainID,
				Audience:    added.Entry.Audience,
				Layer:       added.Entry.Layer,
				Realm:       added.Entry.Realm,
				Snippet:     added.Entry.Text,
			},
			{
				EntryID:     entryID,
				RowRevision: added.Entry.RowRevision,
				DomainID:    added.Entry.DomainID,
				Audience:    added.Entry.Audience,
				Layer:       added.Entry.Layer,
				Realm:       added.Entry.Realm,
				Snippet:     added.Entry.Text,
			},
		},
		PersonaID:        "persona-alpha",
		PersonaVersion:   2,
		RelationshipKeys: []string{"nickname", "nickname"},
	}

	// Recording twice must stay idempotent.
	if err := s.RecordUseManifest(ctx, ChildKindTurn, "sess-1:turn-1", manifest); err != nil {
		t.Fatalf("RecordUseManifest turn first: %v", err)
	}
	if err := s.RecordUseManifest(ctx, ChildKindTurn, "sess-1:turn-1", manifest); err != nil {
		t.Fatalf("RecordUseManifest turn second: %v", err)
	}
	if err := s.RecordUseManifest(ctx, ChildKindSeahorseSummary, "sess-1:summarize", manifest); err != nil {
		t.Fatalf("RecordUseManifest summary: %v", err)
	}

	var totalDeps int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM memory_dependencies WHERE dependency_type=?`,
		DependencyTypeUsedIn).Scan(&totalDeps); err != nil {
		t.Fatalf("count memory_dependencies: %v", err)
	}
	// 2 children x (1 entry + 1 persona + 1 relationship) = 6 rows.
	if totalDeps != 6 {
		t.Fatalf("expected 6 idempotent used_in rows, got %d", totalDeps)
	}

	turns, err := s.DependentChildrenForEntry(ctx, entryID, ChildKindTurn)
	if err != nil {
		t.Fatalf("DependentChildrenForEntry turn: %v", err)
	}
	if len(turns) != 1 || turns[0] != "sess-1:turn-1" {
		t.Fatalf("unexpected turns: %v", turns)
	}
	allChildren, err := s.DependentChildrenForEntry(ctx, entryID, "")
	if err != nil {
		t.Fatalf("DependentChildrenForEntry all: %v", err)
	}
	if len(allChildren) != 2 {
		t.Fatalf("expected 2 dependent children, got %v", allChildren)
	}

	if _, err := s.Forget(ctx, entryID, false); err != nil {
		t.Fatalf("Forget: %v", err)
	}

	ops, err := s.ListOperations(ctx, 10)
	if err != nil {
		t.Fatalf("ListOperations: %v", err)
	}
	foundForget := false
	for _, op := range ops {
		if op.Operation == "forget" && op.TargetEntryID == entryID {
			foundForget = true
			if !strings.Contains(op.Reason, "used_in_deps=2") {
				t.Fatalf("expected forget reason to include used_in_deps=2, got %q", op.Reason)
			}
			if op.AffectedCount < 3 {
				t.Fatalf("expected affected_count to include used_in deps, got %d", op.AffectedCount)
			}
		}
	}
	if !foundForget {
		t.Fatalf("forget operation log not found for %s", entryID)
	}

	afterChildren, err := s.DependentChildrenForEntry(ctx, entryID, "")
	if err != nil {
		t.Fatalf("DependentChildrenForEntry after forget: %v", err)
	}
	if len(afterChildren) != 0 {
		t.Fatalf("expected entry dependencies cleaned on forget, got %v", afterChildren)
	}
}

func TestStore_BuildContextWithManifest(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	if _, err := s.UpsertPersona(ctx, "p-main", "主设定", "温柔简洁的助手", true); err != nil {
		t.Fatalf("UpsertPersona: %v", err)
	}
	if err := s.SetRelationship(ctx, "nickname", "阿明", 0.9); err != nil {
		t.Fatalf("SetRelationship: %v", err)
	}
	profileRes, err := s.Add(ctx, AddInput{
		Text:     "喜欢早起喝黑咖啡",
		Layer:    LayerProfile,
		Audience: "private",
		DomainID: DomainLegacyUnassigned,
	})
	if err != nil || profileRes.Entry == nil {
		t.Fatalf("Add profile: %+v, %v", profileRes, err)
	}
	boundaryRes, err := s.Add(ctx, AddInput{
		Text:     "不要在群聊里提隐私日程",
		Layer:    LayerBoundary,
		Audience: "all",
		DomainID: DomainLegacyUnassigned,
	})
	if err != nil || boundaryRes.Entry == nil {
		t.Fatalf("Add boundary: %+v, %v", boundaryRes, err)
	}
	episodicRes, err := s.Add(ctx, AddInput{
		Text:     "上周六和朋友去爬香山看日出",
		Layer:    LayerEpisodic,
		Audience: "private",
		DomainID: DomainLegacyUnassigned,
	})
	if err != nil || episodicRes.Entry == nil {
		t.Fatalf("Add episodic: %+v, %v", episodicRes, err)
	}

	fixed, _, fixedManifest := s.BuildFixedContextForDomainWithManifest(
		ctx, 800, false, "cli", ChatKindPrivate, nil, DomainLegacyUnassigned,
	)
	fixedCompat, _ := s.BuildFixedContextForDomain(
		ctx, 800, false, "cli", ChatKindPrivate, nil, DomainLegacyUnassigned,
	)
	if fixed != fixedCompat {
		t.Fatalf("compat fixed context mismatch:\nwith=%q\norig=%q", fixed, fixedCompat)
	}
	if fixedManifest.PersonaID != "p-main" {
		t.Fatalf("expected persona p-main in manifest, got %q", fixedManifest.PersonaID)
	}
	if len(fixedManifest.RelationshipKeys) != 1 || fixedManifest.RelationshipKeys[0] != "nickname" {
		t.Fatalf("unexpected relationship keys: %v", fixedManifest.RelationshipKeys)
	}
	if !manifestHasEntry(fixedManifest, profileRes.Entry.ID) {
		t.Fatalf("expected profile entry %s in fixed manifest: %+v", profileRes.Entry.ID, fixedManifest.UsedEntries)
	}
	if !manifestHasEntry(fixedManifest, boundaryRes.Entry.ID) {
		t.Fatalf("expected boundary entry %s in fixed manifest: %+v", boundaryRes.Entry.ID, fixedManifest.UsedEntries)
	}

	retrieved, retrievalManifest := s.BuildRetrievalContextForWithEmbeddingManifest(
		ctx, "香山日出", "cli", ChatKindPrivate, 400, false, nil, nil, "", DomainLegacyUnassigned, 0, 0,
	)
	retrievedCompat := s.BuildRetrievalContextForWithEmbedding(
		ctx, "香山日出", "cli", ChatKindPrivate, 400, false, nil, nil, "", DomainLegacyUnassigned, 0, 0,
	)
	if retrieved != retrievedCompat {
		t.Fatalf("compat retrieval context mismatch:\nwith=%q\norig=%q", retrieved, retrievedCompat)
	}
	if !manifestHasEntry(retrievalManifest, episodicRes.Entry.ID) {
		t.Fatalf("expected episodic entry %s in retrieval manifest: %+v",
			episodicRes.Entry.ID, retrievalManifest.UsedEntries)
	}
}

func manifestHasEntry(m MemoryUseManifest, entryID string) bool {
	for _, ref := range m.UsedEntries {
		if ref.EntryID == entryID {
			return true
		}
	}
	return false
}
