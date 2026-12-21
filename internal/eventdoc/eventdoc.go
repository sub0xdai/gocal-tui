package eventdoc

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
)

var ErrInvalidDoc = errors.New("eventdoc: invalid event document")

func Encode(ev model.Event, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "summary: %s\n", singleLine(ev.Summary))
	switch ev.Kind {
	case model.Unscheduled:
		b.WriteString("date:\n")
		b.WriteString("start:\n")
		b.WriteString("end:\n")
		b.WriteString("all_day: false\n")
	case model.AllDay:
		start := ev.Start.In(loc)
		end := ev.End.In(loc)
		fmt.Fprintf(&b, "date: %s\n", start.Format("2006-01-02"))
		b.WriteString("all_day: true\n")
		endDay := end
		if end.After(start) {
			endDay = end.AddDate(0, 0, -1)
		}
		if endDay.Format("2006-01-02") != start.Format("2006-01-02") {
			fmt.Fprintf(&b, "end_date: %s\n", endDay.Format("2006-01-02"))
		}
	default:
		start := ev.Start.In(loc)
		end := ev.End.In(loc)
		fmt.Fprintf(&b, "date: %s\n", start.Format("2006-01-02"))
		fmt.Fprintf(&b, "start: %s\n", start.Format("15:04"))
		fmt.Fprintf(&b, "end: %s\n", end.Format("15:04"))
		if end.Format("2006-01-02") != start.Format("2006-01-02") {
			fmt.Fprintf(&b, "end_date: %s\n", end.Format("2006-01-02"))
		}
		b.WriteString("all_day: false\n")
	}
	fmt.Fprintf(&b, "done: %t\n", ev.Done)
	fmt.Fprintf(&b, "location: %s\n", singleLine(ev.Location))
	fmt.Fprintf(&b, "priority: %s\n", ev.Priority.Label())
	fmt.Fprintf(&b, "tags: %s\n", strings.Join(ev.Tags, ", "))
	if len(ev.Recurrence) > 0 {
		fmt.Fprintf(&b, "recurrence: %s\n", strings.Join(ev.Recurrence, " | "))
	}
	b.WriteString("---\n")
	body := strings.TrimRight(ev.Description, "\r\n")
	if body != "" {
		b.WriteString("\n")
		b.WriteString(body)
		b.WriteString("\n")
	}
	return b.String()
}

func Decode(prev model.Event, raw string, loc *time.Location) (model.Event, error) {
	if loc == nil {
		loc = time.Local
	}
	fields, body, err := splitFrontmatter(raw)
	if err != nil {
		return model.Event{}, err
	}
	summary := strings.TrimSpace(fields["summary"])
	if summary == "" {
		return model.Event{}, fmt.Errorf("%w: summary is required", ErrInvalidDoc)
	}
	kind, start, end, err := parseSchedule(fields, loc)
	if err != nil {
		return model.Event{}, err
	}
	done, err := parseBoolField("done", fields["done"])
	if err != nil {
		return model.Event{}, err
	}
	prio, err := parsePriority(fields["priority"])
	if err != nil {
		return model.Event{}, err
	}
	out := prev
	out.Summary = summary
	out.Kind = kind
	out.Start = start
	out.End = end
	out.Done = done
	out.Location = strings.TrimSpace(fields["location"])
	out.Priority = prio
	out.Tags = parseTags(fields["tags"])
	out.Recurrence = parseRecurrence(fields["recurrence"])
	out.Description = body
	return out, nil
}

func parseRecurrence(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, "|")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func EqualEditable(a, b model.Event) bool {
	return a.Summary == b.Summary &&
		a.Description == b.Description &&
		a.Location == b.Location &&
		a.Kind == b.Kind &&
		a.Done == b.Done &&
		a.Start.Equal(b.Start) &&
		a.End.Equal(b.End) &&
		a.Priority == b.Priority &&
		slices.Equal(a.Tags, b.Tags) &&
		slices.Equal(a.Recurrence, b.Recurrence)
}

func splitFrontmatter(raw string) (map[string]string, string, error) {
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.HasPrefix(norm, "---\n") {
		return nil, "", fmt.Errorf("%w: missing opening --- frontmatter", ErrInvalidDoc)
	}
	rest := norm[4:]
	lines := strings.Split(rest, "\n")
	closeIdx := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "---" {
			closeIdx = i
			break
		}
	}
	if closeIdx < 0 {
		return nil, "", fmt.Errorf("%w: missing closing --- frontmatter", ErrInvalidDoc)
	}
	fields := make(map[string]string, closeIdx)
	for _, line := range lines[:closeIdx] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			return nil, "", fmt.Errorf("%w: malformed line %q", ErrInvalidDoc, line)
		}
		fields[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
	}
	bodyLines := lines[closeIdx+1:]
	if len(bodyLines) > 0 && bodyLines[0] == "" {
		bodyLines = bodyLines[1:]
	}
	body := strings.TrimRight(strings.Join(bodyLines, "\n"), "\r\n")
	return fields, body, nil
}

func parseSchedule(
	fields map[string]string,
	loc *time.Location,
) (model.Kind, time.Time, time.Time, error) {
	dayStr := strings.TrimSpace(fields["date"])
	startStr := strings.TrimSpace(fields["start"])
	endStr := strings.TrimSpace(fields["end"])
	allDay, err := parseBoolField("all_day", fields["all_day"])
	if err != nil {
		return "", time.Time{}, time.Time{}, err
	}
	if dayStr == "" {
		if startStr != "" || endStr != "" || allDay {
			return "", time.Time{}, time.Time{}, fmt.Errorf(
				"%w: date is required when scheduled", ErrInvalidDoc,
			)
		}
		return model.Unscheduled, time.Time{}, time.Time{}, nil
	}
	day, err := time.ParseInLocation("2006-01-02", dayStr, loc)
	if err != nil {
		return "", time.Time{}, time.Time{}, fmt.Errorf("%w: invalid date %q", ErrInvalidDoc, dayStr)
	}
	endDay := day
	if endDateStr := strings.TrimSpace(fields["end_date"]); endDateStr != "" {
		parsedEnd, err := time.ParseInLocation("2006-01-02", endDateStr, loc)
		if err != nil {
			return "", time.Time{}, time.Time{}, fmt.Errorf(
				"%w: invalid end_date %q", ErrInvalidDoc, endDateStr,
			)
		}
		endDay = parsedEnd
	}
	if allDay || (startStr == "" && endStr == "") {
		if endDay.Before(day) {
			return "", time.Time{}, time.Time{}, fmt.Errorf(
				"%w: end_date before date", ErrInvalidDoc,
			)
		}
		return model.AllDay, day, endDay.AddDate(0, 0, 1), nil
	}
	sh, sm, err := parseClock(startStr)
	if err != nil {
		return "", time.Time{}, time.Time{}, fmt.Errorf("%w: invalid start time", ErrInvalidDoc)
	}
	eh, em, err := parseClock(endStr)
	if err != nil {
		return "", time.Time{}, time.Time{}, fmt.Errorf("%w: invalid end time", ErrInvalidDoc)
	}
	start := time.Date(day.Year(), day.Month(), day.Day(), sh, sm, 0, 0, loc)
	end := time.Date(endDay.Year(), endDay.Month(), endDay.Day(), eh, em, 0, 0, loc)
	if !end.After(start) {
		return "", time.Time{}, time.Time{}, fmt.Errorf(
			"%w: end must be after start", ErrInvalidDoc,
		)
	}
	return model.Timed, start, end, nil
}

func parseClock(raw string) (int, int, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(raw))
	if err != nil {
		return 0, 0, err
	}
	return t.Hour(), t.Minute(), nil
}

func parseBoolField(name, raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "false", "no", "0":
		return false, nil
	case "true", "yes", "1":
		return true, nil
	default:
		return false, fmt.Errorf("%w: invalid %s %q", ErrInvalidDoc, name, raw)
	}
}

func parsePriority(raw string) (model.Priority, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "", "NONE", "0":
		return model.PriorityNone, nil
	case "A", "(A)", "P1", "1", "HIGH":
		return model.PriorityHigh, nil
	case "B", "(B)", "P2", "2", "MED", "MEDIUM":
		return model.PriorityMed, nil
	case "C", "(C)", "P3", "3", "LOW":
		return model.PriorityLow, nil
	default:
		return model.PriorityNone, fmt.Errorf("%w: invalid priority %q", ErrInvalidDoc, raw)
	}
}

func parseTags(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	seen := make(map[string]bool, len(parts))
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		tag := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(p), "#"))
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		out = append(out, tag)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func singleLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
