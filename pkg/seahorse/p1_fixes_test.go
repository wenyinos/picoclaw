package seahorse

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/sipeed/picoclaw/pkg/memstore"
)

func TestSchemaIndexAndUpdateOfContentTriggers(t *testing.T) {
	engine := newTestEngine(t)
	defer engine.Close()

	var idxName string
	if err := engine.store.db.QueryRow(
		`SELECT name FROM sqlite_master WHERE type='index' AND name='idx_message_parts_message'`,
	).Scan(&idxName); err != nil {
		t.Fatalf("expected index idx_message_parts_message: %v", err)
	}

	for _, name := range []string{"summaries_au", "messages_au"} {
		var sqlText string
		if err := engine.store.db.QueryRow(
			`SELECT sql FROM sqlite_master WHERE type='trigger' AND name=?`, name,
		).Scan(&sqlText); err != nil {
			t.Fatalf("expected trigger %s: %v", name, err)
		}
		if !strings.Contains(strings.ToUpper(sqlText), "AFTER UPDATE OF CONTENT") {
			t.Fatalf("trigger %s should fire AFTER UPDATE OF content, got: %s", name, sqlText)
		}
	}
}

func TestSeahorseMaxOpenConnsOneConcurrentStress(t *testing.T) {
	engine, err := NewEngine(Config{DBPath: filepath.Join(t.TempDir(), "seahorse.db")}, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	defer engine.Close()

	if got := engine.store.db.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("expected MaxOpenConnections=1, got %d", got)
	}

	ctx := context.Background()
	const workers = 6
	var wg sync.WaitGroup
	errs := make(chan error, workers*20)

	for w := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			sessionKey := fmt.Sprintf("agent:stress:%d", id)
			for i := range 8 {
				msg := Message{
					Role:       "user",
					Content:    fmt.Sprintf("stress message %d-%d 你好世界", id, i),
					TokenCount: 10,
					Parts: []MessagePart{
						{Type: "text", Text: fmt.Sprintf("part %d-%d", id, i)},
					},
				}
				if _, err := engine.Ingest(ctx, sessionKey, []Message{msg}); err != nil {
					errs <- fmt.Errorf("ingest %d-%d: %w", id, i, err)
					return
				}
				if _, err := engine.store.GetAllSessionStatuses(ctx); err != nil {
					errs <- fmt.Errorf("statuses %d-%d: %w", id, i, err)
					return
				}
				if _, err := engine.Assemble(ctx, sessionKey, AssembleInput{Budget: 500}); err != nil {
					errs <- fmt.Errorf("assemble %d-%d: %w", id, i, err)
					return
				}
				conv, err := engine.store.GetConversationBySessionKey(ctx, sessionKey)
				if err != nil || conv == nil {
					errs <- fmt.Errorf("get conv %d-%d: %v", id, i, err)
					return
				}
				if _, err := engine.store.GetMessages(ctx, conv.ConversationID, 50, 0); err != nil {
					errs <- fmt.Errorf("get msgs %d-%d: %w", id, i, err)
					return
				}
			}
			// Exercise Bootstrap under the same session mutex without deadlocking.
			if err := engine.Bootstrap(ctx, sessionKey, []Message{
				{Role: "user", Content: fmt.Sprintf("bootstrap replaced %d", id), TokenCount: 5},
			}); err != nil {
				errs <- fmt.Errorf("bootstrap %d: %w", id, err)
				return
			}
		}(w)
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestSeahorseSearchSummariesReturnsDepth(t *testing.T) {
	engine := newTestEngine(t)
	defer engine.Close()
	ctx := context.Background()

	conv, err := engine.store.GetOrCreateConversation(ctx, "agent:depth-test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.store.CreateSummary(ctx, CreateSummaryInput{
		ConversationID: conv.ConversationID,
		Kind:           SummaryKindCondensed,
		Depth:          3,
		Content:        "unique-depth-keyword condensed summary",
		TokenCount:     12,
	}); err != nil {
		t.Fatal(err)
	}

	for _, mode := range []string{"full_text", "like"} {
		results, err := engine.store.SearchSummaries(ctx, SearchInput{
			Pattern:        "unique-depth-keyword",
			Mode:           mode,
			ConversationID: conv.ConversationID,
		})
		if err != nil {
			t.Fatalf("mode %s search error: %v", mode, err)
		}
		if len(results) != 1 {
			t.Fatalf("mode %s expected 1 result, got %d", mode, len(results))
		}
		if results[0].Depth != 3 {
			t.Fatalf("mode %s expected depth=3, got %d", mode, results[0].Depth)
		}
	}
}

func TestSeahorseSearchTimeFilterUTC(t *testing.T) {
	engine := newTestEngine(t)
	defer engine.Close()
	ctx := context.Background()

	conv, err := engine.store.GetOrCreateConversation(ctx, "agent:utc-test")
	if err != nil {
		t.Fatal(err)
	}

	targetUTC := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	if _, err := engine.store.AddMessageWithReasoning(
		ctx, conv.ConversationID, "user", "utc-filter-message", "", "", 5, targetUTC,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.store.db.ExecContext(ctx,
		`INSERT INTO summaries(summary_id, conversation_id, kind, depth, content, token_count, created_at)
		 VALUES('sum_utc_1', ?, 'leaf', 1, 'utc-filter-summary', 5, ?)`,
		conv.ConversationID, targetUTC.Format(sqliteTimeLayout),
	); err != nil {
		t.Fatal(err)
	}

	// Represent the exact UTC window in UTC+8.
	cst := time.FixedZone("UTC+8", 8*3600)
	since := targetUTC.Add(-1 * time.Minute).In(cst)
	before := targetUTC.Add(1 * time.Minute).In(cst)

	for _, mode := range []string{"full_text", "like"} {
		msgRes, err := engine.store.SearchMessages(ctx, SearchInput{
			Pattern:        "utc-filter-message",
			Mode:           mode,
			ConversationID: conv.ConversationID,
			Since:          &since,
			Before:         &before,
		})
		if err != nil {
			t.Fatalf("messages mode %s error: %v", mode, err)
		}
		if len(msgRes) != 1 {
			t.Fatalf("messages mode %s expected 1 hit, got %d", mode, len(msgRes))
		}

		sumRes, err := engine.store.SearchSummaries(ctx, SearchInput{
			Pattern:        "utc-filter-summary",
			Mode:           mode,
			ConversationID: conv.ConversationID,
			Since:          &since,
			Before:         &before,
		})
		if err != nil {
			t.Fatalf("summaries mode %s error: %v", mode, err)
		}
		if len(sumRes) != 1 {
			t.Fatalf("summaries mode %s expected 1 hit, got %d", mode, len(sumRes))
		}
	}
}

func TestSeahorseLocatorCleanerIgnoresNonToolUsePart(t *testing.T) {
	engine := newTestEngine(t)
	defer engine.Close()
	ctx := context.Background()
	sessionKey := "agent:cleaner-parts"

	secret := `{"token":"top-secret-arg"}`
	if _, err := engine.Ingest(ctx, sessionKey, []Message{
		{
			Role:       "assistant",
			TokenCount: 5,
			Parts: []MessagePart{
				{Type: "text", Text: secret},
			},
		},
		{
			Role:       "assistant",
			TokenCount: 5,
			Parts: []MessagePart{
				{Type: "tool_use", Name: "run", Arguments: secret, ToolCallID: "call-1"},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	cleaner := NewLocatorCleaner(engine, seahorseTestDigest)
	outcome, err := cleaner.CleanLocators(ctx, []memstore.SourceLocator{{
		SessionKey:   sessionKey,
		RootType:     "seahorse.tool_use_args",
		EvidenceHMAC: seahorseTestDigest(secret),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Removed != 1 {
		t.Fatalf("expected only tool_use message removed (1), got %+v", outcome)
	}

	conv, err := engine.store.GetConversationBySessionKey(ctx, sessionKey)
	if err != nil || conv == nil {
		t.Fatalf("get conv: %+v %v", conv, err)
	}
	remaining, err := engine.store.GetMessages(ctx, conv.ConversationID, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 1 || len(remaining[0].Parts) != 1 || remaining[0].Parts[0].Type != "text" {
		t.Fatalf("expected text-part message to survive, got %+v", remaining)
	}
}

func TestSeahorseLocatorCleanerDeleteFailedNoDuplicateReceipt(t *testing.T) {
	engine := newTestEngine(t)
	defer engine.Close()
	ctx := context.Background()
	sessionKey := "agent:cleaner-del-fail"

	target := "matched-for-delete-failure"
	if _, err := engine.Ingest(ctx, sessionKey, []Message{
		{Role: "user", Content: target, TokenCount: 5},
	}); err != nil {
		t.Fatal(err)
	}

	// Inject a SQLite trigger that aborts message deletion so CleanLocators hits
	// the delete_failed branch cleanly while reads succeed.
	if _, err := engine.store.db.ExecContext(ctx,
		`CREATE TRIGGER fail_delete_messages BEFORE DELETE ON messages BEGIN
			SELECT RAISE(ABORT, 'injected delete failure');
		END`,
	); err != nil {
		t.Fatal(err)
	}

	cleaner := NewLocatorCleaner(engine, seahorseTestDigest)
	outcome, err := cleaner.CleanLocators(ctx, []memstore.SourceLocator{
		{
			SessionKey:   sessionKey,
			RootType:     "seahorse.text",
			EvidenceHMAC: seahorseTestDigest("non-existent-text"),
		},
		{
			SessionKey:   sessionKey,
			RootType:     "seahorse.text",
			EvidenceHMAC: seahorseTestDigest(target),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Unavailable != 2 {
		t.Fatalf("expected Unavailable=2 (1 root_no_match + 1 delete_failed), got %+v", outcome)
	}
	if len(outcome.Receipts) != 2 {
		t.Fatalf("expected exactly 2 receipts without duplicates, got %+v", outcome.Receipts)
	}

	reasons := map[string]int{}
	for _, r := range outcome.Receipts {
		reasons[r.ReasonCode]++
	}
	if reasons["root_no_match"] != 1 || reasons["delete_failed"] != 1 {
		t.Fatalf("unexpected receipt reason counts: %+v", reasons)
	}
}

func TestSeahorseUTF8SafeTruncation(t *testing.T) {
	chinese := strings.Repeat("你好世界测试", 500) // > 2048 bytes, 3 bytes per rune

	if got := truncate(chinese, 5); !utf8.ValidString(got) || got != "你好世界测..." {
		t.Fatalf("truncate produced invalid/unexpected string: valid=%v got=%q", utf8.ValidString(got), got)
	}

	summary := truncateSummary([]Message{{Content: chinese}})
	if !utf8.ValidString(summary) {
		t.Fatal("truncateSummary split a multi-byte UTF-8 rune")
	}

	condensed := truncateCondensedSummaries([]Summary{{Content: chinese}})
	if !utf8.ValidString(condensed) {
		t.Fatal("truncateCondensedSummaries split a multi-byte UTF-8 rune")
	}
}

func TestGenerateSummaryIDUnique(t *testing.T) {
	fixed := time.Date(2026, 6, 15, 10, 0, 0, 123456789, time.UTC)
	seen := make(map[string]bool, 100)
	for range 100 {
		id := generateSummaryID("same content", fixed)
		if seen[id] {
			t.Fatalf("duplicate summary id generated: %s", id)
		}
		seen[id] = true
	}
}
