package memstore

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// TemporalHint is the deterministic time interpretation of a phrase. It is
// deliberately not NLP: only fixed Chinese expressions are recognized, and
// approximate phrases never get a fabricated single day.
type TemporalHint struct {
	Precision string `json:"precision"`
	EventAt   *int64 `json:"event_at,omitempty"`
	ValidFrom *int64 `json:"valid_from,omitempty"`
	ValidTo   *int64 `json:"valid_to,omitempty"`
	Source    string `json:"source"`
}

func ms(t time.Time) int64 { return t.UnixMilli() }

func rangeHint(precision string, from, to time.Time) *TemporalHint {
	f, u := ms(from), ms(to)
	return &TemporalHint{Precision: precision, ValidFrom: &f, ValidTo: &u, Source: "user_stated"}
}

func pointHint(precision string, at time.Time) *TemporalHint {
	v := ms(at)
	return &TemporalHint{Precision: precision, EventAt: &v, Source: "user_stated"}
}

var (
	cnMonthDayPattern = regexp.MustCompile(`(?:^|[^\d])(\d{1,2})月(\d{1,2})[日号]`)
	cnWeekdayPattern  = regexp.MustCompile(`(本周|这周|上周|上星期|下周|下星期)(?:周|星期|礼拜)?([一二三四五六日天])`)
	enLastWeekPat     = regexp.MustCompile(`(?i)\blast week\b`)
	enNextWeekPat     = regexp.MustCompile(`(?i)\bnext week\b`)
	enLastMonthPat    = regexp.MustCompile(`(?i)\blast month\b`)
	enNextMonthPat    = regexp.MustCompile(`(?i)\bnext month\b`)
	enYesterdayPat    = regexp.MustCompile(`(?i)\byesterday\b`)
	enTodayPat        = regexp.MustCompile(`(?i)\btoday\b`)
	enTomorrowPat     = regexp.MustCompile(`(?i)\btomorrow\b`)
)

func parseCNWeekday(s string) (time.Weekday, bool) {
	switch s {
	case "一":
		return time.Monday, true
	case "二":
		return time.Tuesday, true
	case "三":
		return time.Wednesday, true
	case "四":
		return time.Thursday, true
	case "五":
		return time.Friday, true
	case "六":
		return time.Saturday, true
	case "日", "天":
		return time.Sunday, true
	default:
		return time.Sunday, false
	}
}

func weekdayOffsetFromMonday(wd time.Weekday) int {
	return (int(wd) + 6) % 7
}

func nearestYearDate(month, day int, ref time.Time, loc *time.Location) (time.Time, bool) {
	var best time.Time
	found := false
	var bestDiff time.Duration
	for _, y := range []int{ref.Year() - 1, ref.Year(), ref.Year() + 1} {
		cand := time.Date(y, time.Month(month), day, 0, 0, 0, 0, loc)
		if cand.Month() != time.Month(month) || cand.Day() != day {
			continue
		}
		diff := cand.Sub(ref)
		if diff < 0 {
			diff = -diff
		}
		if !found || diff < bestDiff {
			best = cand
			bestDiff = diff
			found = true
		}
	}
	return best, found
}

// ParseEventTimeISO parses an ISO-8601 time string into Unix milliseconds and
// its corresponding Precision* constant. Supported formats are:
//   - RFC3339 / RFC3339Nano -> PrecisionExact
//   - YYYY-MM-DD            -> PrecisionDate (start of day in tz or UTC)
//   - YYYY-MM               -> PrecisionApproximate (start of month in tz or UTC)
func ParseEventTimeISO(raw, tz string) (int64, string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, "", fmt.Errorf("memstore: empty event time")
	}
	loc := time.UTC
	if tzName := strings.TrimSpace(tz); tzName != "" {
		loaded, err := time.LoadLocation(tzName)
		if err != nil {
			return 0, "", fmt.Errorf("memstore: invalid event timezone %q: %w", tzName, err)
		}
		loc = loaded
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UnixMilli(), PrecisionExact, nil
	}
	if t, err := time.ParseInLocation("2006-01-02", s, loc); err == nil {
		return t.UnixMilli(), PrecisionDate, nil
	}
	if t, err := time.ParseInLocation("2006-01", s, loc); err == nil {
		return t.UnixMilli(), PrecisionApproximate, nil
	}
	return 0, "", fmt.Errorf("memstore: unsupported event time format %q", s)
}

// ParseRelativeTime maps common Chinese and English time phrases to a precision
// and an interval. It returns nil when the phrase is narrative ("第一次", "那天")
// or contains no recognizable time expression.
func ParseRelativeTime(text string, msgAt time.Time, loc *time.Location) *TemporalHint {
	if loc == nil {
		loc = msgAt.Location()
	}
	t := msgAt.In(loc)
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)

	// Approximate phrases: keep the interval, never invent a day.
	if strings.Contains(text, "去年夏天") {
		y := t.Year() - 1
		return rangeHint(PrecisionApproximate,
			time.Date(y, 6, 1, 0, 0, 0, 0, loc),
			time.Date(y, 9, 1, 0, 0, 0, 0, loc))
	}
	for _, word := range []string{"前段时间", "前一阵", "之前", "以前", "最近"} {
		if strings.Contains(text, word) {
			return rangeHint(PrecisionApproximate, t.AddDate(0, -3, 0), t)
		}
	}

	// Specific Chinese weekdays (must run before generic 上周/下周).
	if m := cnWeekdayPattern.FindStringSubmatch(text); len(m) == 3 {
		if wd, ok := parseCNWeekday(m[2]); ok {
			thisMonday := day.AddDate(0, 0, -weekdayOffsetFromMonday(t.Weekday()))
			targetOffset := weekdayOffsetFromMonday(wd)
			switch m[1] {
			case "上周", "上星期":
				return pointHint(PrecisionDate, thisMonday.AddDate(0, 0, targetOffset-7))
			case "下周", "下星期":
				return pointHint(PrecisionPlanned, thisMonday.AddDate(0, 0, targetOffset+7))
			case "本周", "这周":
				target := thisMonday.AddDate(0, 0, targetOffset)
				if target.After(day) {
					return pointHint(PrecisionPlanned, target)
				}
				return pointHint(PrecisionDate, target)
			}
		}
	}

	// Weeks and months (Chinese).
	if strings.Contains(text, "上周") || strings.Contains(text, "上星期") {
		monday := day.AddDate(0, 0, -weekdayOffsetFromMonday(t.Weekday())-7)
		return rangeHint(PrecisionRange, monday, monday.AddDate(0, 0, 7))
	}
	if strings.Contains(text, "下周") || strings.Contains(text, "下星期") {
		monday := day.AddDate(0, 0, -weekdayOffsetFromMonday(t.Weekday())+7)
		return pointHint(PrecisionPlanned, monday)
	}
	if strings.Contains(text, "上个月") || strings.Contains(text, "上月") {
		first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc)
		return rangeHint(PrecisionRange, first.AddDate(0, -1, 0), first)
	}
	if strings.Contains(text, "下个月") || strings.Contains(text, "下月") {
		first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc)
		return pointHint(PrecisionPlanned, first.AddDate(0, 1, 0))
	}
	if strings.Contains(text, "去年") {
		y := t.Year() - 1
		return rangeHint(PrecisionRange,
			time.Date(y, 1, 1, 0, 0, 0, 0, loc),
			time.Date(y+1, 1, 1, 0, 0, 0, 0, loc))
	}
	if strings.Contains(text, "今年") {
		return rangeHint(PrecisionRange,
			time.Date(t.Year(), 1, 1, 0, 0, 0, 0, loc),
			time.Date(t.Year()+1, 1, 1, 0, 0, 0, 0, loc))
	}

	// Yearless Chinese month/day (e.g., 5月20日, 12月5号).
	if m := cnMonthDayPattern.FindStringSubmatch(text); len(m) == 3 {
		month, errM := strconv.Atoi(m[1])
		d, errD := strconv.Atoi(m[2])
		if errM == nil && errD == nil && month >= 1 && month <= 12 && d >= 1 && d <= 31 {
			if target, ok := nearestYearDate(month, d, day, loc); ok {
				return pointHint(PrecisionDate, target)
			}
		}
	}

	// Days (Chinese).
	switch {
	case strings.Contains(text, "前天"):
		return pointHint(PrecisionDate, day.AddDate(0, 0, -2))
	case strings.Contains(text, "昨天"):
		return pointHint(PrecisionDate, day.AddDate(0, 0, -1))
	case strings.Contains(text, "今天"):
		return pointHint(PrecisionDate, day)
	case strings.Contains(text, "后天"):
		return pointHint(PrecisionPlanned, day.AddDate(0, 0, 2))
	case strings.Contains(text, "明天"):
		return pointHint(PrecisionPlanned, day.AddDate(0, 0, 1))
	}

	// Common English relative expressions.
	switch {
	case enLastWeekPat.MatchString(text):
		monday := day.AddDate(0, 0, -weekdayOffsetFromMonday(t.Weekday())-7)
		return rangeHint(PrecisionRange, monday, monday.AddDate(0, 0, 7))
	case enNextWeekPat.MatchString(text):
		monday := day.AddDate(0, 0, -weekdayOffsetFromMonday(t.Weekday())+7)
		return pointHint(PrecisionPlanned, monday)
	case enLastMonthPat.MatchString(text):
		first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc)
		return rangeHint(PrecisionRange, first.AddDate(0, -1, 0), first)
	case enNextMonthPat.MatchString(text):
		first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc)
		return pointHint(PrecisionPlanned, first.AddDate(0, 1, 0))
	case enYesterdayPat.MatchString(text):
		return pointHint(PrecisionDate, day.AddDate(0, 0, -1))
	case enTodayPat.MatchString(text):
		return pointHint(PrecisionDate, day)
	case enTomorrowPat.MatchString(text):
		return pointHint(PrecisionPlanned, day.AddDate(0, 0, 1))
	}
	return nil
}
