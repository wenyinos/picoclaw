package usage

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestLedger_PermissionsAndEmptyQuery(t *testing.T) {
	dir := t.TempDir()
	dbPath := DefaultDBPath(dir)

	ledger, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer func() { _ = ledger.Close() }()

	info, err := os.Stat(dbPath)
	if err != nil {
		t.Fatalf("Stat failed: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("expected db mode 0600, got %o", got)
	}

	summary, err := ledger.QuerySummary(context.Background(), "24h")
	if err != nil {
		t.Fatalf("QuerySummary failed: %v", err)
	}
	if summary.Requests != 0 || summary.TotalTokens != 0 || summary.DailyTotalTokens != 0 {
		t.Fatalf("expected empty summary, got %+v", summary)
	}
	if summary.Window != "24h" {
		t.Fatalf("expected window 24h, got %q", summary.Window)
	}
}

func TestLedger_RecordAndAggregateWindows(t *testing.T) {
	fixedNow := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	dbPath := filepath.Join(t.TempDir(), "state", "token-usage.db")

	ledger, err := openWithClock(dbPath, func() time.Time { return fixedNow })
	if err != nil {
		t.Fatalf("openWithClock failed: %v", err)
	}
	defer func() { _ = ledger.Close() }()

	records := []Record{
		{
			Timestamp:           fixedNow.Add(-2 * time.Hour),
			Provider:            "openai",
			Model:               "gpt-4o",
			AgentID:             "main",
			Channel:             "pico",
			SessionKey:          "s1",
			Purpose:             "chat",
			PromptTokens:        100,
			CompletionTokens:    50,
			TotalTokens:         150,
			CacheReadTokens:     20,
			CacheCreationTokens: 5,
		},
		{
			Timestamp:        fixedNow.Add(-30 * time.Minute),
			Provider:         "anthropic",
			Model:            "claude-sonnet",
			AgentID:          "main",
			Channel:          "telegram",
			SessionKey:       "s2",
			Purpose:          "extract",
			PromptTokens:     200,
			CompletionTokens: 100,
		},
		{
			Timestamp:        fixedNow.Add(-5 * 24 * time.Hour),
			Provider:         "openai",
			Model:            "gpt-4o-mini",
			Purpose:          "summary",
			PromptTokens:     300,
			CompletionTokens: 100,
			TotalTokens:      400,
		},
		{
			Timestamp:        fixedNow.Add(-40 * 24 * time.Hour),
			Provider:         "deepseek",
			Model:            "deepseek-chat",
			Purpose:          "judge",
			PromptTokens:     500,
			CompletionTokens: 200,
			TotalTokens:      700,
		},
	}

	for _, rec := range records {
		ledger.Record(rec)
	}
	ledger.Flush()

	if got := ledger.DailyTotal(); got != 450 {
		t.Fatalf("expected daily total 450, got %d", got)
	}

	sum24h, err := ledger.QuerySummary(context.Background(), "24h")
	if err != nil {
		t.Fatalf("QuerySummary 24h failed: %v", err)
	}
	if sum24h.Requests != 2 || sum24h.TotalTokens != 450 || sum24h.PromptTokens != 300 ||
		sum24h.CompletionTokens != 150 {
		t.Fatalf("unexpected 24h summary: %+v", sum24h)
	}
	if sum24h.CacheReadTokens != 20 || sum24h.CacheCreationTokens != 5 {
		t.Fatalf("unexpected cache counts in 24h summary: %+v", sum24h)
	}
	if len(sum24h.ByModel) != 2 || sum24h.ByModel[0].Key != "claude-sonnet" || sum24h.ByModel[0].TotalTokens != 300 {
		t.Fatalf("unexpected ByModel: %+v", sum24h.ByModel)
	}
	if len(sum24h.ByProvider) != 2 || sum24h.ByPurpose[0].Key != "extract" {
		t.Fatalf("unexpected ByProvider/ByPurpose: %+v / %+v", sum24h.ByProvider, sum24h.ByPurpose)
	}

	sum7d, err := ledger.QuerySummary(context.Background(), "7d")
	if err != nil {
		t.Fatalf("QuerySummary 7d failed: %v", err)
	}
	if sum7d.Requests != 3 || sum7d.TotalTokens != 850 {
		t.Fatalf("unexpected 7d summary: %+v", sum7d)
	}

	sumAll, err := ledger.QuerySummary(context.Background(), "all")
	if err != nil {
		t.Fatalf("QuerySummary all failed: %v", err)
	}
	if sumAll.Requests != 4 || sumAll.TotalTokens != 1550 {
		t.Fatalf("unexpected all summary: %+v", sumAll)
	}

	// Read-only query helper against persisted file.
	roSummary, err := querySummaryFromFileWithClock(context.Background(), dbPath, "all", fixedNow)
	if err != nil {
		t.Fatalf("querySummaryFromFileWithClock failed: %v", err)
	}
	if roSummary.Requests != 4 || roSummary.TotalTokens != 1550 {
		t.Fatalf("unexpected readonly summary: %+v", roSummary)
	}
}

func TestLedger_ConcurrentWrites(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "state", "token-usage.db")
	ledger, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	const goroutines = 8
	const perGoroutine = 25
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < perGoroutine; i++ {
				ledger.Record(Record{
					Provider:         "openai",
					Model:            "gpt-4o",
					AgentID:          "main",
					Purpose:          "chat",
					PromptTokens:     10,
					CompletionTokens: 5,
					TotalTokens:      15,
				})
			}
		}(g)
	}
	wg.Wait()
	ledger.Flush()

	if dropped := ledger.Dropped(); dropped != 0 {
		t.Fatalf("expected 0 dropped records, got %d", dropped)
	}

	summary, err := ledger.QuerySummary(context.Background(), "24h")
	if err != nil {
		t.Fatalf("QuerySummary failed: %v", err)
	}
	wantReq := int64(goroutines * perGoroutine)
	wantTokens := wantReq * 15
	if summary.Requests != wantReq || summary.TotalTokens != wantTokens {
		t.Fatalf("expected %d req / %d tokens, got %d / %d", wantReq, wantTokens, summary.Requests, summary.TotalTokens)
	}

	if err := ledger.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
}

func TestQuerySummaryFromFile_MissingReturnsEmpty(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.db")
	summary, err := QuerySummaryFromFile(context.Background(), missing, "7d")
	if err != nil {
		t.Fatalf("expected nil error for missing db, got %v", err)
	}
	if summary.Requests != 0 || summary.Window != "7d" {
		t.Fatalf("unexpected summary for missing db: %+v", summary)
	}
}
