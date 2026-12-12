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
		{"第一次之前提前几天就开始吃药", QueryModeTemporal},
		{"提前多少天开始吃药", QueryModeTemporal},
		{"7天", QueryModeTemporal},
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

func TestInterleaveRealmsKeepsTopRealmFirst(t *testing.T) {
	in := []scoredEntry{
		{entry: Entry{ID: "f1", Realm: RealmFictional}, score: 1.0},
		{entry: Entry{ID: "r1", Realm: RealmReal}, score: 0.9},
		{entry: Entry{ID: "f2", Realm: RealmFictional}, score: 0.8},
		{entry: Entry{ID: "r2", Realm: RealmReal}, score: 0.7},
	}
	got := interleaveRealms(in)
	want := []string{"f1", "r1", "f2", "r2"}
	for i, id := range want {
		if got[i].entry.ID != id {
			t.Fatalf("interleave[%d] = %s, want %s (%+v)", i, got[i].entry.ID, id, got)
		}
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

func TestSearchReturnsMatchedChunkSnippet(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	marker := "第二段特殊标记"
	paragraph := func(text string) string { return strings.Repeat(text, 12) }
	fullText := "【测试档案】\n\n" +
		paragraph("开篇环境描写内容。") + "\n\n" +
		paragraph(marker+"的细节。") + "\n\n" +
		paragraph("第三段普通叙述内容。") + "\n\n" +
		paragraph("第四段收尾内容。")
	added, err := s.Add(ctx, AddInput{Text: fullText, Layer: LayerEpisodic, Importance: 0.5})
	if err != nil || added.Entry == nil {
		t.Fatalf("add: %+v, %v", added, err)
	}
	chunks := SplitTextForEmbedding(fullText)
	if len(chunks) < 3 {
		t.Fatalf("chunks = %d, want >= 3: %#v", len(chunks), chunks)
	}
	rows := make([]EntryEmbeddingChunk, 0, len(chunks))
	for i := range chunks {
		vec := []float32{0, 1, 0}
		if strings.Contains(chunks[i], marker) {
			vec = []float32{1, 0, 0}
		}
		rows = append(rows, EntryEmbeddingChunk{EntryID: added.Entry.ID, ChunkIndex: i, Vector: vec})
	}
	if err := s.UpsertEmbeddingChunks(ctx, "test-embed", added.Entry.ID, added.Entry.ContentHash, rows); err != nil {
		t.Fatalf("upsert chunks: %v", err)
	}
	got, err := s.Search(ctx, SearchOptions{
		Query: "请找出档案里关于特殊标记的详细描述", Channel: "pico",
		DomainID: DomainLegacyUnassigned, QueryVector: []float32{1, 0, 0},
		EmbeddingModel: "test-embed", Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != added.Entry.ID {
		t.Fatalf("results = %+v, want only the chunked entry", got)
	}
	if got[0].MatchedChunk == "" {
		t.Fatal("matched chunk snippet is empty")
	}
	if !strings.Contains(got[0].MatchedChunk, marker) {
		t.Fatalf("snippet does not contain matched chunk: %q", got[0].MatchedChunk)
	}
	if len([]rune(got[0].MatchedChunk)) >= len([]rune(fullText)) {
		t.Fatalf("snippet returned the full entry: snippet=%d full=%d", len([]rune(got[0].MatchedChunk)), len([]rune(fullText)))
	}
}

func TestWholeEntryVectorDoesNotOutrankChunkVector(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	whole, err := s.Add(ctx, AddInput{Text: "只有整条向量的旧条目", Layer: LayerEpisodic, Importance: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	chunked, err := s.Add(ctx, AddInput{
		Text:  "【分块条目】\n\n" + strings.Repeat("分块段落的普通内容。", 12),
		Layer: LayerEpisodic, Importance: 0.5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertEntryEmbeddings(ctx, "test-embed", []EntryEmbedding{{
		EntryID: whole.Entry.ID, Vector: []float32{1, 0, 0}, ContentHash: whole.Entry.ContentHash,
	}}); err != nil {
		t.Fatal(err)
	}
	chunks := SplitTextForEmbedding(chunked.Entry.Text)
	if len(chunks) == 0 {
		t.Fatal("no chunks produced")
	}
	rows := make([]EntryEmbeddingChunk, 0, len(chunks))
	for i := range chunks {
		rows = append(rows, EntryEmbeddingChunk{EntryID: chunked.Entry.ID, ChunkIndex: i, Vector: []float32{0.85, 0.15, 0}})
	}
	if err := s.UpsertEmbeddingChunks(ctx, "test-embed", chunked.Entry.ID, chunked.Entry.ContentHash, rows); err != nil {
		t.Fatal(err)
	}
	got, err := s.Search(ctx, SearchOptions{
		Query: "请找出语义上最接近的一段描述", Channel: "pico",
		DomainID: DomainLegacyUnassigned, QueryVector: []float32{1, 0, 0},
		EmbeddingModel: "test-embed", Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || got[0].ID != chunked.Entry.ID {
		t.Fatalf("first result = %+v, want chunked entry %s (whole=%s)", got, chunked.Entry.ID, whole.Entry.ID)
	}
}

func TestTemporalQueryPrefersExplicitDuration(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	timeline, err := s.Add(ctx, AddInput{
		Text:  "【时间线】第一次之前提前至少7天开始吃药。7天，7天，7天，7天，7天。",
		Layer: LayerProcedural, Importance: 0.5,
	})
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.Add(ctx, AddInput{
		Text:  "【第一夜】第一次之前提前4天开始吃药。",
		Layer: LayerProcedural, Importance: 0.5,
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Search(ctx, SearchOptions{
		Query: "第一次之前提前几天就开始吃药", Channel: "pico",
		DomainID: DomainLegacyUnassigned, Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || got[0].ID != timeline.Entry.ID {
		t.Fatalf("first result = %+v, want timeline entry %s (first=%s)", got, timeline.Entry.ID, first.Entry.ID)
	}
}

func TestProfileDoesNotOutrankTopicMemory(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	profile, err := s.Add(ctx, AddInput{
		Text: "In aftercare, prefers not to talk much", Layer: LayerProfile, Importance: 0.82,
	})
	if err != nil {
		t.Fatal(err)
	}
	topic, err := s.Add(ctx, AddInput{
		Text: "【夜晚片段】aftercare 之后她安静地靠在窗边", Layer: LayerEpisodic, Importance: 0.5,
	})
	if err != nil {
		t.Fatal(err)
	}
	queryVector := []float32{1, 0, 0}
	if err := s.UpsertEntryEmbeddings(ctx, "test-embed", []EntryEmbedding{
		{EntryID: profile.Entry.ID, Vector: []float32{1, 0, 0}, ContentHash: profile.Entry.ContentHash},
		{EntryID: topic.Entry.ID, Vector: []float32{0.7, 0.3, 0}, ContentHash: topic.Entry.ContentHash},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Search(ctx, SearchOptions{
		Query: "aftercare", Channel: "pico", DomainID: DomainLegacyUnassigned,
		QueryVector: queryVector, EmbeddingModel: "test-embed", Limit: 10, AllLayers: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || got[0].ID != topic.Entry.ID {
		t.Fatalf("first result = %+v, want topic %s (profile=%s)", got, topic.Entry.ID, profile.Entry.ID)
	}
}

func TestLongQueryWithoutEvidenceReturnsEmpty(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	added, err := s.Add(ctx, AddInput{Text: "普通内容", Layer: LayerEpisodic})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertEntryEmbeddings(ctx, "test-embed", []EntryEmbedding{{
		EntryID: added.Entry.ID, Vector: []float32{0, 1, 0}, ContentHash: added.Entry.ContentHash,
	}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Search(ctx, SearchOptions{
		Query: "量子计算机稀释制冷机超导比特", Channel: "pico",
		DomainID: DomainLegacyUnassigned, QueryVector: []float32{1, 0, 0},
		EmbeddingModel: "test-embed", Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("no-answer query returned %d results: %+v", len(got), got)
	}
}
