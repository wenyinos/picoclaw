package agent

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/memstore"
	toolshared "github.com/sipeed/picoclaw/pkg/tools/shared"
)

func openAgentTestMemstore(t *testing.T) *memstore.Store {
	t.Helper()
	store, err := memstore.Open(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatalf("memstore.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestTurnState_MemoryManifestDeepCopy(t *testing.T) {
	ts := &turnState{}
	if got := ts.MemoryManifest(); got != nil {
		t.Fatalf("expected nil manifest initially, got %+v", got)
	}

	in := memstore.MemoryUseManifest{
		DomainID:         "personal",
		UsedEntries:      []memstore.ManifestEntryRef{{EntryID: "e1", Audience: "private"}},
		RelationshipKeys: []string{"nickname"},
	}
	ts.SetMemoryManifest(in)
	in.UsedEntries[0].EntryID = "mutated"
	in.RelationshipKeys[0] = "mutated"

	got := ts.MemoryManifest()
	if got == nil {
		t.Fatal("expected stored manifest")
	}
	if got.UsedEntries[0].EntryID != "e1" || got.RelationshipKeys[0] != "nickname" {
		t.Fatalf("expected deep-copied manifest, got %+v", got)
	}

	got.UsedEntries[0].EntryID = "mutated-again"
	again := ts.MemoryManifest()
	if again.UsedEntries[0].EntryID != "e1" {
		t.Fatalf("expected caller mutation not to affect stored manifest, got %+v", again)
	}
}

func TestContextBuilder_BuildMessagesFromPromptWithManifest(t *testing.T) {
	store := openAgentTestMemstore(t)
	ctx := context.Background()

	profileRes, err := store.Add(ctx, memstore.AddInput{
		Text:     "用户偏爱浅色主题",
		Layer:    memstore.LayerProfile,
		Audience: "private",
		DomainID: memstore.DomainLegacyUnassigned,
	})
	if err != nil || profileRes.Entry == nil {
		t.Fatalf("Add profile: %+v, %v", profileRes, err)
	}
	eventRes, err := store.Add(ctx, memstore.AddInput{
		Text:     "昨天讨论了海边旅行计划",
		Layer:    memstore.LayerEpisodic,
		Audience: "private",
		DomainID: memstore.DomainLegacyUnassigned,
	})
	if err != nil || eventRes.Entry == nil {
		t.Fatalf("Add episodic: %+v, %v", eventRes, err)
	}

	cb := NewContextBuilder(t.TempDir()).WithLongTermMemory(store, config.MemoryConfig{
		Enabled:      true,
		BudgetTokens: 1200,
	})

	_, _, manifest := cb.BuildMessagesFromPromptWithManifest(PromptBuildRequest{
		Ctx:            ctx,
		CurrentMessage: "海边旅行计划",
		Channel:        "cli",
		ChatKind:       memstore.ChatKindPrivate,
		DomainID:       memstore.DomainLegacyUnassigned,
	})

	seen := map[string]bool{}
	for _, ref := range manifest.UsedEntries {
		seen[ref.EntryID] = true
	}
	if !seen[profileRes.Entry.ID] {
		t.Fatalf("expected profile entry %s in manifest, got %+v", profileRes.Entry.ID, manifest.UsedEntries)
	}
	if !seen[eventRes.Entry.ID] {
		t.Fatalf("expected episodic entry %s in manifest, got %+v", eventRes.Entry.ID, manifest.UsedEntries)
	}

	// Incognito turns must skip injection and produce an empty manifest.
	incognitoCtx := toolshared.WithToolIncognito(ctx, true)
	_, _, incManifest := cb.BuildMessagesFromPromptWithManifest(PromptBuildRequest{
		Ctx:            incognitoCtx,
		CurrentMessage: "海边旅行计划",
		Channel:        "cli",
		ChatKind:       memstore.ChatKindPrivate,
		DomainID:       memstore.DomainLegacyUnassigned,
	})
	if !incManifest.IsEmpty() {
		t.Fatalf("expected empty manifest in incognito mode, got %+v", incManifest)
	}
}

func TestRecordTurnMemoryManifest(t *testing.T) {
	store := openAgentTestMemstore(t)
	ctx := context.Background()

	added, err := store.Add(ctx, memstore.AddInput{
		Text:     "记录用记忆条目",
		Layer:    memstore.LayerProfile,
		Audience: "private",
		DomainID: memstore.DomainLegacyUnassigned,
	})
	if err != nil || added.Entry == nil {
		t.Fatalf("Add: %+v, %v", added, err)
	}

	cb := NewContextBuilder(t.TempDir()).WithLongTermMemory(store, config.MemoryConfig{Enabled: true})
	ts := &turnState{
		agent:      &AgentInstance{ContextBuilder: cb},
		sessionKey: "sess-manifest",
		turnID:     "turn-1",
	}
	ts.SetMemoryManifest(memstore.MemoryUseManifest{
		DomainID: memstore.DomainLegacyUnassigned,
		UsedEntries: []memstore.ManifestEntryRef{{
			EntryID:     added.Entry.ID,
			RowRevision: added.Entry.RowRevision,
			DomainID:    added.Entry.DomainID,
			Audience:    added.Entry.Audience,
			Layer:       added.Entry.Layer,
			Realm:       added.Entry.Realm,
		}},
	})

	// NoHistory must skip persistence.
	ts.opts.NoHistory = true
	recordTurnMemoryManifest(ctx, ts)
	if children, err := store.DependentChildrenForEntry(ctx, added.Entry.ID, memstore.ChildKindTurn); err != nil {
		t.Fatalf("DependentChildrenForEntry: %v", err)
	} else if len(children) != 0 {
		t.Fatalf("expected NoHistory turn not recorded, got %v", children)
	}

	// Incognito must skip persistence.
	ts.opts.NoHistory = false
	recordTurnMemoryManifest(toolshared.WithToolIncognito(ctx, true), ts)
	if children, err := store.DependentChildrenForEntry(ctx, added.Entry.ID, memstore.ChildKindTurn); err != nil {
		t.Fatalf("DependentChildrenForEntry: %v", err)
	} else if len(children) != 0 {
		t.Fatalf("expected incognito turn not recorded, got %v", children)
	}

	// Normal turn persists turn dependency.
	recordTurnMemoryManifest(ctx, ts)
	children, err := store.DependentChildrenForEntry(ctx, added.Entry.ID, memstore.ChildKindTurn)
	if err != nil {
		t.Fatalf("DependentChildrenForEntry: %v", err)
	}
	if len(children) != 1 || children[0] != "sess-manifest:turn-1" {
		t.Fatalf("expected recorded turn child, got %v", children)
	}
}

func TestSeahorseMemoryManifestContext(t *testing.T) {
	if _, ok := seahorseMemoryManifestFromContext(context.Background()); ok {
		t.Fatal("expected no manifest in plain context")
	}
	emptyCtx := withSeahorseMemoryManifest(context.Background(), memstore.MemoryUseManifest{})
	if _, ok := seahorseMemoryManifestFromContext(emptyCtx); ok {
		t.Fatal("expected empty manifest ignored")
	}

	orig := memstore.MemoryUseManifest{
		UsedEntries: []memstore.ManifestEntryRef{{EntryID: "e-sum", Audience: "private"}},
	}
	ctx := withSeahorseMemoryManifest(context.Background(), orig)
	orig.UsedEntries[0].EntryID = "mutated"

	got, ok := seahorseMemoryManifestFromContext(ctx)
	if !ok || len(got.UsedEntries) != 1 || got.UsedEntries[0].EntryID != "e-sum" {
		t.Fatalf("unexpected manifest from context: ok=%v, %+v", ok, got)
	}
}
