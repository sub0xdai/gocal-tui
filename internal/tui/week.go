package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
)

func weekStart(t time.Time) time.Time {
	loc := t.Location()
	local := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	offset := (int(local.Weekday()) + 6) % 7
	return local.AddDate(0, 0, -offset)
}

func renderWeekView(
	events []model.Event,
	cursor int,
	anchor, now time.Time,
	st styles,
	width, height int,
) string {
	if width < 21 {
		width = 21
	}
	if height < 6 {
		height = 6
	}

	detailH := 4
	gridH := maxInt(height-detailH, 4)

	mon := weekStart(anchor.In(time.Local))
	todayY, todayM, todayD := now.In(time.Local).Date()
	focusY, focusM, focusD := anchor.In(time.Local).Date()

	var selected *model.Event
	if cursor >= 0 && cursor < len(events) {
		ev := events[cursor]
		selected = &ev
	}

	buckets := bucketEventsByDay(events, mon, 7)
	colW := maxInt(width/7, 3)
	cols := make([]string, 7)
	for d := 0; d < 7; d++ {
		day := mon.AddDate(0, 0, d)
		dayW := colW
		if d == 6 {
			dayW = maxInt(width-colW*6, 3)
		}
		y, m, dd := day.Date()
		isToday := y == todayY && m == todayM && dd == todayD
		isFocused := y == focusY && m == focusM && dd == focusD
		cols[d] = renderWeekColumn(
			day, isToday, isFocused, events, buckets[d], cursor, st, dayW, gridH,
		)
	}

	grid := joinH(cols...)
	strip := renderWeekDetailStrip(selected, st, width, detailH)
	return grid + "\n" + strip
}

func bucketEventsByDay(events []model.Event, start time.Time, days int) [][]int {
	buckets := make([][]int, days)
	loc := start.Location()
	end := start.AddDate(0, 0, days)
	for i, ev := range events {
		s := ev.Start.In(loc)
		e := ev.End.In(loc)
		if !e.After(s) {
			if s.Before(start) || !s.Before(end) {
				continue
			}
			idx := int(s.Sub(start) / (24 * time.Hour))
			if idx >= 0 && idx < days {
				buckets[idx] = append(buckets[idx], i)
			}
			continue
		}
		if !s.Before(end) || !e.After(start) {
			continue
		}
		first := 0
		if s.After(start) {
			first = int(s.Sub(start) / (24 * time.Hour))
		}
		last := days - 1
		if e.Before(end) {
			last = int(e.Add(-time.Nanosecond).Sub(start) / (24 * time.Hour))
		}
		if first < 0 {
			first = 0
		}
		if last >= days {
			last = days - 1
		}
		for d := first; d <= last; d++ {
			buckets[d] = append(buckets[d], i)
		}
	}
	return buckets
}

func renderWeekColumn(
	day time.Time,
	isToday, isFocused bool,
	events []model.Event,
	dayIdxs []int,
	cursor int,
	st styles,
	width, height int,
) string {
	innerW := maxInt(width-2, 1)
	innerH := maxInt(height-2, 1)

	hdrText := day.Format("Mon 02")
	if isToday {
		hdrText = hdrText + "*"
	}
	hdrText = truncateRunes(hdrText, innerW)

	hdr := st.weekHeader.Render(hdrText)
	if isToday {
		hdr = st.weekHeaderToday.Render(hdrText)
	}
	borderSt := st.divider
	if isFocused {
		borderSt = st.dockBorder
	} else if isToday {
		borderSt = st.borderToday
	}

	lines := make([]string, 0, minInt(len(dayIdxs)+2, innerH))
	lines = append(lines, hdr, st.divider.Render(strings.Repeat("─", innerW)))

	for _, idx := range dayIdxs {
		if len(lines) >= innerH {
			break
		}
		lines = append(lines, formatWeekCell(events[idx], idx == cursor, innerW, st))
	}

	if len(lines) == 2 {
		lines = append(lines, st.itemMuted.Render("-"))
	}
	if len(lines) > innerH {
		lines = lines[:innerH]
	}

	return renderBox(borderSt, st.rounded, 0, lines, width, height)
}

func formatWeekCell(ev model.Event, selected bool, maxW int, st styles) string {
	tag := "ALL"
	if ev.Kind != model.AllDay {
		tag = ev.Start.In(time.Local).Format("15:04")
	}
	raw := fmt.Sprintf("%s %s", tag, eventTitle(ev))
	raw = truncateRunes(raw, maxW)
	if selected {
		return st.itemSelected.Width(maxW).Render(raw)
	}
	return st.item.Render(raw)
}

func renderWeekDetailStrip(ev *model.Event, st styles, width, height int) string {
	innerW := maxInt(width-4, 6)

	if ev == nil {
		return renderBox(
			st.divider, st.rounded, 1,
			[]string{st.itemMuted.Render("No event selected.")},
			width, height,
		)
	}

	titleText := eventTitle(*ev)
	if lbl := ev.Priority.Label(); lbl != "" {
		titleText = "[" + lbl + "] " + titleText
	}
	line1 := st.detailTitle.Render(truncateRunes(titleText, innerW))
	meta := formatDetailTime(*ev)
	if ev.Location != "" {
		meta = meta + "  @ " + ev.Location
	}
	if len(ev.Tags) > 0 {
		meta = meta + "  " + formatTagsInline(ev.Tags)
	}
	if ev.MeetingLink != "" {
		meta = meta + "  " + ev.MeetingLink
	}
	line2 := st.detailValue.Render(truncateRunes(meta, innerW))
	return renderBox(st.divider, st.rounded, 1, []string{line1, line2}, width, height)
}

func eventOverlapsDay(ev model.Event, dayStart, dayEnd time.Time) bool {
	s := ev.Start.In(dayStart.Location())
	e := ev.End.In(dayStart.Location())
	if !e.After(s) {
		return !s.Before(dayStart) && s.Before(dayEnd)
	}
	return s.Before(dayEnd) && e.After(dayStart)
}
