package nlp

import (
	"strconv"
	"strings"
	"time"
)

type clockTime struct {
	hour     int
	minute   int
	hasMerid bool
	isPM     bool
}

var monthNames = map[string]time.Month{
	"jan": time.January, "january": time.January,
	"feb": time.February, "february": time.February,
	"mar": time.March, "march": time.March,
	"apr": time.April, "april": time.April,
	"may": time.May,
	"jun": time.June, "june": time.June,
	"jul": time.July, "july": time.July,
	"aug": time.August, "august": time.August,
	"sep": time.September, "sept": time.September, "september": time.September,
	"oct": time.October, "october": time.October,
	"nov": time.November, "november": time.November,
	"dec": time.December, "december": time.December,
}

var weekdayNames = map[string]time.Weekday{
	"sun": time.Sunday, "sunday": time.Sunday,
	"mon": time.Monday, "monday": time.Monday,
	"tue": time.Tuesday, "tues": time.Tuesday, "tuesday": time.Tuesday,
	"wed": time.Wednesday, "wednesday": time.Wednesday,
	"thu": time.Thursday, "thur": time.Thursday, "thurs": time.Thursday,
	"thursday": time.Thursday,
	"fri":      time.Friday, "friday": time.Friday,
	"sat": time.Saturday, "saturday": time.Saturday,
}

func parseClock(raw string) (clockTime, bool) {
	s := strings.ToLower(strings.TrimRight(raw, ",.;"))
	switch s {
	case "noon":
		return clockTime{hour: 12, minute: 0, hasMerid: true, isPM: true}, true
	case "midnight":
		return clockTime{hour: 0, minute: 0, hasMerid: true, isPM: false}, true
	}
	hasMerid := false
	isPM := false
	if strings.HasSuffix(s, "am") {
		hasMerid = true
		s = strings.TrimSuffix(s, "am")
	} else if strings.HasSuffix(s, "pm") {
		hasMerid = true
		isPM = true
		s = strings.TrimSuffix(s, "pm")
	}
	if s == "" {
		return clockTime{}, false
	}
	if strings.Contains(s, ":") {
		parts := strings.Split(s, ":")
		if len(parts) != 2 || len(parts[1]) != 2 {
			return clockTime{}, false
		}
		h, err1 := strconv.Atoi(parts[0])
		m, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil || m < 0 || m > 59 {
			return clockTime{}, false
		}
		return normalizeClock(h, m, hasMerid, isPM)
	}
	if !hasMerid {
		return clockTime{}, false
	}
	h, err := strconv.Atoi(s)
	if err != nil {
		return clockTime{}, false
	}
	return normalizeClock(h, 0, true, isPM)
}

func normalizeClock(h, m int, hasMerid, isPM bool) (clockTime, bool) {
	if hasMerid {
		if h < 1 || h > 12 {
			return clockTime{}, false
		}
		if isPM && h != 12 {
			h += 12
		}
		if !isPM && h == 12 {
			h = 0
		}
		return clockTime{hour: h, minute: m, hasMerid: true, isPM: isPM}, true
	}
	if h < 0 || h > 23 {
		return clockTime{}, false
	}
	return clockTime{hour: h, minute: m}, true
}

func parseTimeRangeToken(raw string) (clockTime, clockTime, bool) {
	s := strings.ToLower(strings.TrimRight(raw, ",.;"))
	idx := strings.IndexByte(s, '-')
	if idx <= 0 || idx >= len(s)-1 {
		return clockTime{}, clockTime{}, false
	}
	left, right := s[:idx], s[idx+1:]
	end, ok := parseClock(right)
	if !ok {
		return clockTime{}, clockTime{}, false
	}
	start, ok := parseClock(left)
	if !ok && end.hasMerid {
		merid := "am"
		if end.isPM {
			merid = "pm"
		}
		start, ok = parseClock(left + merid)
	}
	if !ok {
		return clockTime{}, clockTime{}, false
	}
	return start, end, true
}

func parseCompactDuration(raw string) (time.Duration, bool) {
	s := strings.ToLower(strings.TrimRight(raw, ",.;"))
	if s == "" {
		return 0, false
	}
	if strings.HasSuffix(s, "mins") {
		s = strings.TrimSuffix(s, "mins") + "m"
	} else if strings.HasSuffix(s, "min") {
		s = strings.TrimSuffix(s, "min") + "m"
	} else if strings.HasSuffix(s, "hrs") {
		s = strings.TrimSuffix(s, "hrs") + "h"
	} else if strings.HasSuffix(s, "hr") {
		s = strings.TrimSuffix(s, "hr") + "h"
	}
	if !strings.ContainsAny(s, "hm") {
		return 0, false
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, false
	}
	return d, true
}

func parseUnitDuration(numRaw, unitRaw string) (time.Duration, bool) {
	n, err := strconv.Atoi(numRaw)
	if err != nil || n <= 0 {
		return 0, false
	}
	switch strings.ToLower(strings.TrimRight(unitRaw, ",.;")) {
	case "m", "min", "mins", "minute", "minutes":
		return time.Duration(n) * time.Minute, true
	case "h", "hr", "hrs", "hour", "hours":
		return time.Duration(n) * time.Hour, true
	default:
		return 0, false
	}
}

func parseDayNumber(raw string) (int, bool) {
	s := strings.ToLower(strings.TrimRight(raw, ",.;"))
	for _, suf := range []string{"st", "nd", "rd", "th"} {
		if strings.HasSuffix(s, suf) {
			s = strings.TrimSuffix(s, suf)
			break
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 31 {
		return 0, false
	}
	return n, true
}

func parseYear(raw string) (int, bool) {
	s := strings.TrimRight(raw, ",.;")
	if len(s) != 4 {
		return 0, false
	}
	y, err := strconv.Atoi(s)
	if err != nil || y < 1970 || y > 2100 {
		return 0, false
	}
	return y, true
}

func resolveMonthDay(
	month time.Month,
	day, year int,
	hasYear bool,
	baseDay time.Time,
	loc *time.Location,
) (time.Time, bool) {
	if !hasYear {
		year = baseDay.Year()
	}
	cand := time.Date(year, month, day, 0, 0, 0, 0, loc)
	if cand.Month() != month || cand.Day() != day {
		return time.Time{}, false
	}
	if !hasYear && cand.Before(baseDay) {
		cand = time.Date(year+1, month, day, 0, 0, 0, 0, loc)
	}
	return cand, true
}

func resolveWeekday(target time.Weekday, modifier string, baseDay time.Time) time.Time {
	days := (int(target) - int(baseDay.Weekday()) + 7) % 7
	switch modifier {
	case "this":
		return baseDay.AddDate(0, 0, days)
	case "next":
		if days == 0 {
			days = 7
		}
		return baseDay.AddDate(0, 0, days)
	default:
		if days == 0 {
			days = 7
		}
		return baseDay.AddDate(0, 0, days)
	}
}
