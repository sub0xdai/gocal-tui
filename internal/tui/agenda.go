package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/sub0xdai/gocal-tui/internal/model"
	"github.com/sub0xdai/gocal-tui/internal/nlp"
)

type backlogRailState struct {
	items   []model.Event
	cursor  int
	show    bool
	focused bool
}

func renderAgendaView(
	events []model.Event,
	cursor int,
	anchor, now time.Time,
	rail backlogRailState,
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
	if rail.show && rail.focused {
		if rail.cursor >= 0 && rail.cursor < len(rail.items) {
			ev := rail.items[rail.cursor]
			selected = &ev
		}
	} else if cursor >= 0 && cursor < len(events) {
		ev := events[cursor]
		selected = &ev
	}

	listFocused := !rail.show || !rail.focused

	if width >= 90 {
		listW := width * 48 / 100
		rightW := width - listW
		listBox := renderAgendaListPane(
			events, cursor, anchor, now, listFocused, st, listW, height,
		)
		if rail.show && height >= 10 {
			detailH := height * 52 / 100
			backlogH := height - detailH
			detailBox := renderEventDetailPane(selected, st, rightW, detailH)
			backlogBox := renderBacklogPane(
				rail.items, rail.cursor, rail.focused, st, rightW, backlogH,
			)
			rightCol := detailBox + "\n" + backlogBox
			return joinH(listBox, rightCol)
		}
		detailBox := renderEventDetailPane(selected, st, rightW, height)
		return joinH(listBox, detailBox)
	}

	if width >= 50 && height >= 12 {
		listH := height * 55 / 100
		bottomH := height - listH
		listBox := renderAgendaListPane(
			events, cursor, anchor, now, listFocused, st, width, listH,
		)
		if rail.show {
			backlogBox := renderBacklogPane(
				rail.items, rail.cursor, rail.focused, st, width, bottomH,
			)
			return listBox + "\n" + backlogBox
		}
		detailBox := renderEventDetailPane(selected, st, width, bottomH)
		return listBox + "\n" + detailBox
	}

	if rail.show && rail.focused {
		return renderBacklogPane(rail.items, rail.cursor, true, st, width, height)
	}
	return renderAgendaListPane(events, cursor, anchor, now, listFocused, st, width, height)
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
	anchor, now time.Time,
	innerW int,
	st styles,
) ([]agendaRow, int) {
	nextIdx := findNextEventIndex(events, now)
	localDay := anchor.In(time.Local)
	todayKey := now.In(time.Local).Format("2006-01-02")

	label := localDay.Format("Mon 02 Jan 2006")
	var hdr string
	if localDay.Format("2006-01-02") == todayKey {
		hdr = st.dateToday.Render(label + "  TODAY")
	} else {
		hdr = st.dateHeader.Render(label)
	}
	countStr := fmt.Sprintf("  (%d)", len(events))
	rows := make([]agendaRow, 0, len(events)+3)
	rows = append(
		rows,
		agendaRow{text: hdr + st.itemMuted.Render(countStr), evIdx: -1},
		agendaRow{text: st.divider.Render(strings.Repeat("─", minInt(innerW, 40))), evIdx: -1},
	)

	cursorRow := 0
	for i, ev := range events {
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
	anchor, now time.Time,
	focused bool,
	st styles,
	width, height int,
) string {
	innerW := maxInt(width-4, 6)
	innerH := maxInt(height-2, 1)

	rows, cursorRow := buildAgendaRows(events, cursor, anchor, now, innerW, st)
	if len(events) == 0 {
		msg := st.itemMuted.Render("No events on this day. Press 'a' to add or h/l to change day.")
		rows = append(rows, agendaRow{text: msg, evIdx: -1})
	}
	startRow, endRow := visibleWindow(len(rows), cursorRow, innerH)
	lines := make([]string, 0, endRow-startRow)
	for _, r := range rows[startRow:endRow] {
		lines = append(lines, r.text)
	}

	borderSt := st.divider
	if focused {
		borderSt = st.dockBorder
	}
	return renderBox(borderSt, st.rounded, 1, lines, width, height)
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
	if ev.Done {
		title = "[x] " + title
	}
	prioTag := ""
	prioLen := 0
	if lbl := ev.Priority.Label(); lbl != "" {
		prioTag = "[" + lbl + "] "
		prioLen = len(prioTag)
	}
	avail := maxW - len(marker) - len(timeStr) - 2 - prioLen
	if avail < 4 {
		avail = 4
	}
	title = truncateRunes(title, avail)

	if selected {
		raw := fmt.Sprintf("%s%-11s  %s%s", marker, timeStr, prioTag, title)
		return st.itemSelected.Width(maxW).Render(truncateRunes(raw, maxW))
	}
	styledPrio := renderPriorityBadge(ev.Priority, st)
	if styledPrio != "" {
		styledPrio += " "
	}
	if isNext {
		return st.itemNext.Render(marker) +
			st.itemTime.Render(fmt.Sprintf("%-11s", timeStr)) +
			"  " + styledPrio + st.itemNext.Render(title)
	}
	return marker +
		st.itemTime.Render(fmt.Sprintf("%-11s", timeStr)) +
		"  " + styledPrio + st.item.Render(title)
}

func renderPriorityBadge(p model.Priority, st styles) string {
	switch p {
	case model.PriorityHigh:
		return st.prioHigh.Render("[A]")
	case model.PriorityMed:
		return st.prioMed.Render("[B]")
	case model.PriorityLow:
		return st.prioLow.Render("[C]")
	default:
		return ""
	}
}

func formatPriorityDetail(p model.Priority) string {
	switch p {
	case model.PriorityHigh:
		return "A (High)"
	case model.PriorityMed:
		return "B (Medium)"
	case model.PriorityLow:
		return "C (Low)"
	default:
		return ""
	}
}

func formatTagsInline(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		out = append(out, "#"+t)
	}
	return strings.Join(out, " ")
}

func renderEventDetailPane(ev *model.Event, st styles, width, height int) string {
	innerW := maxInt(width-4, 6)
	innerH := maxInt(height-2, 1)

	if ev == nil {
		return renderBox(
			st.divider, st.rounded, 1,
			[]string{st.itemMuted.Render("Select an event to inspect details.")},
			width, height,
		)
	}

	lines := []string{
		st.detailTitle.Render(truncateRunes(eventTitle(*ev), innerW)),
		st.divider.Render(strings.Repeat("─", minInt(innerW, 40))),
		detailField("WHEN", formatDetailTime(*ev), innerW, st.detailLabel, st.detailValue),
	}

	if ev.Priority != model.PriorityNone {
		pStyle := st.prioLow
		if ev.Priority == model.PriorityHigh {
			pStyle = st.prioHigh
		} else if ev.Priority == model.PriorityMed {
			pStyle = st.prioMed
		}
		f := detailField("PRIO", formatPriorityDetail(ev.Priority), innerW, st.detailLabel, pStyle)
		lines = append(lines, f)
	}
	if len(ev.Tags) > 0 {
		f := detailField("TAGS", formatTagsInline(ev.Tags), innerW, st.detailLabel, st.tagBadge)
		lines = append(lines, f)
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
	if ev.IsRecurring() {
		recLabel := nlp.FormatRecurrence(ev.Recurrence)
		if recLabel == "" {
			recLabel = "Recurring series"
		}
		f := detailField("REPT", recLabel, innerW, st.detailLabel, st.hintDate)
		lines = append(lines, f)
	}
	if ev.CalendarID == model.CalendarZettelkasten {
		f := detailField("SRC ", "Zettelkasten (local)", innerW, st.detailLabel, st.detailValue)
		lines = append(lines, f)
	}
	if ev.Done {
		f := detailField("DONE", "completed", innerW, st.detailLabel, st.itemMuted)
		lines = append(lines, f)
	}
	lines = append(lines, "", st.detailLabel.Render("NOTES"))
	if strings.TrimSpace(ev.Description) != "" {
		wrapped := wrapLines(ev.Description, innerW)
		lines = append(lines, wrapped...)
	} else {
		lines = append(lines, st.itemMuted.Render("(no notes — press e to edit or E for nvim)"))
	}

	if len(lines) > innerH {
		lines = lines[:innerH]
	}
	return renderBox(st.divider, st.rounded, 1, lines, width, height)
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
	if ev.Kind == model.Unscheduled {
		return "Backlog"
	}
	if ev.Kind == model.AllDay {
		if ev.CalendarID == model.CalendarZettelkasten {
			return "Session"
		}
		return "All day"
	}
	s := ev.Start.In(time.Local).Format("15:04")
	e := ev.End.In(time.Local).Format("15:04")
	return s + "-" + e
}

func formatDetailTime(ev model.Event) string {
	if ev.Kind == model.Unscheduled {
		return "Unscheduled (Backlog)"
	}
	s := ev.Start.In(time.Local)
	if ev.Kind == model.AllDay {
		if ev.CalendarID == model.CalendarZettelkasten {
			return s.Format("Mon 02 Jan 2006") + "  Work session"
		}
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
