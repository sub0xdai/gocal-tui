package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/sub0xdai/gocal-tui/internal/model"
)

func renderAgendaView(
	events []model.Event,
	cursor int,
	now time.Time,
	st styles,
	width, height int,
) string {
	if width < 10 {
		width = 10
	}
	if height < 4 {
		height = 4
	}

	var selected *model.Event
	if cursor >= 0 && cursor < len(events) {
		ev := events[cursor]
		selected = &ev
	}

	if width >= 90 {
		listW := width * 48 / 100
		detailW := width - listW
		listBox := renderAgendaListPane(events, cursor, now, st, listW, height)
		detailBox := renderEventDetailPane(selected, st, detailW, height)
		return lipgloss.JoinHorizontal(lipgloss.Top, listBox, detailBox)
	}

	if width >= 50 && height >= 12 {
		listH := height * 55 / 100
		detailH := height - listH
		listBox := renderAgendaListPane(events, cursor, now, st, width, listH)
		detailBox := renderEventDetailPane(selected, st, width, detailH)
		return lipgloss.JoinVertical(lipgloss.Left, listBox, detailBox)
	}

	return renderAgendaListPane(events, cursor, now, st, width, height)
}

type agendaRow struct {
	text  string
	evIdx int
}

func agendaListBounds(width, height int) (int, int) {
	if width < 10 {
		width = 10
	}
	if height < 4 {
		height = 4
	}
	if width >= 90 {
		return width * 48 / 100, height
	}
	if width >= 50 && height >= 12 {
		return width, height * 55 / 100
	}
	return width, height
}

func buildAgendaRows(
	events []model.Event,
	cursor int,
	now time.Time,
	innerW int,
	st styles,
) ([]agendaRow, int) {
	nextIdx := findNextEventIndex(events, now)
	todayKey := now.In(time.Local).Format("2006-01-02")

	rows := make([]agendaRow, 0, len(events)*2)
	lastDate := ""
	cursorRow := 0

	for i, ev := range events {
		localStart := ev.Start.In(time.Local)
		dKey := localStart.Format("2006-01-02")
		if dKey != lastDate {
			label := localStart.Format("Mon 02 Jan 2006")
			if dKey == todayKey {
				label = st.dateToday.Render(label + "  TODAY")
			} else {
				label = st.dateHeader.Render(label)
			}
			rows = append(rows, agendaRow{text: label, evIdx: -1})
			lastDate = dKey
		}
		line := formatAgendaRow(ev, i == cursor, i == nextIdx, innerW, st)
		if i == cursor {
			cursorRow = len(rows)
		}
		rows = append(rows, agendaRow{text: line, evIdx: i})
	}
	return rows, cursorRow
}

func renderAgendaListPane(
	events []model.Event,
	cursor int,
	now time.Time,
	st styles,
	width, height int,
) string {
	innerW := maxInt(width-4, 6)
	innerH := maxInt(height-2, 1)

	if len(events) == 0 {
		body := st.itemMuted.Render("No events in range.")
		return st.paneFocused.Width(width - 2).Height(innerH).Render(body)
	}

	rows, cursorRow := buildAgendaRows(events, cursor, now, innerW, st)
	startRow, endRow := visibleWindow(len(rows), cursorRow, innerH)
	lines := make([]string, 0, endRow-startRow)
	for _, r := range rows[startRow:endRow] {
		lines = append(lines, r.text)
	}

	return st.paneFocused.Width(width - 2).Height(innerH).Render(strings.Join(lines, "\n"))
}

func formatAgendaRow(ev model.Event, selected, isNext bool, maxW int, st styles) string {
	marker := "  "
	if selected {
		marker = "> "
	} else if isNext {
		marker = "* "
	}

	timeStr := formatShortTime(ev)
	title := eventTitle(ev)
	avail := maxW - len(marker) - len(timeStr) - 2
	if avail < 4 {
		avail = 4
	}
	title = truncateRunes(title, avail)

	if selected {
		raw := fmt.Sprintf("%s%-11s  %s", marker, timeStr, title)
		return st.itemSelected.Width(maxW).Render(truncateRunes(raw, maxW))
	}
	if isNext {
		return st.itemNext.Render(marker) +
			st.itemTime.Render(fmt.Sprintf("%-11s", timeStr)) +
			"  " + st.itemNext.Render(title)
	}
	return marker +
		st.itemTime.Render(fmt.Sprintf("%-11s", timeStr)) +
		"  " + st.item.Render(title)
}

func renderEventDetailPane(ev *model.Event, st styles, width, height int) string {
	innerW := maxInt(width-4, 6)
	innerH := maxInt(height-2, 1)

	if ev == nil {
		body := st.itemMuted.Render("Select an event to inspect details.")
		return st.pane.Width(width - 2).Height(innerH).Render(body)
	}

	lines := []string{
		st.detailTitle.Render(truncateRunes(eventTitle(*ev), innerW)),
		st.itemMuted.Render(strings.Repeat("-", minInt(innerW, 40))),
		detailField("WHEN", formatDetailTime(*ev), innerW, st.detailLabel, st.detailValue),
	}

	if ev.Location != "" {
		f := detailField("LOC ", ev.Location, innerW, st.detailLabel, st.detailValue)
		lines = append(lines, f)
	}
	if ev.MeetingLink != "" {
		f := detailField("MEET", ev.MeetingLink, innerW, st.detailLabel, st.detailLink)
		lines = append(lines, f)
	}
	if ev.Organizer != "" {
		f := detailField("ORG ", ev.Organizer, innerW, st.detailLabel, st.detailValue)
		lines = append(lines, f)
	}
	if ev.Description != "" {
		lines = append(lines, "")
		lines = append(lines, st.detailLabel.Render("NOTES"))
		wrapped := wrapLines(ev.Description, innerW)
		lines = append(lines, wrapped...)
	}

	if len(lines) > innerH {
		lines = lines[:innerH]
	}
	return st.pane.Width(width - 2).Height(innerH).Render(strings.Join(lines, "\n"))
}

func detailField(label, val string, maxW int, lblSt, valSt lipgloss.Style) string {
	avail := maxInt(maxW-len(label)-2, 4)
	return lblSt.Render(label) + "  " + valSt.Render(truncateRunes(val, avail))
}

func findNextEventIndex(events []model.Event, now time.Time) int {
	for i, ev := range events {
		if ev.End.After(now) {
			return i
		}
	}
	return -1
}

func formatShortTime(ev model.Event) string {
	if ev.Kind == model.AllDay {
		return "All day"
	}
	s := ev.Start.In(time.Local).Format("15:04")
	e := ev.End.In(time.Local).Format("15:04")
	return s + "-" + e
}

func formatDetailTime(ev model.Event) string {
	s := ev.Start.In(time.Local)
	if ev.Kind == model.AllDay {
		return s.Format("Mon 02 Jan 2006") + "  All day"
	}
	e := ev.End.In(time.Local)
	return fmt.Sprintf("%s  %s-%s", s.Format("Mon 02 Jan 2006"), s.Format("15:04"), e.Format("15:04"))
}

func eventTitle(ev model.Event) string {
	if strings.TrimSpace(ev.Summary) == "" {
		return "(no title)"
	}
	return ev.Summary
}

func visibleWindow(total, focus, limit int) (int, int) {
	if total <= limit {
		return 0, total
	}
	start := focus - limit/2
	if start < 0 {
		start = 0
	}
	end := start + limit
	if end > total {
		end = total
		start = end - limit
	}
	return start, end
}

func truncateRunes(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	if maxLen <= 1 {
		return string(r[:maxLen])
	}
	return string(r[:maxLen-1]) + "~"
}

func wrapLines(text string, width int) []string {
	if width < 4 {
		width = 4
	}
	rawLines := strings.Split(text, "\n")
	out := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		r := []rune(line)
		if len(r) == 0 {
			out = append(out, "")
			continue
		}
		for len(r) > width {
			out = append(out, string(r[:width]))
			r = r[width:]
		}
		out = append(out, string(r))
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
