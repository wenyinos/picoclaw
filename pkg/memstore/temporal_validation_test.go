package memstore

import (
	"context"
	"testing"
	"time"
)

func TestPrepareAddInput_EventTimeSource(t *testing.T) {
	cases := []struct {
		name       string
		sourceType string
		explicit   string
		want       string
	}{
		{"llm_inferred defaults to model_inferred", SourceLLMInferred, "", "model_inferred"},
		{"inferred defaults to model_inferred", SourceInferred, "", "model_inferred"},
		{"explicit defaults to user_stated", SourceExplicit, "", "user_stated"},
		{"manual defaults to user_stated", SourceManual, "", "user_stated"},
		{"explicit event_time_source preserved", SourceLLMInferred, "user_stated", "user_stated"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := AddInput{
				Text:            "test memory",
				SourceType:      tc.sourceType,
				EventTimeSource: tc.explicit,
			}
			if err := prepareAddInput(&in); err != nil {
				t.Fatalf("prepareAddInput: %v", err)
			}
			if in.EventTimeSource != tc.want {
				t.Fatalf("EventTimeSource = %q, want %q", in.EventTimeSource, tc.want)
			}
		})
	}
}

func TestValidateTemporalInput(t *testing.T) {
	ptr := func(v int64) *int64 { return &v }
	validMs := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC).UnixMilli()
	laterMs := time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC).UnixMilli()
	secondsTS := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC).Unix()
	tooOldMs := time.Date(1899, 12, 31, 0, 0, 0, 0, time.UTC).UnixMilli()
	tooFutureMs := time.Date(2200, 1, 2, 0, 0, 0, 0, time.UTC).UnixMilli()

	invalidCases := []struct {
		name string
		in   AddInput
	}{
		{"invalid precision", AddInput{Text: "x", EventTimePrecision: "decade"}},
		{"invalid timezone", AddInput{Text: "x", EventTimezone: "Mars/Olympus"}},
		{
			"seconds timestamp event_at",
			AddInput{Text: "x", EventAt: ptr(secondsTS), EventTimePrecision: PrecisionExact},
		},
		{
			"too old event_start",
			AddInput{Text: "x", EventStart: ptr(tooOldMs), EventTimePrecision: PrecisionRange},
		},
		{
			"too future event_end",
			AddInput{Text: "x", EventEnd: ptr(tooFutureMs), EventTimePrecision: PrecisionRange},
		},
		{
			"inverted event range",
			AddInput{Text: "x", EventStart: ptr(laterMs), EventEnd: ptr(validMs), EventTimePrecision: PrecisionRange},
		},
		{"inverted valid range", AddInput{Text: "x", ValidFrom: ptr(laterMs), ValidTo: ptr(validMs)}},
		{
			"approximate single event_at",
			AddInput{Text: "x", EventAt: ptr(validMs), EventTimePrecision: PrecisionApproximate},
		},
		{
			"narrative single event_at",
			AddInput{Text: "x", EventAt: ptr(validMs), EventTimePrecision: PrecisionNarrative},
		},
	}
	for _, tc := range invalidCases {
		t.Run("reject_"+tc.name, func(t *testing.T) {
			if err := prepareAddInput(&tc.in); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}

	validCases := []struct {
		name string
		in   AddInput
	}{
		{
			"exact single event_at",
			AddInput{
				Text: "x", EventAt: ptr(validMs), EventTimePrecision: PrecisionExact,
				EventTimezone: "Asia/Shanghai",
			},
		},
		{"date single event_at", AddInput{Text: "x", EventAt: ptr(validMs), EventTimePrecision: PrecisionDate}},
		{
			"approximate range",
			AddInput{
				Text: "x", EventStart: ptr(validMs), EventEnd: ptr(laterMs),
				EventTimePrecision: PrecisionApproximate,
			},
		},
		{"narrative without event_at", AddInput{Text: "x", EventTimePrecision: PrecisionNarrative}},
		{
			"valid equal bounds",
			AddInput{
				Text: "x", EventStart: ptr(validMs), EventEnd: ptr(validMs),
				ValidFrom: ptr(validMs), ValidTo: ptr(validMs),
			},
		},
	}
	for _, tc := range validCases {
		t.Run("accept_"+tc.name, func(t *testing.T) {
			if err := prepareAddInput(&tc.in); err != nil {
				t.Fatalf("unexpected error for %s: %v", tc.name, err)
			}
		})
	}
}

func TestParseEventTimeISO(t *testing.T) {
	shLoc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("load Asia/Shanghai: %v", err)
	}

	msVal, prec, err := ParseEventTimeISO("2026-05-20T14:30:00+08:00", "")
	if err != nil {
		t.Fatalf("RFC3339: %v", err)
	}
	if prec != PrecisionExact {
		t.Fatalf("precision = %q, want %q", prec, PrecisionExact)
	}
	wantRFC := time.Date(2026, 5, 20, 14, 30, 0, 0, shLoc).UnixMilli()
	if msVal != wantRFC {
		t.Fatalf("RFC3339 ms = %d, want %d", msVal, wantRFC)
	}

	msVal, prec, err = ParseEventTimeISO("2026-05-20", "Asia/Shanghai")
	if err != nil {
		t.Fatalf("YYYY-MM-DD with tz: %v", err)
	}
	if prec != PrecisionDate {
		t.Fatalf("precision = %q, want %q", prec, PrecisionDate)
	}
	wantDateSH := time.Date(2026, 5, 20, 0, 0, 0, 0, shLoc).UnixMilli()
	if msVal != wantDateSH {
		t.Fatalf("date ms (SH) = %d, want %d", msVal, wantDateSH)
	}

	msVal, prec, err = ParseEventTimeISO("2026-05-20", "")
	if err != nil {
		t.Fatalf("YYYY-MM-DD UTC: %v", err)
	}
	wantDateUTC := time.Date(2026, 5, 20, 0, 0, 0, 0, time.UTC).UnixMilli()
	if prec != PrecisionDate || msVal != wantDateUTC {
		t.Fatalf("date UTC = %d/%q, want %d/%q", msVal, prec, wantDateUTC, PrecisionDate)
	}

	msVal, prec, err = ParseEventTimeISO("2026-05", "UTC")
	if err != nil {
		t.Fatalf("YYYY-MM: %v", err)
	}
	wantMonth := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	if prec != PrecisionApproximate || msVal != wantMonth {
		t.Fatalf("month = %d/%q, want %d/%q", msVal, prec, wantMonth, PrecisionApproximate)
	}

	for _, bad := range []struct{ raw, tz string }{
		{"", ""},
		{"not-a-date", ""},
		{"2026-13-01", ""},
		{"2026-05-20", "Bad/Zone"},
	} {
		if _, _, err := ParseEventTimeISO(bad.raw, bad.tz); err == nil {
			t.Fatalf("expected error for (%q, %q)", bad.raw, bad.tz)
		}
	}
}

func TestParseRelativeTime_Extended(t *testing.T) {
	loc := time.UTC
	// 2026-11-04 is Wednesday
	ref := time.Date(2026, 11, 4, 10, 0, 0, 0, loc)

	pointCases := []struct {
		text      string
		wantDate  time.Time
		precision string
	}{
		{"本周一开会", time.Date(2026, 11, 2, 0, 0, 0, 0, loc), PrecisionDate},
		{"本周三聚餐", time.Date(2026, 11, 4, 0, 0, 0, 0, loc), PrecisionDate},
		{"本周五出发", time.Date(2026, 11, 6, 0, 0, 0, 0, loc), PrecisionPlanned},
		{"上周二出差", time.Date(2026, 10, 27, 0, 0, 0, 0, loc), PrecisionDate},
		{"上周日回家", time.Date(2026, 11, 1, 0, 0, 0, 0, loc), PrecisionDate},
		{"下周四面试", time.Date(2026, 11, 12, 0, 0, 0, 0, loc), PrecisionPlanned},
		{"12月5号考试", time.Date(2026, 12, 5, 0, 0, 0, 0, loc), PrecisionDate},
		{"1月10日旅行", time.Date(2027, 1, 10, 0, 0, 0, 0, loc), PrecisionDate},
		{"5月20日纪念日", time.Date(2026, 5, 20, 0, 0, 0, 0, loc), PrecisionDate},
		{"We met today", time.Date(2026, 11, 4, 0, 0, 0, 0, loc), PrecisionDate},
		{"I saw him yesterday", time.Date(2026, 11, 3, 0, 0, 0, 0, loc), PrecisionDate},
		{"Flight tomorrow", time.Date(2026, 11, 5, 0, 0, 0, 0, loc), PrecisionPlanned},
		{"Meeting next week", time.Date(2026, 11, 9, 0, 0, 0, 0, loc), PrecisionPlanned},
		{"Trip next month", time.Date(2026, 12, 1, 0, 0, 0, 0, loc), PrecisionPlanned},
	}
	for _, tc := range pointCases {
		t.Run(tc.text, func(t *testing.T) {
			hint := ParseRelativeTime(tc.text, ref, loc)
			if hint == nil || hint.EventAt == nil {
				t.Fatalf("%q did not parse to point hint: %+v", tc.text, hint)
			}
			if hint.Precision != tc.precision {
				t.Fatalf("%q precision = %q, want %q", tc.text, hint.Precision, tc.precision)
			}
			got := time.UnixMilli(*hint.EventAt).In(loc)
			if !got.Equal(tc.wantDate) {
				t.Fatalf("%q date = %s, want %s", tc.text, got.Format(time.RFC3339), tc.wantDate.Format(time.RFC3339))
			}
		})
	}

	rangeCases := []struct {
		text      string
		wantFrom  time.Time
		wantTo    time.Time
		precision string
	}{
		{
			"visited last week",
			time.Date(2026, 10, 26, 0, 0, 0, 0, loc),
			time.Date(2026, 11, 2, 0, 0, 0, 0, loc),
			PrecisionRange,
		},
		{
			"moved last month",
			time.Date(2026, 10, 1, 0, 0, 0, 0, loc),
			time.Date(2026, 11, 1, 0, 0, 0, 0, loc),
			PrecisionRange,
		},
	}
	for _, tc := range rangeCases {
		t.Run(tc.text, func(t *testing.T) {
			hint := ParseRelativeTime(tc.text, ref, loc)
			if hint == nil || hint.ValidFrom == nil || hint.ValidTo == nil {
				t.Fatalf("%q did not parse to range hint: %+v", tc.text, hint)
			}
			if hint.Precision != tc.precision {
				t.Fatalf("%q precision = %q, want %q", tc.text, hint.Precision, tc.precision)
			}
			if got := time.UnixMilli(*hint.ValidFrom).In(loc); !got.Equal(tc.wantFrom) {
				t.Fatalf("%q from = %s, want %s", tc.text, got.Format(time.RFC3339), tc.wantFrom.Format(time.RFC3339))
			}
			if got := time.UnixMilli(*hint.ValidTo).In(loc); !got.Equal(tc.wantTo) {
				t.Fatalf("%q to = %s, want %s", tc.text, got.Format(time.RFC3339), tc.wantTo.Format(time.RFC3339))
			}
		})
	}

	if hint := ParseRelativeTime("2月30日开会", ref, loc); hint != nil {
		t.Fatalf("invalid calendar date should return nil, got %+v", hint)
	}
}

func TestNormalizeLLMCandidateAt_ISOAndFallback(t *testing.T) {
	ref := time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC)

	// 1. Valid ISO date with timezone.
	in, ok := normalizeLLMCandidateAt(LLMCandidate{
		Text:          "用户5月20日去杭州",
		Layer:         LayerEpisodic,
		EventAtISO:    "2026-05-20",
		EventTimezone: "Asia/Shanghai",
	}, "m", "v1", "我5月20日去杭州", ref)
	if !ok || in.EventAt == nil {
		t.Fatalf("expected parsed event_at, got ok=%v in=%+v", ok, in)
	}
	if in.EventTimePrecision != PrecisionDate || in.EventTimezone != "Asia/Shanghai" {
		t.Fatalf("precision/tz = %q/%q", in.EventTimePrecision, in.EventTimezone)
	}

	// 2. Invalid ISO fields drop time only, not the candidate itself.
	in, ok = normalizeLLMCandidateAt(LLMCandidate{
		Text:               "用户喜欢喝茶",
		Layer:              LayerProfile,
		EventAtISO:         "invalid-date",
		EventTimePrecision: "bogus",
		EventTimezone:      "No/Such_Zone",
	}, "m", "v1", "我喜欢喝茶", ref)
	if !ok {
		t.Fatal("candidate should survive invalid optional time fields")
	}
	if in.EventAt != nil || in.EventTimePrecision != "" || in.EventTimezone != "" {
		t.Fatalf("invalid time fields should be dropped: %+v", in)
	}

	// 3. Fallback to ParseRelativeTime for episodic candidate without ISO time.
	in, ok = normalizeLLMCandidateAt(LLMCandidate{
		Text:  "用户昨天去看了电影",
		Layer: LayerEpisodic,
	}, "m", "v1", "我昨天去看了电影", ref)
	if !ok || in.EventAt == nil {
		t.Fatalf("expected fallback event_at, got ok=%v in=%+v", ok, in)
	}
	wantYesterday := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC).UnixMilli()
	if *in.EventAt != wantYesterday || in.EventTimePrecision != PrecisionDate {
		t.Fatalf("fallback = %d/%q, want %d/%q", *in.EventAt, in.EventTimePrecision, wantYesterday, PrecisionDate)
	}

	// 4. Approximate precision with single EventAt drops the fabricated point.
	in, ok = normalizeLLMCandidateAt(LLMCandidate{
		Text:               "用户去年夏天去过海边",
		Layer:              LayerEpisodic,
		EventAtISO:         "2025-07-01",
		EventTimePrecision: PrecisionApproximate,
	}, "m", "v1", "", ref)
	if !ok {
		t.Fatal("candidate should not be dropped")
	}
	if in.EventAt != nil {
		t.Fatalf("approximate single event_at should be cleared, got %d", *in.EventAt)
	}

	// 5. Inverted start/end drops the pair cleanly.
	in, ok = normalizeLLMCandidateAt(LLMCandidate{
		Text:          "用户出差",
		Layer:         LayerEpisodic,
		EventStartISO: "2026-11-10",
		EventEndISO:   "2026-11-05",
	}, "m", "v1", "", ref)
	if !ok || in.EventStart != nil || in.EventEnd != nil {
		t.Fatalf("inverted range should be dropped, got ok=%v start=%v end=%v", ok, in.EventStart, in.EventEnd)
	}
}

func TestExtractLLMTurnWithSource_EventTimeSourceModelInferred(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	ref := time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC)
	results, err := s.ExtractLLMTurnWithSource(ctx, ExtractSource{
		EventID:    BuildOriginEventID("pico", "llm-time", "m1", "user"),
		SessionKey: "llm-time", MessageID: "m1", DomainID: DomainLegacyUnassigned,
	}, "我明天要出差",
		[]LLMCandidate{{
			Text:       "用户明天出差",
			Layer:      LayerEpisodic,
			EventAtISO: "2026-11-05",
		}},
		"test-model", "extraction_prompt_v1", ref, false)
	if err != nil {
		t.Fatalf("ExtractLLMTurnWithSource: %v", err)
	}
	if len(results) != 1 || results[0].Entry == nil {
		t.Fatalf("unexpected results: %+v", results)
	}
	e := results[0].Entry
	if e.EventTimeSource != "model_inferred" {
		t.Fatalf("EventTimeSource = %q, want model_inferred", e.EventTimeSource)
	}
	if e.EventAt == nil || *e.EventAt != time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC).UnixMilli() {
		t.Fatalf("EventAt = %+v", e.EventAt)
	}
	if e.EventTimePrecision != PrecisionDate {
		t.Fatalf("EventTimePrecision = %q, want %q", e.EventTimePrecision, PrecisionDate)
	}
}
