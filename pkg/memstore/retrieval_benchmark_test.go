package memstore

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestKeywordScore_ChinesePositionScoring(t *testing.T) {
	prefix := strings.Repeat("甲", 10)
	middle := strings.Repeat("乙", 100)
	earlyText := prefix + "目标词" + middle
	// Byte index of "目标词" is 30, rune index is 10 out of 113 (~0.088 < 0.20).
	lateText := strings.Repeat("乙", 100) + "目标词" + strings.Repeat("丙", 10)
	// Rune index is 100 out of 113 (~0.885, not > 0.90).
	veryLateText := strings.Repeat("乙", 108) + "目标词"
	// Rune index is 108 out of 111 (~0.973 > 0.90).

	early := Entry{Text: earlyText, Normalized: Normalize(earlyText)}
	mid := Entry{Text: lateText, Normalized: Normalize(lateText)}
	veryLate := Entry{Text: veryLateText, Normalized: Normalize(veryLateText)}

	sEarly := keywordScore(early, Normalize("目标词"))
	sMid := keywordScore(mid, Normalize("目标词"))
	sVeryLate := keywordScore(veryLate, Normalize("目标词"))

	if !(sEarly > sMid && sMid > sVeryLate) {
		t.Fatalf("expected early (%v) > mid (%v) > veryLate (%v) for Chinese rune position scoring",
			sEarly, sMid, sVeryLate)
	}
}

func TestTitleContains_ChineseBrackets(t *testing.T) {
	if !titleContains("【重要约定】\n正文内容", Normalize("重要")) {
		t.Fatal("expected Chinese title marker match")
	}
	if titleContains("【】\n正文内容", Normalize("正文")) {
		t.Fatal("empty Chinese title marker must not match")
	}
	if titleContains("【】\n正文内容", "") {
		t.Fatal("empty Chinese title marker must not match empty query")
	}
	if titleContains("】倒置【", Normalize("倒置")) {
		t.Fatal("inverted brackets must not match")
	}
}

func TestApplyMMRTopK_MatchesFullMMRPrefix(t *testing.T) {
	in := make([]scoredEntry, 0, 20)
	for i := 0; i < 20; i++ {
		text := fmt.Sprintf("条目%d 主题%d", i, i%3)
		in = append(in, scoredEntry{
			entry:  Entry{ID: fmt.Sprintf("e-%d", i), Normalized: Normalize(text)},
			score:  1.0 - float64(i)*0.03,
			pinned: i == 0,
		})
	}
	full := applyMMR(in, 0.75)
	top := applyMMRTopK(in, 0.75, 8)
	if len(top) != 8 {
		t.Fatalf("top len = %d, want 8", len(top))
	}
	for i := range top {
		if top[i].entry.ID != full[i].entry.ID {
			t.Fatalf("rank %d: got %s, want %s", i, top[i].entry.ID, full[i].entry.ID)
		}
	}
}

func TestApplyRepairGuarded_RowRevisionAuditAndCheckReady(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "memory.db")
	store, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	added, err := store.Add(ctx, AddInput{
		Text:  "旧分类记忆条目",
		Layer: LayerEpisodic,
		Realm: RealmReal,
	})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	before, err := store.Get(ctx, added.Entry.ID)
	if err != nil {
		t.Fatalf("Get before: %v", err)
	}

	filter := RepairFilter{Realm: RealmReal, Layer: LayerEpisodic}
	preview, err := store.PreviewRepair(ctx, filter)
	if err != nil {
		t.Fatalf("PreviewRepair: %v", err)
	}
	if preview.Count != 1 {
		t.Fatalf("preview.Count = %d, want 1", preview.Count)
	}

	guard := &RepairGuard{
		FilterFingerprint: preview.FilterFingerprint,
		ExpectedCount:     preview.Count,
		ExpectedRevision:  preview.Revision,
	}
	n, _, err := store.ApplyRepairGuarded(ctx, filter, RepairTarget{
		Realm: RealmWork,
		Layer: LayerProcedural,
	}, guard)
	if err != nil {
		t.Fatalf("ApplyRepairGuarded: %v", err)
	}
	if n != 1 {
		t.Fatalf("affected = %d, want 1", n)
	}

	after, err := store.Get(ctx, added.Entry.ID)
	if err != nil {
		t.Fatalf("Get after: %v", err)
	}
	if after.RowRevision != before.RowRevision+1 {
		t.Fatalf("row_revision = %d, want %d", after.RowRevision, before.RowRevision+1)
	}
	if after.Realm != RealmWork || after.Layer != LayerProcedural {
		t.Fatalf("realm/layer = %s/%s, want work/procedural", after.Realm, after.Layer)
	}

	var opCount int
	if err := store.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM memory_operations WHERE operation='repair' AND affected_count=1`,
	).Scan(&opCount); err != nil {
		t.Fatalf("query memory_operations: %v", err)
	}
	if opCount != 1 {
		t.Fatalf("repair operation log count = %d, want 1", opCount)
	}

	// Verify checkReady gate blocks SearchEntries/PreviewRepair/ApplyRepairGuarded when migration is required.
	store.pendingMigration.Store(true)
	if _, err := store.SearchEntries(ctx, SearchOptions{Query: "旧分类"}); !errors.Is(err, ErrMigrationRequired) {
		t.Fatalf("SearchEntries err = %v, want ErrMigrationRequired", err)
	}
	if _, err := store.PreviewRepair(ctx, filter); !errors.Is(err, ErrMigrationRequired) {
		t.Fatalf("PreviewRepair err = %v, want ErrMigrationRequired", err)
	}
	if _, _, err := store.ApplyRepairGuarded(
		ctx,
		filter,
		RepairTarget{Realm: RealmReal, Layer: LayerEpisodic},
		nil,
	); !errors.Is(
		err,
		ErrMigrationRequired,
	) {
		t.Fatalf("ApplyRepairGuarded err = %v, want ErrMigrationRequired", err)
	}
	store.pendingMigration.Store(false)
}

func BenchmarkApplyMMR(b *testing.B) {
	const total = 200
	in := make([]scoredEntry, 0, total)
	for i := 0; i < total; i++ {
		vec := make([]float32, 32)
		for d := range vec {
			vec[d] = float32((i+d)%17) / 17.0
		}
		in = append(in, scoredEntry{
			entry:  Entry{ID: fmt.Sprintf("e-%d", i), Normalized: Normalize(fmt.Sprintf("记忆 %d", i))},
			score:  1.0 - float64(i)*0.004,
			pinned: i == 0,
			vector: vec,
		})
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = applyMMRTopK(in, 0.75, 64)
	}
}
