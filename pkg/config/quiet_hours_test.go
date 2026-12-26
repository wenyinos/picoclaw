package config

import (
	"testing"
	"time"
)

func TestQuietHoursConfigValidate(t *testing.T) {
	cases := []struct {
		name    string
		cfg     *QuietHoursConfig
		wantErr bool
	}{
		{"nil", nil, false},
		{"empty disabled", &QuietHoursConfig{}, false},
		{
			"valid cross-midnight",
			&QuietHoursConfig{Enabled: true, Start: "23:00", End: "07:30", Timezone: "Asia/Shanghai"},
			false,
		},
		{"valid same-day", &QuietHoursConfig{Enabled: true, Start: "13:00", End: "14:00", Timezone: "UTC"}, false},
		{"enabled missing start", &QuietHoursConfig{Enabled: true, End: "07:00"}, true},
		{"enabled missing end", &QuietHoursConfig{Enabled: true, Start: "23:00"}, true},
		{"bad hour", &QuietHoursConfig{Enabled: true, Start: "24:00", End: "07:00"}, true},
		{"bad minute", &QuietHoursConfig{Enabled: true, Start: "23:60", End: "07:00"}, true},
		{"bad format", &QuietHoursConfig{Enabled: true, Start: "9:00", End: "10:00"}, true},
		{
			"bad timezone",
			&QuietHoursConfig{Enabled: true, Start: "23:00", End: "07:00", Timezone: "Invalid/Zone"},
			true,
		},
		{"disabled invalid start", &QuietHoursConfig{Enabled: false, Start: "99:00"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Validate() err = %v, wantErr = %v", err, tc.wantErr)
			}
		})
	}
}

func TestQuietHoursConfigInQuietHours(t *testing.T) {
	shLoc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("load Asia/Shanghai: %v", err)
	}
	crossMidnight := &QuietHoursConfig{
		Enabled:  true,
		Start:    "23:00",
		End:      "07:00",
		Timezone: "Asia/Shanghai",
	}
	sameDay := &QuietHoursConfig{
		Enabled:  true,
		Start:    "13:00",
		End:      "14:30",
		Timezone: "UTC",
	}
	zeroWidth := &QuietHoursConfig{
		Enabled: true,
		Start:   "08:00",
		End:     "08:00",
	}

	at := func(loc *time.Location, h, m int) time.Time {
		return time.Date(2026, 6, 15, h, m, 0, 0, loc)
	}

	cases := []struct {
		name string
		cfg  *QuietHoursConfig
		now  time.Time
		want bool
	}{
		{"nil", nil, at(time.UTC, 23, 30), false},
		{"disabled", &QuietHoursConfig{Enabled: false, Start: "00:00", End: "23:59"}, at(time.UTC, 12, 0), false},
		{"zero width", zeroWidth, at(time.UTC, 8, 0), false},
		{"cross start boundary", crossMidnight, at(shLoc, 23, 0), true},
		{"cross after midnight", crossMidnight, at(shLoc, 2, 15), true},
		{"cross end boundary exclusive", crossMidnight, at(shLoc, 7, 0), false},
		{"cross daytime", crossMidnight, at(shLoc, 12, 0), false},
		{"cross via UTC conversion", crossMidnight, at(time.UTC, 16, 0), true},
		{"same day inside", sameDay, at(time.UTC, 13, 30), true},
		{"same day start inclusive", sameDay, at(time.UTC, 13, 0), true},
		{"same day end exclusive", sameDay, at(time.UTC, 14, 30), false},
		{"same day outside", sameDay, at(time.UTC, 15, 0), false},
		{
			"invalid timezone falls back to local",
			&QuietHoursConfig{Enabled: true, Start: "01:00", End: "03:00", Timezone: "Bad/TZ"},
			at(time.Local, 2, 0),
			true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cfg.InQuietHours(tc.now); got != tc.want {
				t.Fatalf("InQuietHours(%v) = %v, want %v", tc.now, got, tc.want)
			}
		})
	}
}

func TestEffectiveProactiveAnniversaryAdvanceDays(t *testing.T) {
	if got := (MemoryConfig{}).EffectiveProactiveAnniversaryAdvanceDays(); got != 3 {
		t.Fatalf("default = %d, want 3", got)
	}
	if got := (MemoryConfig{ProactiveAnniversaryAdvanceDays: -1}).EffectiveProactiveAnniversaryAdvanceDays(); got != 0 {
		t.Fatalf("negative = %d, want 0", got)
	}
	if got := (MemoryConfig{ProactiveAnniversaryAdvanceDays: 7}).EffectiveProactiveAnniversaryAdvanceDays(); got != 7 {
		t.Fatalf("custom = %d, want 7", got)
	}
	if got := (MemoryConfig{ProactiveAnniversaryAdvanceDays: 99}).EffectiveProactiveAnniversaryAdvanceDays(); got != 30 {
		t.Fatalf("capped = %d, want 30", got)
	}
}
