package nlp

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
)

var (
	ErrEmptyInput       = errors.New("nlp: empty input")
	ErrEmptyTitle       = errors.New("nlp: event title is empty")
	ErrInvalidTimeRange = errors.New("nlp: end time must be after start time")
)

type Result struct {
	Event        model.Event
	DateExplicit bool
	TimeExplicit bool
}

type token struct {
	raw    string
	lower  string
	quoted bool
	used   bool
}

func Parse(raw string, now time.Time, loc *time.Location) (Result, error) {
	if loc == nil {
		loc = now.Location()
	}
	if loc == nil {
		loc = time.Local
	}
	tokens := tokenize(strings.TrimSpace(raw))
	if len(tokens) == 0 {
		return Result{}, ErrEmptyInput
	}

	localNow := now.In(loc)
	baseDay := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)

	location := extractLocation(tokens)
	allDay := extractAllDay(tokens)
	dur := extractDuration(tokens)
	day, hasDate := extractDate(tokens, baseDay, loc)
	if !hasDate {
		day = baseDay
	}
	startClock, endClock, hasTime, hasEnd := extractTime(tokens)
	stripConnectors(tokens)

	title := remainingTitle(tokens)
	if title == "" {
		return Result{}, ErrEmptyTitle
	}

	ev, err := buildEvent(
		title, location, day, startClock, endClock, dur, allDay, hasTime, hasEnd, loc,
	)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Event:        ev,
		DateExplicit: hasDate,
		TimeExplicit: hasTime && !allDay,
	}, nil
}

func buildEvent(
	title, location string,
	day time.Time,
	startClock, endClock clockTime,
	dur time.Duration,
	allDay, hasTime, hasEnd bool,
	loc *time.Location,
) (model.Event, error) {
	ev := model.Event{
		Summary:  title,
		Location: location,
		Status:   model.Confirmed,
	}
	if allDay || !hasTime {
		ev.Kind = model.AllDay
		ev.Start = day
		ev.End = day.AddDate(0, 0, 1)
		return ev, nil
	}
	start := time.Date(
		day.Year(), day.Month(), day.Day(),
		startClock.hour, startClock.minute, 0, 0, loc,
	)
	var end time.Time
	switch {
	case hasEnd:
		end = time.Date(
			day.Year(), day.Month(), day.Day(),
			endClock.hour, endClock.minute, 0, 0, loc,
		)
	case dur > 0:
		end = start.Add(dur)
	default:
		end = start.Add(time.Hour)
	}
	if !end.After(start) {
		return model.Event{}, ErrInvalidTimeRange
	}
	ev.Kind = model.Timed
	ev.Start = start
	ev.End = end
	return ev, nil
}

func tokenize(s string) []token {
	var out []token
	var buf strings.Builder
	inQuote := false
	wasQuoted := false
	flush := func() {
		if buf.Len() == 0 {
			return
		}
		raw := buf.String()
		out = append(out, token{raw: raw, lower: strings.ToLower(raw), quoted: wasQuoted})
		buf.Reset()
		wasQuoted = false
	}
	for _, r := range s {
		switch {
		case r == '"':
			inQuote = !inQuote
			wasQuoted = true
		case !inQuote && (r == ' ' || r == '\t'):
			flush()
		default:
			buf.WriteRune(r)
		}
	}
	flush()
	return out
}

func extractLocation(tokens []token) string {
	for i := range tokens {
		if tokens[i].used {
			continue
		}
		if strings.HasPrefix(tokens[i].lower, "loc:") {
			val := strings.TrimSpace(tokens[i].raw[4:])
			tokens[i].used = true
			if val == "" && i+1 < len(tokens) && !tokens[i+1].used {
				val = tokens[i+1].raw
				tokens[i+1].used = true
			}
			return val
		}
		if strings.HasPrefix(tokens[i].raw, "@") && len(tokens[i].raw) > 1 {
			parts := []string{tokens[i].raw[1:]}
			tokens[i].used = true
			if tokens[i].quoted {
				return parts[0]
			}
			for j := i + 1; j < len(tokens); j++ {
				if isLocationStop(tokens[j]) {
					break
				}
				parts = append(parts, tokens[j].raw)
				tokens[j].used = true
			}
			return strings.Join(parts, " ")
		}
	}
	return ""
}

func isLocationStop(t token) bool {
	if t.used || strings.HasPrefix(t.raw, "@") || strings.HasPrefix(t.lower, "loc:") {
		return true
	}
	switch t.lower {
	case "today", "tod", "tomorrow", "tom", "tmrw", "yesterday",
		"next", "this", "in", "on", "at", "from", "to", "for", "all", "all-day":
		return true
	}
	if _, ok := weekdayNames[t.lower]; ok {
		return true
	}
	if _, ok := monthNames[t.lower]; ok {
		return true
	}
	if _, ok := parseClock(t.raw); ok {
		return true
	}
	if _, _, ok := parseTimeRangeToken(t.raw); ok {
		return true
	}
	if _, err := time.Parse("2006-01-02", t.raw); err == nil {
		return true
	}
	return false
}

func extractAllDay(tokens []token) bool {
	for i := range tokens {
		if tokens[i].used {
			continue
		}
		if tokens[i].lower == "all-day" {
			tokens[i].used = true
			return true
		}
		if tokens[i].lower == "all" && i+1 < len(tokens) && !tokens[i+1].used &&
			tokens[i+1].lower == "day" {
			tokens[i].used = true
			tokens[i+1].used = true
			return true
		}
	}
	return false
}

func extractDuration(tokens []token) time.Duration {
	for i := range tokens {
		if tokens[i].used || tokens[i].lower != "for" || i+1 >= len(tokens) {
			continue
		}
		if d, ok := parseCompactDuration(tokens[i+1].raw); ok {
			tokens[i].used = true
			tokens[i+1].used = true
			return d
		}
		if i+2 < len(tokens) && !tokens[i+2].used {
			if d, ok := parseUnitDuration(tokens[i+1].raw, tokens[i+2].raw); ok {
				tokens[i].used = true
				tokens[i+1].used = true
				tokens[i+2].used = true
				return d
			}
		}
	}
	return 0
}

func extractDate(tokens []token, baseDay time.Time, loc *time.Location) (time.Time, bool) {
	if d, ok := extractRelativeDate(tokens, baseDay); ok {
		return d, true
	}
	if d, ok := extractWeekdayDate(tokens, baseDay); ok {
		return d, true
	}
	return extractAbsoluteDate(tokens, baseDay, loc)
}

func extractRelativeDate(tokens []token, baseDay time.Time) (time.Time, bool) {
	for i := range tokens {
		if tokens[i].used {
			continue
		}
		switch tokens[i].lower {
		case "today", "tod":
			tokens[i].used = true
			return baseDay, true
		case "tomorrow", "tom", "tmrw":
			tokens[i].used = true
			return baseDay.AddDate(0, 0, 1), true
		case "yesterday":
			tokens[i].used = true
			return baseDay.AddDate(0, 0, -1), true
		case "in":
			if d, ok := matchInOffset(tokens, i, baseDay); ok {
				return d, true
			}
		}
		if d, ok := matchPlusOffset(tokens, i, baseDay); ok {
			return d, true
		}
	}
	return time.Time{}, false
}

func matchInOffset(tokens []token, i int, baseDay time.Time) (time.Time, bool) {
	if i+2 >= len(tokens) || tokens[i+1].used || tokens[i+2].used {
		return time.Time{}, false
	}
	n, err := strconv.Atoi(tokens[i+1].raw)
	if err != nil || n <= 0 {
		return time.Time{}, false
	}
	unit := strings.TrimRight(tokens[i+2].lower, ",.;")
	var d time.Time
	switch unit {
	case "d", "day", "days":
		d = baseDay.AddDate(0, 0, n)
	case "w", "wk", "wks", "week", "weeks":
		d = baseDay.AddDate(0, 0, n*7)
	case "mo", "month", "months":
		d = baseDay.AddDate(0, n, 0)
	default:
		return time.Time{}, false
	}
	tokens[i].used = true
	tokens[i+1].used = true
	tokens[i+2].used = true
	return d, true
}

func matchPlusOffset(tokens []token, i int, baseDay time.Time) (time.Time, bool) {
	s := tokens[i].lower
	if !strings.HasPrefix(s, "+") || len(s) < 3 {
		return time.Time{}, false
	}
	unit := s[len(s)-1]
	n, err := strconv.Atoi(s[1 : len(s)-1])
	if err != nil || n <= 0 {
		return time.Time{}, false
	}
	switch unit {
	case 'd':
		tokens[i].used = true
		return baseDay.AddDate(0, 0, n), true
	case 'w':
		tokens[i].used = true
		return baseDay.AddDate(0, 0, n*7), true
	default:
		return time.Time{}, false
	}
}

func extractWeekdayDate(tokens []token, baseDay time.Time) (time.Time, bool) {
	for i := range tokens {
		if tokens[i].used {
			continue
		}
		clean := strings.TrimRight(tokens[i].lower, ",.;")
		wd, ok := weekdayNames[clean]
		if !ok {
			continue
		}
		mod := ""
		if i > 0 && !tokens[i-1].used {
			if tokens[i-1].lower == "next" || tokens[i-1].lower == "this" {
				mod = tokens[i-1].lower
				tokens[i-1].used = true
			}
		}
		tokens[i].used = true
		return resolveWeekday(wd, mod, baseDay), true
	}
	return time.Time{}, false
}

func extractAbsoluteDate(tokens []token, baseDay time.Time, loc *time.Location) (time.Time, bool) {
	for i := range tokens {
		if tokens[i].used {
			continue
		}
		raw := strings.TrimRight(tokens[i].raw, ",.;")
		if t, err := time.ParseInLocation("2006-01-02", raw, loc); err == nil {
			tokens[i].used = true
			return t, true
		}
		if d, ok := matchSlashDate(tokens, i, baseDay, loc); ok {
			return d, true
		}
		if d, ok := matchMonthDate(tokens, i, baseDay, loc); ok {
			return d, true
		}
	}
	return time.Time{}, false
}

func matchSlashDate(
	tokens []token,
	i int,
	baseDay time.Time,
	loc *time.Location,
) (time.Time, bool) {
	parts := strings.Split(strings.TrimRight(tokens[i].raw, ",.;"), "/")
	if len(parts) != 2 && len(parts) != 3 {
		return time.Time{}, false
	}
	m, err1 := strconv.Atoi(parts[0])
	d, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || m < 1 || m > 12 || d < 1 || d > 31 {
		return time.Time{}, false
	}
	year := 0
	hasYear := false
	if len(parts) == 3 {
		y, ok := parseYear(parts[2])
		if !ok {
			return time.Time{}, false
		}
		year, hasYear = y, true
	}
	res, ok := resolveMonthDay(time.Month(m), d, year, hasYear, baseDay, loc)
	if !ok {
		return time.Time{}, false
	}
	tokens[i].used = true
	return res, true
}

func matchMonthDate(
	tokens []token,
	i int,
	baseDay time.Time,
	loc *time.Location,
) (time.Time, bool) {
	clean := strings.TrimRight(tokens[i].lower, ",.;")
	month, ok := monthNames[clean]
	if !ok {
		return time.Time{}, false
	}
	if i+1 < len(tokens) && !tokens[i+1].used {
		if day, ok := parseDayNumber(tokens[i+1].raw); ok {
			year, hasYear := 0, false
			if i+2 < len(tokens) && !tokens[i+2].used {
				if y, ok := parseYear(tokens[i+2].raw); ok {
					year, hasYear = y, true
				}
			}
			if res, ok := resolveMonthDay(month, day, year, hasYear, baseDay, loc); ok {
				tokens[i].used = true
				tokens[i+1].used = true
				if hasYear {
					tokens[i+2].used = true
				}
				return res, true
			}
		}
	}
	if i > 0 && !tokens[i-1].used {
		if day, ok := parseDayNumber(tokens[i-1].raw); ok {
			year, hasYear := 0, false
			if i+1 < len(tokens) && !tokens[i+1].used {
				if y, ok := parseYear(tokens[i+1].raw); ok {
					year, hasYear = y, true
				}
			}
			if res, ok := resolveMonthDay(month, day, year, hasYear, baseDay, loc); ok {
				tokens[i-1].used = true
				tokens[i].used = true
				if hasYear {
					tokens[i+1].used = true
				}
				return res, true
			}
		}
	}
	return time.Time{}, false
}

func extractTime(tokens []token) (clockTime, clockTime, bool, bool) {
	for i := range tokens {
		if tokens[i].used {
			continue
		}
		if s, e, ok := parseTimeRangeToken(tokens[i].raw); ok {
			tokens[i].used = true
			return s, e, true, true
		}
	}
	for i := range tokens {
		if tokens[i].used {
			continue
		}
		s, ok := parseClock(tokens[i].raw)
		if !ok {
			continue
		}
		tokens[i].used = true
		if i+2 < len(tokens) && !tokens[i+1].used && !tokens[i+2].used &&
			(tokens[i+1].lower == "to" || tokens[i+1].lower == "-") {
			if e, ok := parseClock(tokens[i+2].raw); ok {
				tokens[i+1].used = true
				tokens[i+2].used = true
				return s, e, true, true
			}
		}
		return s, clockTime{}, true, false
	}
	return clockTime{}, clockTime{}, false, false
}

func stripConnectors(tokens []token) {
	for i := range tokens {
		if tokens[i].used {
			continue
		}
		switch tokens[i].lower {
		case "at", "on", "from":
			if i+1 < len(tokens) && tokens[i+1].used {
				tokens[i].used = true
			}
		}
	}
}

func remainingTitle(tokens []token) string {
	var parts []string
	for _, t := range tokens {
		if !t.used {
			parts = append(parts, t.raw)
		}
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}
