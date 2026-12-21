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
	Event              model.Event
	DateExplicit       bool
	TimeExplicit       bool
	AllDayExplicit     bool
	RecurrenceExplicit bool
}

type token struct {
	raw    string
	lower  string
	quoted bool
	used   bool
}

func Parse(raw string, now time.Time, loc *time.Location) (Result, error) {
	return ParseWithDefaultDate(raw, now, now, loc)
}

func ParseWithDefaultDate(
	raw string,
	now, defaultDay time.Time,
	loc *time.Location,
) (Result, error) {
	if loc == nil {
		loc = now.Location()
	}
	if loc == nil {
		loc = time.Local
	}
	mainRaw, description := splitDescription(strings.TrimSpace(raw))
	tokens := tokenize(mainRaw)
	if len(tokens) == 0 {
		return Result{}, ErrEmptyInput
	}

	localNow := now.In(loc)
	baseDay := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)
	if defaultDay.IsZero() {
		defaultDay = now
	}
	localDef := defaultDay.In(loc)
	fallbackDay := time.Date(localDef.Year(), localDef.Month(), localDef.Day(), 0, 0, 0, 0, loc)

	location := extractLocation(tokens)
	priority := extractPriority(tokens)
	allDay := extractAllDay(tokens)
	dur := extractDuration(tokens)
	recurrence, recDay, hasRecDay := extractRecurrence(tokens, baseDay, loc)
	day, hasDate := extractDate(tokens, baseDay, loc)
	if !hasDate {
		if hasRecDay {
			day = recDay
		} else {
			day = fallbackDay
		}
	}
	tags := extractTags(tokens)
	startClock, endClock, hasTime, hasEnd := extractTime(tokens)
	stripConnectors(tokens)

	title := remainingTitle(tokens)
	if title == "" {
		return Result{}, ErrEmptyTitle
	}

	ev, err := buildEvent(
		title, location, description, priority, tags, recurrence,
		day, startClock, endClock, dur, allDay, hasTime, hasEnd, loc,
	)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Event:              ev,
		DateExplicit:       hasDate,
		TimeExplicit:       hasTime && !allDay,
		AllDayExplicit:     allDay,
		RecurrenceExplicit: len(recurrence) > 0,
	}, nil
}

func ParseItem(raw string, now, defaultDay time.Time, loc *time.Location) (Result, error) {
	res, err := ParseWithDefaultDate(raw, now, defaultDay, loc)
	if err != nil {
		return Result{}, err
	}
	if !res.DateExplicit && !res.TimeExplicit && !res.AllDayExplicit && !res.RecurrenceExplicit {
		res.Event.Kind = model.Unscheduled
		res.Event.Start = time.Time{}
		res.Event.End = time.Time{}
	}
	return res, nil
}

func Format(ev model.Event, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	parts := make([]string, 0, 5)
	if title := strings.TrimSpace(ev.Summary); title != "" {
		parts = append(parts, title)
	}
	start := ev.Start.In(loc)
	if !ev.Start.IsZero() {
		parts = append(parts, start.Format("2006-01-02"))
		if ev.Kind == model.AllDay {
			parts = append(parts, "all-day")
		} else {
			end := ev.End.In(loc)
			parts = append(parts, start.Format("15:04")+"-"+end.Format("15:04"))
		}
	}
	if rec := FormatRecurrence(ev.Recurrence); rec != "" {
		parts = append(parts, rec)
	}
	if location := strings.TrimSpace(ev.Location); location != "" {
		if strings.ContainsAny(location, " \t") {
			parts = append(parts, `@"`+strings.ReplaceAll(location, `"`, `'`)+`"`)
		} else {
			parts = append(parts, "@"+location)
		}
	}
	if ev.Priority >= model.PriorityHigh && ev.Priority <= model.PriorityLow {
		parts = append(parts, "("+ev.Priority.Label()+")")
	}
	for _, t := range ev.Tags {
		if s := strings.TrimSpace(strings.ToLower(t)); s != "" {
			parts = append(parts, "#"+s)
		}
	}
	if desc := strings.TrimSpace(ev.Description); desc != "" {
		oneLine := strings.Join(strings.Fields(desc), " ")
		parts = append(parts, "//", oneLine)
	}
	return strings.Join(parts, " ")
}

func splitDescription(s string) (string, string) {
	if idx := strings.Index(s, " //"); idx >= 0 {
		return strings.TrimSpace(s[:idx]), strings.TrimSpace(s[idx+3:])
	}
	if strings.HasPrefix(s, "//") {
		return "", strings.TrimSpace(s[2:])
	}
	return s, ""
}

func buildEvent(
	title, location, description string,
	priority model.Priority,
	tags, recurrence []string,
	day time.Time,
	startClock, endClock clockTime,
	dur time.Duration,
	allDay, hasTime, hasEnd bool,
	loc *time.Location,
) (model.Event, error) {
	ev := model.Event{
		Summary:     title,
		Location:    location,
		Description: description,
		Priority:    priority,
		Tags:        tags,
		Recurrence:  recurrence,
		Status:      model.Confirmed,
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
	if t.used ||
		strings.HasPrefix(t.raw, "@") ||
		strings.HasPrefix(t.raw, "#") ||
		strings.HasPrefix(t.raw, "+") ||
		strings.HasPrefix(t.lower, "due:") ||
		strings.HasPrefix(t.lower, "loc:") {
		return true
	}
	if _, ok := parsePriorityToken(t.lower); ok {
		return true
	}
	switch t.lower {
	case "today", "tod", "tomorrow", "tom", "tmrw", "yesterday",
		"next", "this", "in", "on", "at", "from", "to", "for", "all", "all-day",
		"every", "daily", "weekly", "monthly", "yearly", "annually", "weekdays", "until":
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

func extractPriority(tokens []token) model.Priority {
	for i := range tokens {
		if tokens[i].used || tokens[i].quoted {
			continue
		}
		if p, ok := parsePriorityToken(tokens[i].lower); ok {
			tokens[i].used = true
			return p
		}
	}
	return model.PriorityNone
}

func parsePriorityToken(s string) (model.Priority, bool) {
	switch strings.TrimRight(s, ",.;") {
	case "(a)", "p1", "!1":
		return model.PriorityHigh, true
	case "(b)", "p2", "!2":
		return model.PriorityMed, true
	case "(c)", "p3", "!3":
		return model.PriorityLow, true
	default:
		return model.PriorityNone, false
	}
}

func extractTags(tokens []token) []string {
	var tags []string
	seen := make(map[string]struct{})
	for i := range tokens {
		if tokens[i].used || tokens[i].quoted {
			continue
		}
		if (!strings.HasPrefix(tokens[i].raw, "#") && !strings.HasPrefix(tokens[i].raw, "+")) ||
			len(tokens[i].raw) < 2 {
			continue
		}
		tag := strings.ToLower(strings.TrimRight(tokens[i].raw[1:], ",.;"))
		if tag == "" {
			continue
		}
		tokens[i].used = true
		if _, dup := seen[tag]; !dup {
			seen[tag] = struct{}{}
			tags = append(tags, tag)
		}
	}
	return tags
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
	if d, ok := extractDueDate(tokens, baseDay, loc); ok {
		return d, true
	}
	if d, ok := extractRelativeDate(tokens, baseDay); ok {
		return d, true
	}
	if d, ok := extractWeekdayDate(tokens, baseDay); ok {
		return d, true
	}
	return extractAbsoluteDate(tokens, baseDay, loc)
}

func extractDueDate(tokens []token, baseDay time.Time, loc *time.Location) (time.Time, bool) {
	for i := range tokens {
		if tokens[i].used || !strings.HasPrefix(tokens[i].lower, "due:") {
			continue
		}
		val := strings.TrimRight(tokens[i].lower[4:], ",.;")
		if val == "" {
			continue
		}
		if t, err := time.ParseInLocation("2006-01-02", val, loc); err == nil {
			tokens[i].used = true
			return t, true
		}
		switch val {
		case "today", "tod":
			tokens[i].used = true
			return baseDay, true
		case "tomorrow", "tom", "tmrw":
			tokens[i].used = true
			return baseDay.AddDate(0, 0, 1), true
		case "yesterday":
			tokens[i].used = true
			return baseDay.AddDate(0, 0, -1), true
		}
		if wd, ok := weekdayNames[val]; ok {
			tokens[i].used = true
			return resolveWeekday(wd, "", baseDay), true
		}
	}
	return time.Time{}, false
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
