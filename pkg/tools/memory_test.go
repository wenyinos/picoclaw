package tools

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/memstore"
	toolshared "github.com/sipeed/picoclaw/pkg/tools/shared"
)

func TestMemoryToolGroupChatCannotWriteOrReadPrivate(t *testing.T) {
	workspace := t.TempDir()
	store, err := memstore.Open(filepath.Join(workspace, "memory", "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	privateEntry, err := store.Add(context.Background(), memstore.AddInput{
		Text: "生日私密偏好", Layer: memstore.LayerProfile, Audience: "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add(context.Background(), memstore.AddInput{
		Text: "生日公开信息", Layer: memstore.LayerProfile, Audience: "all",
	}); err != nil {
		t.Fatal(err)
	}

	groupCtx := toolshared.WithToolChatKind(
		toolshared.WithToolContext(context.Background(), "pico", "chat1"), "group")
	privateCtx := toolshared.WithToolChatKind(
		toolshared.WithToolContext(context.Background(), "pico", "chat1"), "private")
	tool := NewMemoryTool(workspace, "memory/memory.db", false).WithChannels(nil, false)

	if res := tool.Execute(groupCtx, map[string]any{
		"action": "add", "text": "群聊写入",
	}); !res.IsError {
		t.Fatal("group chat must not write personal memory")
	}
	if res := tool.Execute(groupCtx, map[string]any{
		"action": "update_state", "key": "stage", "value": "群聊阶段",
	}); !res.IsError {
		t.Fatal("group chat must not update relationship state")
	}
	if res := tool.Execute(privateCtx, map[string]any{
		"action": "add", "text": "我的密码是 abc123",
	}); !res.IsError {
		t.Fatal("secret must not be stored through the tool")
	}
	if res := tool.Execute(groupCtx, map[string]any{
		"action": "inspect", "id": privateEntry.Entry.ID,
	}); !res.IsError {
		t.Fatal("group chat must not inspect private memory")
	}
	if res := tool.Execute(groupCtx, map[string]any{
		"action": "confirm", "id": privateEntry.Entry.ID,
	}); !res.IsError {
		t.Fatal("group chat must not confirm private memory")
	}
	if res := tool.Execute(groupCtx, map[string]any{
		"action": "forget", "id": privateEntry.Entry.ID,
	}); !res.IsError {
		t.Fatal("group chat must not preview forget for private memory")
	}

	res := tool.Execute(groupCtx, map[string]any{"action": "search", "query": "生日"})
	if res.IsError {
		t.Fatalf("group search failed: %s", res.ForLLM)
	}
	if strings.Contains(res.ForLLM, "生日私密偏好") {
		t.Fatalf("group search leaked private memory: %s", res.ForLLM)
	}
	if !strings.Contains(res.ForLLM, "生日公开信息") {
		t.Fatalf("group search missing shared memory: %s", res.ForLLM)
	}
}

func TestMemoryToolSearchAcrossLayers(t *testing.T) {
	workspace := t.TempDir()
	store, err := memstore.Open(filepath.Join(workspace, "memory", "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ctx := toolshared.WithToolContext(context.Background(), "pico", "")

	for _, in := range []memstore.AddInput{
		{Text: "我的生日是1989年6月4日", Realm: memstore.RealmReal, Layer: memstore.LayerProfile, Audience: "private"},
		{Text: "蓝色海豚 第七号仓库 搬箱子", Realm: memstore.RealmFictional, Layer: memstore.LayerProcedural, Audience: "all"},
		{Text: "token 的不同含义有哪些", Realm: memstore.RealmWork, Layer: memstore.LayerProcedural, Audience: "all"},
	} {
		if _, err := store.Add(ctx, in); err != nil {
			t.Fatal(err)
		}
	}

	tool := NewMemoryTool(workspace, "memory/memory.db", false).WithChannels(nil, true)

	t.Run("profile and private memory", func(t *testing.T) {
		res := tool.Execute(ctx, map[string]any{"action": "search", "query": "生日"})
		if res.IsError {
			t.Fatalf("search error: %s", res.ForLLM)
		}
		if !strings.Contains(res.ForLLM, "1989年6月4日") || !strings.Contains(res.ForLLM, "[real/profile]") {
			t.Fatalf("profile memory missing: %s", res.ForLLM)
		}
	})

	t.Run("realm filter", func(t *testing.T) {
		res := tool.Execute(ctx, map[string]any{
			"action": "search", "query": "蓝色海豚", "realm": memstore.RealmFictional,
		})
		if res.IsError || !strings.Contains(res.ForLLM, "蓝色海豚") {
			t.Fatalf("fictional memory missing: %s", res.ForLLM)
		}

		res = tool.Execute(ctx, map[string]any{
			"action": "search", "query": "蓝色海豚", "realm": memstore.RealmWork,
		})
		if res.IsError || !strings.Contains(res.ForLLM, "No matching memories") {
			t.Fatalf("wrong realm should return no matches: %s", res.ForLLM)
		}
	})

	t.Run("garbage query", func(t *testing.T) {
		res := tool.Execute(ctx, map[string]any{"action": "search", "query": "zzzqqqxxx不存在的乱码关键词"})
		if res.IsError || !strings.Contains(res.ForLLM, "No matching memories") {
			t.Fatalf("garbage query should return no matches: %s", res.ForLLM)
		}
	})

	t.Run("structured add and owner-only state", func(t *testing.T) {
		res := tool.Execute(ctx, map[string]any{
			"action": "add", "text": "用户希望被称为阿泽",
			"realm": "real", "layer": "profile",
			"subject": "user", "predicate": "nickname", "facet": "称呼", "value": "阿泽",
		})
		if res.IsError {
			t.Fatalf("structured add failed: %s", res.ForLLM)
		}
		res = tool.Execute(ctx, map[string]any{
			"action": "search", "query": "阿泽", "predicate": "nickname", "facet": "称呼",
		})
		if res.IsError || !strings.Contains(res.ForLLM, "阿泽") {
			t.Fatalf("structured search failed: %s", res.ForLLM)
		}

		res = tool.Execute(ctx, map[string]any{
			"action": "update_state", "key": "stage", "value": "测试阶段",
		})
		if !res.IsError {
			t.Fatal("update_state must require owner approval")
		}
		rel, err := store.GetRelationship(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rel {
			if r.Key == "stage" && r.Value == "测试阶段" {
				t.Fatalf("model changed relationship state: %+v", rel)
			}
		}
	})
}

func TestMemoryToolSearchUsesSemanticChannel(t *testing.T) {
	workspace := t.TempDir()
	store, err := memstore.Open(filepath.Join(workspace, "memory", "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ctx := context.Background()
	added, err := store.Add(ctx, memstore.AddInput{
		Text: "去年冬天聊到凌晨三点，用户说怕黑", Layer: memstore.LayerEpisodic, Audience: "private",
	})
	if err != nil || added.Entry == nil {
		t.Fatalf("add: %+v, %v", added, err)
	}
	vector := []float32{0.12, -0.4, 0.9, 0.33}
	if err := store.UpsertEntryEmbeddings(ctx, "test-embed", []memstore.EntryEmbedding{{
		EntryID: added.Entry.ID, Vector: vector, ContentHash: added.Entry.ContentHash,
	}}); err != nil {
		t.Fatalf("upsert embeddings: %v", err)
	}

	tool := NewMemoryTool(workspace, "memory/memory.db", false).
		WithChannels(nil, false).
		WithQueryVector(func(ctx context.Context, query string) ([]float32, string, bool) {
			return vector, "test-embed", true
		})
	privateCtx := toolshared.WithToolChatKind(
		toolshared.WithToolContext(context.Background(), "pico", "chat1"), "private")

	// The query shares no keywords with the entry; only the semantic channel
	// can surface it through the tool path.
	res := tool.Execute(privateCtx, map[string]any{"action": "search", "query": "我害怕黑暗"})
	if res.IsError {
		t.Fatalf("search failed: %s", res.ForLLM)
	}
	if !strings.Contains(res.ForLLM, "怕黑") {
		t.Fatalf("semantic hit missing from tool results: %s", res.ForLLM)
	}
}

func TestMemoryToolSearchDegradesWithoutVector(t *testing.T) {
	workspace := t.TempDir()
	store, err := memstore.Open(filepath.Join(workspace, "memory", "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.Add(context.Background(), memstore.AddInput{
		Text: "用户喜欢乌龙茶", Layer: memstore.LayerProfile, Audience: "private",
	}); err != nil {
		t.Fatal(err)
	}
	privateCtx := toolshared.WithToolChatKind(
		toolshared.WithToolContext(context.Background(), "pico", "chat1"), "private")

	// A resolver that reports unavailable must leave lexical search intact.
	tool := NewMemoryTool(workspace, "memory/memory.db", false).
		WithChannels(nil, false).
		WithQueryVector(func(ctx context.Context, query string) ([]float32, string, bool) {
			return nil, "", false
		})
	res := tool.Execute(privateCtx, map[string]any{"action": "search", "query": "乌龙茶"})
	if res.IsError {
		t.Fatalf("search failed: %s", res.ForLLM)
	}
	if !strings.Contains(res.ForLLM, "乌龙茶") {
		t.Fatalf("lexical fallback missing: %s", res.ForLLM)
	}
}

func TestMemoryToolSearchAcceptsLimit(t *testing.T) {
	workspace := t.TempDir()
	store, err := memstore.Open(filepath.Join(workspace, "memory", "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	for i := 0; i < 5; i++ {
		if _, err := store.Add(context.Background(), memstore.AddInput{
			Text:     fmt.Sprintf("用户偏好测试条目%d", i),
			Layer:    memstore.LayerProfile,
			Audience: "private",
		}); err != nil {
			t.Fatalf("add %d: %v", i, err)
		}
	}

	tool := NewMemoryTool(workspace, "memory/memory.db", false)
	args := map[string]any{"action": "search", "query": "测试条目", "limit": float64(2)}
	// The registry validates args against Parameters(); limit must be accepted.
	if err := validateToolArgs(tool.Parameters(), args); err != nil {
		t.Fatalf("validateToolArgs: %v", err)
	}
	privateCtx := toolshared.WithToolChatKind(
		toolshared.WithToolContext(context.Background(), "pico", "chat1"), "private")
	res := tool.Execute(privateCtx, args)
	if res.IsError {
		t.Fatalf("search failed: %s", res.ForLLM)
	}
	lines := strings.Count(res.ForLLM, "- [")
	if lines == 0 {
		t.Fatalf("no results: %s", res.ForLLM)
	}
	if lines > 2 {
		t.Fatalf("limit not applied: %d result lines", lines)
	}

	// Out-of-range values are clamped instead of failing the call.
	args["limit"] = float64(999)
	if err := validateToolArgs(tool.Parameters(), args); err != nil {
		t.Fatalf("validateToolArgs(limit=999): %v", err)
	}
	if res := tool.Execute(privateCtx, args); res.IsError {
		t.Fatalf("search with large limit failed: %s", res.ForLLM)
	}
}

func TestMemoryToolBackupActions(t *testing.T) {
	t.Setenv("PICOCLAW_HOME", t.TempDir())
	workspace := t.TempDir()
	tool := NewMemoryTool(workspace, "memory/memory.db", false)
	privateCtx := toolshared.WithToolChatKind(
		toolshared.WithToolContext(context.Background(), "pico", "chat1"), "private")
	groupCtx := toolshared.WithToolChatKind(
		toolshared.WithToolContext(context.Background(), "pico", "chat1"), "group")

	if res := tool.Execute(groupCtx, map[string]any{"action": "backup"}); !res.IsError {
		t.Fatal("group chat must not create a memory backup")
	}
	res := tool.Execute(privateCtx, map[string]any{"action": "backup"})
	if res.IsError {
		t.Fatalf("backup failed: %s", res.ForLLM)
	}
	if !strings.Contains(res.ForLLM, "memory-backup-") {
		t.Fatalf("backup response missing file name: %s", res.ForLLM)
	}
	res = tool.Execute(privateCtx, map[string]any{"action": "list_backups"})
	if res.IsError {
		t.Fatalf("list_backups failed: %s", res.ForLLM)
	}
	if !strings.Contains(res.ForLLM, "memory-backup-") {
		t.Fatalf("list_backups missing archive: %s", res.ForLLM)
	}
	name := ""
	for _, field := range strings.Fields(res.ForLLM) {
		if strings.HasPrefix(field, "memory-backup-") {
			name = field
			break
		}
	}
	if name == "" {
		t.Fatalf("list_backups returned no archive: %s", res.ForLLM)
	}
	res = tool.Execute(privateCtx, map[string]any{
		"action": "restore_backup", "name": name,
	})
	if !res.IsError || !strings.Contains(res.ForLLM, "dashboard") {
		t.Fatalf("model restore must require owner confirmation: %s", res.ForLLM)
	}
}

func TestMemoryToolTemporalArgs(t *testing.T) {
	workspace := t.TempDir()
	tool := NewMemoryTool(workspace, "memory/memory.db", false)
	privateCtx := toolshared.WithToolChatKind(
		toolshared.WithToolContext(context.Background(), "pico", "chat1"), "private")

	addArgs := map[string]any{
		"action":               "add",
		"text":                 "下个月去上海出差",
		"layer":                memstore.LayerEpisodic,
		"event_at":             "2026-12-10",
		"event_timezone":       "Asia/Shanghai",
		"event_time_precision": memstore.PrecisionPlanned,
	}
	if err := validateToolArgs(tool.Parameters(), addArgs); err != nil {
		t.Fatalf("validateToolArgs(add): %v", err)
	}
	res := tool.Execute(privateCtx, addArgs)
	if res.IsError {
		t.Fatalf("add with event_at failed: %s", res.ForLLM)
	}

	store, err := memstore.OpenForWorkspace(workspace, memstore.Config{Enabled: true, DBPath: "memory/memory.db"})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	entries, err := store.SearchEntries(context.Background(), memstore.SearchOptions{
		Query: "上海出差", DomainID: memstore.DomainLegacyUnassigned, Channel: "pico", Limit: 5,
	})
	if err != nil || len(entries) != 1 {
		t.Fatalf("search entries = %d, err = %v", len(entries), err)
	}
	e := entries[0]
	shLoc, _ := time.LoadLocation("Asia/Shanghai")
	wantMs := time.Date(2026, 12, 10, 0, 0, 0, 0, shLoc).UnixMilli()
	if e.EventAt == nil || *e.EventAt != wantMs {
		t.Fatalf("event_at = %+v, want %d", e.EventAt, wantMs)
	}
	if e.EventTimezone != "Asia/Shanghai" || e.EventTimePrecision != memstore.PrecisionPlanned {
		t.Fatalf("tz/precision = %q/%q", e.EventTimezone, e.EventTimePrecision)
	}

	badArgs := map[string]any{
		"action":   "add",
		"text":     "非法时间测试",
		"layer":    memstore.LayerEpisodic,
		"event_at": "not-an-iso-date",
	}
	if badRes := tool.Execute(privateCtx, badArgs); !badRes.IsError {
		t.Fatalf("expected error for invalid event_at, got %s", badRes.ForLLM)
	}
}

func TestMemoryToolCommitmentsProposeAndList(t *testing.T) {
	workspace := t.TempDir()
	store, err := memstore.Open(filepath.Join(workspace, "memory", "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	tool := NewMemoryTool(workspace, "memory/memory.db", false)
	privateCtx := toolshared.WithToolDomainContext(
		toolshared.WithToolChatKind(
			toolshared.WithToolContext(context.Background(), "pico", "chat-a"), "private"),
		"dom-a",
	)
	otherDomainCtx := toolshared.WithToolDomainContext(
		toolshared.WithToolChatKind(
			toolshared.WithToolContext(context.Background(), "pico", "chat-b"), "private"),
		"dom-b",
	)
	incognitoCtx := toolshared.WithToolIncognito(privateCtx, true)

	if res := tool.Execute(incognitoCtx, map[string]any{
		"action": "propose_commitment",
		"text":   "下周提醒我复查",
	}); !res.IsError {
		t.Fatalf("incognito session must block propose_commitment, got %s", res.ForLLM)
	}

	proposeArgs := map[string]any{
		"action":       "propose_commitment",
		"text":         "下周提醒我复查",
		"due_at":       "2026-12-30",
		"due_timezone": "Asia/Shanghai",
	}
	if err := validateToolArgs(tool.Parameters(), proposeArgs); err != nil {
		t.Fatalf("validateToolArgs(propose_commitment): %v", err)
	}
	res := tool.Execute(privateCtx, proposeArgs)
	if res.IsError || !strings.Contains(res.ForLLM, "status: proposed") {
		t.Fatalf("propose_commitment = (%v, %s)", res.IsError, res.ForLLM)
	}

	listRes := tool.Execute(privateCtx, map[string]any{"action": "list_commitments"})
	if listRes.IsError || !strings.Contains(listRes.ForLLM, "[proposed] 下周提醒我复查") {
		t.Fatalf("list_commitments(dom-a) = (%v, %s)", listRes.IsError, listRes.ForLLM)
	}
	otherRes := tool.Execute(otherDomainCtx, map[string]any{"action": "list_commitments"})
	if otherRes.IsError || strings.Contains(otherRes.ForLLM, "下周提醒我复查") {
		t.Fatalf("list_commitments(dom-b) leaked dom-a commitment: %s", otherRes.ForLLM)
	}

	// Verify model cannot propose secrets.
	if secRes := tool.Execute(privateCtx, map[string]any{
		"action": "propose_commitment",
		"text":   "记住我的密码是 abc123",
	}); !secRes.IsError {
		t.Fatalf("secret commitment must be rejected, got %s", secRes.ForLLM)
	}
}
