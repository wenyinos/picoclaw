package seahorse

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSessionKeyContextHelpers(t *testing.T) {
	if got := SessionKeyFromContext(context.Background()); got != "" {
		t.Fatalf("expected empty session key, got %q", got)
	}
	if got := SessionKeyFromContext(context.TODO()); got != "" {
		t.Fatalf("expected empty session key for TODO ctx, got %q", got)
	}

	ctx := WithSessionKey(context.Background(), "  agent:main:dm:1  ")
	if got := SessionKeyFromContext(ctx); got != "agent:main:dm:1" {
		t.Fatalf("expected trimmed session key, got %q", got)
	}

	unchanged := WithSessionKey(ctx, "   ")
	if got := SessionKeyFromContext(unchanged); got != "agent:main:dm:1" {
		t.Fatalf("expected blank key to preserve existing value, got %q", got)
	}
}

func TestBuildLeafSummaryPromptWithTemplate(t *testing.T) {
	got := buildLeafSummaryPromptWithTemplate(
		"target={{target_tokens}}\nprev={{previous_summary}}\nsrc={{source}}",
		"user: hello",
		"earlier",
		120,
	)
	for _, want := range []string{"target=120", "prev=earlier", "src=user: hello"} {
		if !strings.Contains(got, want) {
			t.Fatalf("rendered prompt missing %q: %s", want, got)
		}
	}

	appended := buildLeafSummaryPromptWithTemplate("custom header", "user: ping", "", 50)
	if !strings.Contains(appended, "custom header") || !strings.Contains(appended, "user: ping") {
		t.Fatalf("expected source to be appended when placeholder omitted, got %s", appended)
	}
}

func TestCompactAsyncCondensedPropagatesSessionKey(t *testing.T) {
	var (
		mu       sync.Mutex
		seenKeys []string
	)
	completeFn := func(ctx context.Context, _ string, _ CompleteOptions) (string, error) {
		mu.Lock()
		seenKeys = append(seenKeys, SessionKeyFromContext(ctx))
		mu.Unlock()
		return "short summary", nil
	}
	engine, err := NewEngine(Config{DBPath: ":memory:"}, completeFn)
	if err != nil {
		t.Fatalf("NewEngine() error = %v", err)
	}
	defer func() { _ = engine.Close() }()

	ctx := context.Background()
	sessionKey := "agent:main:dm:condensed-key"
	conv, err := engine.store.GetOrCreateConversation(ctx, sessionKey)
	if err != nil {
		t.Fatalf("GetOrCreateConversation() error = %v", err)
	}

	// Create enough depth-0 summaries outside FreshTailCount so compactCondensed triggers.
	now := time.Now().UTC()
	for i := 0; i < FreshTailCount+CondensedMinFanout+2; i++ {
		s, err := engine.store.CreateSummary(ctx, CreateSummaryInput{
			ConversationID: conv.ConversationID,
			Kind:           SummaryKindLeaf,
			Depth:          0,
			Content:        strings.Repeat("word ", 60),
			TokenCount:     120,
			EarliestAt:     &now,
			LatestAt:       &now,
		})
		if err != nil {
			t.Fatalf("CreateSummary() error = %v", err)
		}
		if err := engine.store.AppendContextSummary(ctx, conv.ConversationID, s.SummaryID); err != nil {
			t.Fatalf("AppendContextSummary() error = %v", err)
		}
	}

	budget := 1
	if _, err := engine.Compact(ctx, sessionKey, CompactInput{Force: true, Budget: &budget}); err != nil {
		t.Fatalf("Compact() error = %v", err)
	}
	// Wait for the async condensed goroutine to finish.
	engine.compaction.wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if len(seenKeys) == 0 {
		t.Fatalf("expected async condensed compaction to invoke completeFn")
	}
	for _, k := range seenKeys {
		if k != sessionKey {
			t.Fatalf("expected sessionKey %q in async context, got %q", sessionKey, k)
		}
	}
}
