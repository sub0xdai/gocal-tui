package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/sub0xdai/gocal-tui/internal/model"
)

var monthWeekdayLabels = [7]string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

func monthGridBounds(anchor time.Time) (time.Time, time.Time, int) {
	loc := anchor.Location()
	first := time.Date(anchor.Year(), anchor.Month(), 1, 0, 0, 0, 0, loc)
	last := first.AddDate(0, 1, -1)
	gridStart := weekStart(first)
	lastWeekStart := weekStart(last)
	days := int(lastWeekStart.Sub(gridStart).Hours()/24) + 7
	weeks := days / 7
	if weeks < 4 {
		weeks = 4
	}
	return gridStart, gridStart.AddDate(0, 0, weeks*7), weeks
}

func renderMonthView(
	events []model.Event,
	cursor int,
	anchor, now time.Time,
	st styles,
	width, height int,
) string {
	if width < 21 {
		width = 21
	}
	if height < 10 {
		height = 10
	}

	gridStart, _, weeks := monthGridBounds(anchor.In(time.Local))
	targetMonth := anchor.In(time.Local).Month()
	todayKey := now.In(time.Local).Format("2006-01-02")

	detailH := 4
	if height < weeks*3+detailH+1 {
		detailH = 0
	}
	gridH := maxInt(height-detailH, 4)

	var selected *model.Event
	if cursor >= 0 && cursor < len(events) {
		ev := events[cursor]
		selected = &ev
	}

	colW := maxInt(width/7, 3)
	hdr := renderMonthHeaderRow(colW, width, st)

	availH := maxInt(gridH-1, weeks)
	rowH := maxInt(availH/weeks, 1)
	rows := make([]string, 0, weeks+1)
	rows = append(rows, hdr)

	for w := 0; w < weeks; w++ {
		h := rowH
		if w == weeks-1 {
			rem := availH - rowH*(weeks-1)
			if rem >= 1 {
				h = rem
			}
		}
		cols := make([]string, 7)
		for d := 0; d < 7; d++ {
			day := gridStart.AddDate(0, 0, w*7+d)
			dayW := colW
			if d == 6 {
				dayW = maxInt(width-colW*6, 3)
			}
			cols[d] = renderMonthCell(day, targetMonth, todayKey, events, cursor, st, dayW, h)
		}
		rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, cols...))
	}

	grid := lipgloss.NewStyle().MaxHeight(gridH).Render(lipgloss.JoinVertical(lipgloss.Left, rows...))
	if detailH == 0 {
		return grid
	}
	strip := renderWeekDetailStrip(selected, st, width, detailH)
	return lipgloss.JoinVertical(lipgloss.Left, grid, strip)
}

func renderMonthHeaderRow(colW, width int, st styles) string {
	cells := make([]string, 7)
	for d := 0; d < 7; d++ {
		w := colW
		if d == 6 {
			w = maxInt(width-colW*6, 3)
		}
		lbl := truncateRunes(" "+monthWeekdayLabels[d], w)
		cells[d] = st.weekHeader.Width(w).Render(lbl)
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, cells...)
}

func renderMonthCell(
	day time.Time,
	targetMonth time.Month,
	todayKey string,
	events []model.Event,
	cursor int,
	st styles,
	width, height int,
) string {
	innerW := maxInt(width-2, 1)
	innerH := maxInt(height-2, 1)
	dKey := day.Format("2006-01-02")
	isToday := dKey == todayKey
	inMonth := day.Month() == targetMonth

	numText := day.Format("02")
	if isToday {
		numText += "*"
	}
	numText = truncateRunes(numText, innerW)

	colStyle := st.weekCol
	var numLine string
	switch {
	case isToday:
		colStyle = st.weekColToday
		numLine = st.weekHeaderToday.Render(numText)
	case inMonth:
		numLine = st.weekHeader.Render(numText)
	default:
		numLine = st.itemMuted.Render(numText)
	}

	lines := []string{numLine}
	dayEnd := day.AddDate(0, 0, 1)
	dayIdxs := make([]int, 0, 4)
	for i, ev := range events {
		if eventOverlapsDay(ev, day, dayEnd) {
			dayIdxs = append(dayIdxs, i)
		}
	}

	slots := innerH - 1
	if slots > 0 && len(dayIdxs) > 0 {
		limit := len(dayIdxs)
		overflow := 0
		if limit > slots {
			if slots == 1 {
				limit = 0
				overflow = len(dayIdxs)
			} else {
				limit = slots - 1
				overflow = len(dayIdxs) - limit
			}
		}
		for _, idx := range dayIdxs[:limit] {
			lines = append(lines, formatWeekCell(events[idx], idx == cursor, innerW, st))
		}
		if overflow > 0 {
			more := truncateRunes(fmt.Sprintf("+%d more", overflow), innerW)
			lines = append(lines, st.itemMuted.Render(more))
		}
	}

	if len(lines) > innerH {
		lines = lines[:innerH]
	}
	return colStyle.Width(width).Height(height).Render(strings.Join(lines, "\n"))
}
