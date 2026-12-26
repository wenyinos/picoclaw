package config

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// QuietHoursConfig defines a daily local-time window during which proactive
// heartbeat checks and outreach are suppressed.
type QuietHoursConfig struct {
	Enabled  bool   `json:"enabled"`
	Start    string `json:"start,omitempty"`    // HH:MM (00:00-23:59)
	End      string `json:"end,omitempty"`      // HH:MM (00:00-23:59)
	Timezone string `json:"timezone,omitempty"` // IANA timezone; empty means time.Local
}

// Validate checks HH:MM bounds and IANA timezone when enabled or when any
// field is populated.
func (c *QuietHoursConfig) Validate() error {
	if c == nil {
		return nil
	}
	start := strings.TrimSpace(c.Start)
	end := strings.TrimSpace(c.End)
	tz := strings.TrimSpace(c.Timezone)

	if !c.Enabled && start == "" && end == "" && tz == "" {
		return nil
	}
	if start == "" || end == "" {
		if c.Enabled {
			return fmt.Errorf("heartbeat.quiet_hours start and end are required when enabled")
		}
		if start != "" {
			if _, err := parseClockMinutes(start); err != nil {
				return fmt.Errorf("heartbeat.quiet_hours.start %q is invalid: %w", c.Start, err)
			}
		}
		if end != "" {
			if _, err := parseClockMinutes(end); err != nil {
				return fmt.Errorf("heartbeat.quiet_hours.end %q is invalid: %w", c.End, err)
			}
		}
	} else {
		if _, err := parseClockMinutes(start); err != nil {
			return fmt.Errorf("heartbeat.quiet_hours.start %q is invalid: %w", c.Start, err)
		}
		if _, err := parseClockMinutes(end); err != nil {
			return fmt.Errorf("heartbeat.quiet_hours.end %q is invalid: %w", c.End, err)
		}
	}
	if tz != "" {
		if _, err := time.LoadLocation(tz); err != nil {
			return fmt.Errorf("heartbeat.quiet_hours.timezone %q is invalid: %w", c.Timezone, err)
		}
	}
	return nil
}

// InQuietHours reports whether now falls inside the configured quiet window.
// Cross-midnight windows (start > end) match cur >= start || cur < end.
// Disabled, nil, invalid, or zero-width (start == end) windows return false.
// An invalid timezone falls back safely to time.Local.
func (c *QuietHoursConfig) InQuietHours(now time.Time) bool {
	if c == nil || !c.Enabled {
		return false
	}
	startMin, err := parseClockMinutes(c.Start)
	if err != nil {
		return false
	}
	endMin, err := parseClockMinutes(c.End)
	if err != nil {
		return false
	}
	if startMin == endMin {
		return false
	}

	loc := time.Local
	if tz := strings.TrimSpace(c.Timezone); tz != "" {
		if loaded, loadErr := time.LoadLocation(tz); loadErr == nil {
			loc = loaded
		}
	}
	local := now.In(loc)
	curMin := local.Hour()*60 + local.Minute()
	if startMin > endMin {
		return curMin >= startMin || curMin < endMin
	}
	return curMin >= startMin && curMin < endMin
}

func parseClockMinutes(raw string) (int, error) {
	s := strings.TrimSpace(raw)
	if len(s) != 5 || s[2] != ':' {
		return 0, fmt.Errorf("expected HH:MM format")
	}
	hour, err := strconv.Atoi(s[:2])
	if err != nil || hour < 0 || hour > 23 {
		return 0, fmt.Errorf("hour must be 00-23")
	}
	minute, err := strconv.Atoi(s[3:])
	if err != nil || minute < 0 || minute > 59 {
		return 0, fmt.Errorf("minute must be 00-59")
	}
	return hour*60 + minute, nil
}
