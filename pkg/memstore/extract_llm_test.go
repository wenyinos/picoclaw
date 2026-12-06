package memstore

import (
	"context"
	"testing"
	"time"
)

func TestExtractLLMTurnWithSourceGovernance(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	eventID := BuildOriginEventID("pico", "llm-session", "msg-9", "user")
	source := ExtractSource{
		EventID: eventID, SessionKey: "llm-session", MessageID: "msg-9",
		DomainID: DomainLegacyUnassigned,
	}
	results, err := s.ExtractLLMTurnWithSource(ctx, source,
		"我上周去杭州出差，还吃了很多好吃的，特别喜欢那边的菜",
		[]LLMCandidate{
			{Text: "用户上周去杭州出差", Layer: LayerEpisodic, Importance: 5, Confidence: -1},
			{Text: "用户喜欢杭州菜", Layer: LayerProfile, Importance: 0.8, Confidence: 0.9},
			{Text: "尝试写入边界规则", Layer: LayerBoundary}, // dropped: layer whitelist
			{Text: "   ", Layer: LayerProfile},              // dropped: empty text
		},
		"test-model", "extraction_prompt_v1", time.Now(), false)
	if err != nil {
		t.Fatalf("ExtractLLMTurnWithSource: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2 (whitelist/clamp active)", len(results))
	}

	// Numeric values are clamped into [0,1].
	for _, r := range results {
		if r.Entry == nil {
			t.Fatal("entry missing in result")
		}
		if r.Entry.Importance < 0 || r.Entry.Importance > 1 {
			t.Fatalf("importance escaped clamp: %v", r.Entry.Importance)
		}
		if r.Entry.Confidence < 0 || r.Entry.Confidence > 1 {
			t.Fatalf("confidence escaped clamp: %v", r.Entry.Confidence)
		}
		if r.Entry.Audience != "private" {
			t.Fatalf("audience = %q, want private", r.Entry.Audience)
		}
	}

	// Provenance: source type, model and prompt version are recorded.
	var sourceType, model, prompt string
	if err := s.db.QueryRowContext(ctx,
		`SELECT source_type, extraction_model, prompt_version FROM sources WHERE origin_event_id=? LIMIT 1`,
		eventID).Scan(&sourceType, &model, &prompt); err != nil {
		t.Fatalf("query sources: %v", err)
	}
	if sourceType != SourceLLMInferred || model != "test-model" || prompt != "extraction_prompt_v1" {
		t.Fatalf("provenance = %q/%q/%q", sourceType, model, prompt)
	}

	// The host still records the origin event before any write.
	var available int
	if err := s.db.QueryRowContext(ctx,
		`SELECT available FROM memory_origin_events WHERE event_id=?`, eventID).Scan(&available); err != nil {
		t.Fatalf("query origin: %v", err)
	}
	if available != 1 {
		t.Fatal("origin event not recorded")
	}
}

func TestExtractLLMTurnWithSourceReviewRequired(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	results, err := s.ExtractLLMTurnWithSource(ctx, ExtractSource{
		EventID: BuildOriginEventID("pico", "llm-review", "msg-1", "user"),
		SessionKey: "llm-review", DomainID: DomainLegacyUnassigned,
	}, "用户喜欢喝无糖乌龙茶",
		[]LLMCandidate{{Text: "用户喜欢喝无糖乌龙茶", Layer: LayerProfile, Importance: 0.8, Confidence: 0.9}},
		"test-model", "extraction_prompt_v1", time.Now(), true)
	if err != nil {
		t.Fatalf("ExtractLLMTurnWithSource: %v", err)
	}
	if len(results) != 1 || results[0].Entry == nil {
		t.Fatalf("expected one pending result, got %+v", results)
	}
	if results[0].Entry.Status != StatusPending {
		t.Fatalf("status = %q, want pending (model output is untrusted)", results[0].Entry.Status)
	}
}

func TestExtractLLMTurnWithSourceRequiresOrigin(t *testing.T) {
	s := newTestStore(t)
	_, err := s.ExtractLLMTurnWithSource(context.Background(), ExtractSource{
		SessionKey: "no-origin",
	}, "some text", nil, "", "", time.Now(), false)
	if err == nil {
		t.Fatal("expected failure without an origin event")
	}
}