package memstore

import (
	"context"
	"strings"
	"testing"
)

func TestAnalyzeQueryModes(t *testing.T) {
	cases := []struct {
		query string
		mode  QueryMode
	}{
		{"避孕药", QueryModeKeyword},
		{"第一次是谁先动的手", QueryModeSemantic},
		{"今天天气", QueryModeKeyword},
		{"还记得我们去看海吗", QueryModeSemantic},
		{"她一个人把话咽下去的时候在想什么", QueryModeSemantic},
	}
	for _, tc := range cases {
		if got := AnalyzeQuery(tc.query).Mode; got != tc.mode {
			t.Fatalf("AnalyzeQuery(%q) = %q, want %q", tc.query, got, tc.mode)
		}
	}
}

func TestKeywordScorePenalizesLateSingleMention(t *testing.T) {
	long := Entry{
		Text:       "【工程档案】" + strings.Repeat("无关内容。", 700) + "这里只提一次避孕药。",
		Normalized: Normalize("【工程档案】" + strings.Repeat("无关内容。", 700) + "这里只提一次避孕药。"),
	}
	short := Entry{
		Text:       "避孕药",
		Normalized: Normalize("避孕药"),
	}
	longScore := keywordScore(long, Normalize("避孕药"))
	shortScore := keywordScore(short, Normalize("避孕药"))
	if longScore <= 0 || longScore >= 0.45 {
		t.Fatalf("late single mention score = %f, want >0 and <0.45", longScore)
	}
	if shortScore < 0.45 {
		t.Fatalf("short whole-text match score = %f, want >=0.45", shortScore)
	}
}

func TestShortKeywordQueryDropsSemanticOnlyProfile(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	longText := "【长条目】" + strings.Repeat("主题无关的叙述。", 160) + "结尾只提一次避孕药。"
	longEntry, err := s.Add(ctx, AddInput{
		Text: longText, Layer: LayerEpisodic, Importance: 0.5,
	})
	if err != nil || longEntry.Entry == nil {
		t.Fatalf("add long: %+v, %v", longEntry, err)
	}
	profile, err := s.Add(ctx, AddInput{
		Text: "In aftercare, prefers not to talk much", Layer: LayerProfile, Importance: 0.82,
	})
	if err != nil || profile.Entry == nil {
		t.Fatalf("add profile: %+v, %v", profile, err)
	}
	queryVector := []float32{1, 0, 0}
	if err := s.UpsertEntryEmbeddings(ctx, "test-embed", []EntryEmbedding{{
		EntryID: profile.Entry.ID, Vector: queryVector, ContentHash: profile.Entry.ContentHash,
	}}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	got, err := s.Search(ctx, SearchOptions{
		Query: "避孕药", Channel: "pico", DomainID: DomainLegacyUnassigned,
		AllLayers: true, QueryVector: queryVector, EmbeddingModel: "test-embed", Limit: 10,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	foundLong := false
	for _, e := range got {
		if e.ID == profile.Entry.ID {
			t.Fatalf("semantic-only short profile survived a keyword query: %+v", got)
		}
		if e.ID == longEntry.Entry.ID {
			foundLong = true
		}
	}
	if !foundLong {
		t.Fatalf("keyword entry missing: %+v", got)
	}
}

func TestMMRSuppressesRedundantVectors(t *testing.T) {
	in := []scoredEntry{
		{entry: Entry{ID: "a", Normalized: "aftercare 一"}, score: 1.0, vector: []float32{1, 0, 0}},
		{entry: Entry{ID: "b", Normalized: "aftercare 二"}, score: 0.9, vector: []float32{1, 0, 0}},
		{entry: Entry{ID: "c", Normalized: "aftercare 三"}, score: 0.8, vector: []float32{1, 0, 0}},
		{entry: Entry{ID: "d", Normalized: "另一个主题"}, score: 0.7, vector: []float32{0, 1, 0}},
	}
	got := applyMMR(in, 0.75)
	if len(got) != len(in) {
		t.Fatalf("MMR changed result count: %d", len(got))
	}
	if got[0].entry.ID != "a" {
		t.Fatalf("MMR first = %s, want a", got[0].entry.ID)
	}
	if got[1].entry.ID != "d" {
		t.Fatalf("MMR second = %s, want diverse result d", got[1].entry.ID)
	}
}

func TestLimitProfileResults(t *testing.T) {
	in := []scoredEntry{
		{entry: Entry{ID: "p1", Layer: LayerProfile}},
		{entry: Entry{ID: "p2", Layer: LayerProfile}},
		{entry: Entry{ID: "p3", Layer: LayerProfile}},
		{entry: Entry{ID: "e1", Layer: LayerEpisodic}},
	}
	got := limitProfileResults(in, 2)
	if len(got) != 3 {
		t.Fatalf("results = %d, want 3", len(got))
	}
	seen := map[string]bool{}
	for _, item := range got {
		seen[item.entry.ID] = true
	}
	if !seen["e1"] || !seen["p1"] || !seen["p2"] || seen["p3"] {
		t.Fatalf("unexpected profile quota result: %+v", got)
	}
}
