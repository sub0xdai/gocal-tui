package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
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
	todayKey := now.In(time.Local).Format("2006-01-02")
	focusKey := anchor.In(time.Local).Format("2006-01-02")

	var selected *model.Event
	if cursor >= 0 && cursor < len(events) {
		ev := events[cursor]
		selected = &ev
	}

	colW := maxInt(width/7, 3)
	cols := make([]string, 7)
	for d := 0; d < 7; d++ {
		day := mon.AddDate(0, 0, d)
		dayW := colW
		if d == 6 {
			dayW = maxInt(width-colW*6, 3)
		}
		cols[d] = renderWeekColumn(day, todayKey, focusKey, events, cursor, st, dayW, gridH)
	}

	grid := lipgloss.JoinHorizontal(lipgloss.Top, cols...)
	strip := renderWeekDetailStrip(selected, st, width, detailH)
	return lipgloss.JoinVertical(lipgloss.Left, grid, strip)
}

func renderWeekColumn(
	day time.Time,
	todayKey, focusKey string,
	events []model.Event,
	cursor int,
	st styles,
	width, height int,
) string {
	dKey := day.Format("2006-01-02")
	isToday := dKey == todayKey
	isFocused := dKey == focusKey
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
	colStyle := st.weekCol
	if isFocused {
		colStyle = st.weekColFocused
	} else if isToday {
		colStyle = st.weekColToday
	}

	lines := []string{hdr, st.divider.Render(strings.Repeat("─", innerW))}
	dayEnd := day.AddDate(0, 0, 1)

	for i, ev := range events {
		if !eventOverlapsDay(ev, day, dayEnd) {
			continue
		}
		lines = append(lines, formatWeekCell(ev, i == cursor, innerW, st))
	}

	if len(lines) == 2 {
		lines = append(lines, st.itemMuted.Render("-"))
	}
	if len(lines) > innerH {
		lines = lines[:innerH]
	}

	return colStyle.Width(width).Height(height).Render(strings.Join(lines, "\n"))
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
		body := st.itemMuted.Render("No event selected.")
		return st.pane.Width(width).Height(height).Render(body)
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
	body := line1 + "\n" + line2
	return st.pane.Width(width).Height(height).Render(body)
}

func eventOverlapsDay(ev model.Event, dayStart, dayEnd time.Time) bool {
	s := ev.Start.In(dayStart.Location())
	e := ev.End.In(dayStart.Location())
	if !e.After(s) {
		return !s.Before(dayStart) && s.Before(dayEnd)
	}
	return s.Before(dayEnd) && e.After(dayStart)
}
