package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func (a *App) handleMouseWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	m := msg.Mouse()
	if a.modal.active() {
		if a.modal.kind == modalTheme {
			switch m.Button {
			case tea.MouseWheelUp:
				a.shiftTheme(-1)
			case tea.MouseWheelDown:
				a.shiftTheme(1)
			}
			return a, nil
		}
		switch m.Button {
		case tea.MouseWheelUp:
			return a, a.modal.shiftFocus(-1)
		case tea.MouseWheelDown:
			return a, a.modal.shiftFocus(1)
		}
		return a, nil
	}
	switch m.Button {
	case tea.MouseWheelUp:
		if a.cursor > 0 {
			a.cursor--
		}
	case tea.MouseWheelDown:
		if a.cursor+1 < len(a.visible) {
			a.cursor++
		}
	}
	return a, nil
}

func (a *App) handleMouseClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	m := msg.Mouse()
	if m.Button != tea.MouseLeft {
		return a, nil
	}
	if a.modal.active() {
		return a, nil
	}
	a.errMsg = ""
	if m.Y == 0 {
		a.handleHeaderClick(m.X)
		return a, nil
	}
	bodyH := maxInt(a.height-2, 4)
	if m.Y < 1 || m.Y >= 1+bodyH {
		return a, nil
	}
	bodyY := m.Y - 1
	if a.view == viewWeek {
		a.handleWeekClick(m.X, bodyY, bodyH)
		return a, nil
	}
	a.handleAgendaClick(m.X, bodyY, bodyH)
	return a, nil
}

func (a *App) handleHeaderClick(x int) {
	agendaW := lipgloss.Width(a.styles.headerActive.Render("1 AGENDA"))
	weekW := lipgloss.Width(a.styles.headerActive.Render("2 WEEK"))
	agendaStart := 1
	agendaEnd := agendaStart + agendaW
	weekStartX := agendaEnd + 1
	weekEndX := weekStartX + weekW

	if x >= agendaStart && x < agendaEnd {
		if a.view != viewAgenda {
			a.view = viewAgenda
			a.rebuildVisible()
		}
		return
	}
	if x >= weekStartX && x < weekEndX {
		if a.view != viewWeek {
			a.view = viewWeek
			a.rebuildVisible()
		}
	}
}

func (a *App) handleAgendaClick(x, bodyY, bodyH int) {
	if len(a.visible) == 0 {
		return
	}
	listW, listH := agendaListBounds(a.width, bodyH)
	if x < 0 || x >= listW || bodyY < 1 || bodyY >= listH-1 {
		return
	}
	innerW := maxInt(listW-4, 6)
	innerH := maxInt(listH-2, 1)
	rows, cursorRow := buildAgendaRows(a.visible, a.cursor, a.now(), innerW, a.styles)
	startRow, endRow := visibleWindow(len(rows), cursorRow, innerH)
	clickedIdx := startRow + (bodyY - 1)
	if clickedIdx < startRow || clickedIdx >= endRow {
		return
	}
	if evIdx := rows[clickedIdx].evIdx; evIdx >= 0 {
		a.cursor = evIdx
	}
}

func (a *App) handleWeekClick(x, bodyY, bodyH int) {
	gridH := maxInt(bodyH-4, 4)
	if bodyY < 1 || bodyY >= gridH-1 {
		return
	}
	w := maxInt(a.width, 21)
	colW := maxInt(w/7, 3)
	col := x / colW
	if col < 0 {
		col = 0
	}
	if col > 6 {
		col = 6
	}

	mon := weekStart(a.anchor.In(time.Local))
	day := mon.AddDate(0, 0, col)
	dayEnd := day.AddDate(0, 0, 1)

	dayEvIdxs := make([]int, 0, len(a.visible))
	for i, ev := range a.visible {
		if eventOverlapsDay(ev, day, dayEnd) {
			dayEvIdxs = append(dayEvIdxs, i)
		}
	}

	innerRow := bodyY - 1
	if innerRow == 0 {
		a.anchor = day
		if len(dayEvIdxs) > 0 {
			a.cursor = dayEvIdxs[0]
		}
		return
	}
	evRow := innerRow - 2
	if evRow >= 0 && evRow < len(dayEvIdxs) {
		a.cursor = dayEvIdxs[evRow]
	}
}
