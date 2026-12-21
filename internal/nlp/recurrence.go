package nlp

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

var weekdayToRRule = map[time.Weekday]string{
	time.Sunday:    "SU",
	time.Monday:    "MO",
	time.Tuesday:   "TU",
	time.Wednesday: "WE",
	time.Thursday:  "TH",
	time.Friday:    "FR",
	time.Saturday:  "SA",
}

var rruleToShortDay = map[string]string{
	"SU": "sun",
	"MO": "mon",
	"TU": "tue",
	"WE": "wed",
	"TH": "thu",
	"FR": "fri",
	"SA": "sat",
}

func extractRecurrence(
	tokens []token,
	baseDay time.Time,
	loc *time.Location,
) ([]string, time.Time, bool) {
	rule, impliedDay, hasDay := matchRecurrenceBase(tokens, baseDay)
	if rule == "" {
		return nil, time.Time{}, false
	}
	if until := extractUntilDate(tokens, loc); !until.IsZero() {
		rule += ";UNTIL=" + until.Format("20060102") + "T235959Z"
	}
	return []string{"RRULE:" + rule}, impliedDay, hasDay
}

func matchRecurrenceBase(tokens []token, baseDay time.Time) (string, time.Time, bool) {
	for i := range tokens {
		if tokens[i].used || tokens[i].quoted {
			continue
		}
		clean := strings.TrimRight(tokens[i].lower, ",.;")
		if rule, ok := singleWordRecurrence(clean); ok {
			tokens[i].used = true
			return rule, time.Time{}, false
		}
		if clean == "every" && i+1 < len(tokens) && !tokens[i+1].used {
			if rule, day, hasDay, consumed := matchEveryRecurrence(tokens, i, baseDay); consumed > 0 {
				for k := 0; k < consumed; k++ {
					tokens[i+k].used = true
				}
				return rule, day, hasDay
			}
		}
	}
	return "", time.Time{}, false
}

func singleWordRecurrence(word string) (string, bool) {
	switch word {
	case "daily":
		return "FREQ=DAILY", true
	case "weekdays":
		return "FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR", true
	case "weekly":
		return "FREQ=WEEKLY", true
	case "monthly":
		return "FREQ=MONTHLY", true
	case "yearly", "annually":
		return "FREQ=YEARLY", true
	default:
		return "", false
	}
}

func matchEveryRecurrence(
	tokens []token,
	i int,
	baseDay time.Time,
) (string, time.Time, bool, int) {
	next := strings.TrimRight(tokens[i+1].lower, ",.;")
	switch next {
	case "day":
		return "FREQ=DAILY", time.Time{}, false, 2
	case "weekday", "weekdays":
		return "FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR", time.Time{}, false, 2
	case "week":
		return "FREQ=WEEKLY", time.Time{}, false, 2
	case "month":
		return "FREQ=MONTHLY", time.Time{}, false, 2
	case "year":
		return "FREQ=YEARLY", time.Time{}, false, 2
	}
	if i+2 < len(tokens) && !tokens[i+2].used {
		if n, err := strconv.Atoi(next); err == nil && n > 0 {
			unit := strings.TrimRight(tokens[i+2].lower, ",.;")
			if freq, ok := intervalFreq(unit); ok {
				if n == 1 {
					return "FREQ=" + freq, time.Time{}, false, 3
				}
				return fmt.Sprintf("FREQ=%s;INTERVAL=%d", freq, n), time.Time{}, false, 3
			}
		}
	}
	if codes, firstDay, ok := parseWeekdayList(tokens[i+1].lower, baseDay); ok {
		return "FREQ=WEEKLY;BYDAY=" + strings.Join(codes, ","), firstDay, true, 2
	}
	return "", time.Time{}, false, 0
}

func intervalFreq(unit string) (string, bool) {
	switch unit {
	case "d", "day", "days":
		return "DAILY", true
	case "w", "wk", "wks", "week", "weeks":
		return "WEEKLY", true
	case "mo", "month", "months":
		return "MONTHLY", true
	case "y", "yr", "yrs", "year", "years":
		return "YEARLY", true
	default:
		return "", false
	}
}

func parseWeekdayList(raw string, baseDay time.Time) ([]string, time.Time, bool) {
	trimmed := strings.TrimRight(raw, ",.;")
	parts := strings.Split(trimmed, ",")
	if len(parts) == 0 {
		return nil, time.Time{}, false
	}
	codes := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	var firstDay time.Time
	for _, p := range parts {
		wd, ok := weekdayNames[strings.TrimSpace(p)]
		if !ok {
			return nil, time.Time{}, false
		}
		code := weekdayToRRule[wd]
		if _, dup := seen[code]; dup {
			continue
		}
		seen[code] = struct{}{}
		codes = append(codes, code)
		cand := resolveWeekday(wd, "this", baseDay)
		if firstDay.IsZero() || cand.Before(firstDay) {
			firstDay = cand
		}
	}
	if len(codes) == 0 {
		return nil, time.Time{}, false
	}
	return codes, firstDay, true
}

func extractUntilDate(tokens []token, loc *time.Location) time.Time {
	for i := range tokens {
		if tokens[i].used || tokens[i].quoted || tokens[i].lower != "until" {
			continue
		}
		if i+1 >= len(tokens) || tokens[i+1].used {
			continue
		}
		raw := strings.TrimRight(tokens[i+1].raw, ",.;")
		if t, err := time.ParseInLocation("2006-01-02", raw, loc); err == nil {
			tokens[i].used = true
			tokens[i+1].used = true
			return t
		}
	}
	return time.Time{}
}

func FormatRecurrence(rules []string) string {
	for _, r := range rules {
		s := strings.TrimSpace(r)
		if !strings.HasPrefix(strings.ToUpper(s), "RRULE:") {
			continue
		}
		return formatSingleRRule(s[6:])
	}
	return ""
}

func formatSingleRRule(body string) string {
	kv := make(map[string]string)
	for _, part := range strings.Split(body, ";") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		kv[strings.ToUpper(strings.TrimSpace(k))] = strings.ToUpper(strings.TrimSpace(v))
	}
	base := formatRRuleBase(kv["FREQ"], kv["INTERVAL"], kv["BYDAY"])
	if base == "" {
		return "RRULE:" + body
	}
	if until := kv["UNTIL"]; len(until) >= 8 {
		y, m, d := until[:4], until[4:6], until[6:8]
		base += fmt.Sprintf(" until %s-%s-%s", y, m, d)
	}
	return base
}

func formatRRuleBase(freq, interval, byday string) string {
	if interval != "" && interval != "1" {
		switch freq {
		case "DAILY":
			return "every " + interval + " days"
		case "WEEKLY":
			return "every " + interval + " weeks"
		case "MONTHLY":
			return "every " + interval + " months"
		case "YEARLY":
			return "every " + interval + " years"
		}
	}
	if freq == "WEEKLY" && byday != "" {
		if byday == "MO,TU,WE,TH,FR" {
			return "weekdays"
		}
		days := strings.Split(byday, ",")
		short := make([]string, 0, len(days))
		for _, d := range days {
			if name, ok := rruleToShortDay[d]; ok {
				short = append(short, name)
			}
		}
		if len(short) > 0 {
			return "every " + strings.Join(short, ",")
		}
	}
	switch freq {
	case "DAILY":
		return "daily"
	case "WEEKLY":
		return "weekly"
	case "MONTHLY":
		return "monthly"
	case "YEARLY":
		return "yearly"
	default:
		return ""
	}
}
