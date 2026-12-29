package alerts

import (
	"strings"
	"time"
)

// IsCalendarActive checks whether at (in UTC) falls inside any VEVENT window in a minimal
// iCalendar payload supporting DTSTART, DTEND, and optional RRULE FREQ=DAILY|WEEKLY (BYDAY).
// An empty icalData string always returns true (unrestricted schedule).
func IsCalendarActive(icalData string, at time.Time) bool {
	icalData = strings.TrimSpace(icalData)
	if icalData == "" {
		return true
	}
	now := at.UTC()
	lines := strings.Split(strings.ReplaceAll(icalData, "\r\n", "\n"), "\n")

	var (
		inEvent bool
		start   time.Time
		end     time.Time
		freq    string
		byDays  map[time.Weekday]bool
	)

	reset := func() {
		start = time.Time{}
		end = time.Time{}
		freq = ""
		byDays = nil
	}

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		switch line {
		case "BEGIN:VEVENT":
			inEvent = true
			reset()
			continue
		case "END:VEVENT":
			if inEvent && eventMatches(start, end, freq, byDays, now) {
				return true
			}
			inEvent = false
			reset()
			continue
		}
		if !inEvent {
			continue
		}
		if strings.HasPrefix(line, "DTSTART") {
			if idx := strings.IndexByte(line, ':'); idx >= 0 {
				if t, ok := parseICalTime(line[idx+1:]); ok {
					start = t
				}
			}
		} else if strings.HasPrefix(line, "DTEND") {
			if idx := strings.IndexByte(line, ':'); idx >= 0 {
				if t, ok := parseICalTime(line[idx+1:]); ok {
					end = t
				}
			}
		} else if strings.HasPrefix(line, "RRULE:") {
			for _, part := range strings.Split(strings.TrimPrefix(line, "RRULE:"), ";") {
				kv := strings.SplitN(part, "=", 2)
				if len(kv) != 2 {
					continue
				}
				switch strings.ToUpper(kv[0]) {
				case "FREQ":
					freq = strings.ToUpper(kv[1])
				case "BYDAY":
					byDays = make(map[time.Weekday]bool)
					for _, d := range strings.Split(kv[1], ",") {
						if wd, ok := parseICalWeekday(strings.TrimSpace(d)); ok {
							byDays[wd] = true
						}
					}
				}
			}
		}
	}
	return false
}

func eventMatches(start, end time.Time, freq string, byDays map[time.Weekday]bool, now time.Time) bool {
	if start.IsZero() || end.IsZero() || !end.After(start) {
		return false
	}
	if freq == "" {
		return !now.Before(start) && now.Before(end)
	}
	if now.Before(start) {
		return false
	}
	dur := end.Sub(start)
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), start.Hour(), start.Minute(), start.Second(), 0, time.UTC)
	for _, base := range []time.Time{todayStart, todayStart.AddDate(0, 0, -1)} {
		if base.Before(start) {
			continue
		}
		if freq == "WEEKLY" && len(byDays) > 0 && !byDays[base.Weekday()] {
			continue
		}
		if !now.Before(base) && now.Before(base.Add(dur)) {
			return true
		}
	}
	return false
}

func parseICalTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	for _, layout := range []string{"20060102T150405Z", "20060102T150405", "20060102"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func parseICalWeekday(code string) (time.Weekday, bool) {
	switch strings.ToUpper(code) {
	case "SU":
		return time.Sunday, true
	case "MO":
		return time.Monday, true
	case "TU":
		return time.Tuesday, true
	case "WE":
		return time.Wednesday, true
	case "TH":
		return time.Thursday, true
	case "FR":
		return time.Friday, true
	case "SA":
		return time.Saturday, true
	default:
		return 0, false
	}
}
