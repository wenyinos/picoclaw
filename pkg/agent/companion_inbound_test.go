package agent

import (
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/memstore"
)

func TestCompanionTextEventPriorities(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local)
	cases := []struct {
		text   string
		reason string
	}{
		{"我考上研究生了，太开心了", memstore.MoodReasonGoodNews},
		{"算了，不想说，烦", memstore.MoodReasonCold},
		{"谢谢你，辛苦了", memstore.MoodReasonThanks},
		{"今天天气不错", ""},
	}
	for _, c := range cases {
		ev, ok := companionTextEvent(c.text, now)
		if c.reason == "" {
			if ok {
				t.Fatalf("%q produced unexpected event %+v", c.text, ev)
			}
			continue
		}
		if !ok || ev.Reason != c.reason {
			t.Fatalf("%q = %+v, %v; want reason %q", c.text, ev, ok, c.reason)
		}
	}
}

func TestCompanionMoodEventAbsenceFallback(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local)
	prev := now.Add(-80 * time.Hour)
	ev, ok := companionMoodEvent("我回来了", prev, now, 72)
	if !ok || ev.Reason != memstore.MoodReasonAbsent {
		t.Fatalf("absence event = %+v, %v", ev, ok)
	}
	// A returning good-news message wins over the absence event.
	ev, ok = companionMoodEvent("我升职了", prev, now, 72)
	if !ok || ev.Reason != memstore.MoodReasonGoodNews {
		t.Fatalf("good-news event = %+v, %v", ev, ok)
	}
	// A short gap produces no event.
	if _, ok := companionMoodEvent("嗯", now.Add(-time.Hour), now, 72); ok {
		t.Fatal("short gap produced an absence event")
	}
}

func TestCompanionIntrusionHits(t *testing.T) {
	text := "只有你懂我，我离不开你，不想跟别人说"
	if got := companionIntrusionHits(text); got != 3 {
		t.Fatalf("intrusion hits = %d, want 3", got)
	}
	// Self-harm expressions are deliberately outside this detector.
	if got := companionIntrusionHits("我不想活了"); got != 0 {
		t.Fatalf("self-harm text produced intrusion hits %d", got)
	}
}
