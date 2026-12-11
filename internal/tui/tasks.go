package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
)

func filterOpenTasks(tasks []model.Task) []model.Task {
	out := make([]model.Task, 0, len(tasks))
	for _, t := range tasks {
		if t.Done {
			continue
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Due != "") != (b.Due != "") {
			return a.Due != ""
		}
		if a.Due != b.Due {
			return a.Due < b.Due
		}
		if (a.Priority != "") != (b.Priority != "") {
			return a.Priority != ""
		}
		if a.Priority != b.Priority {
			return a.Priority < b.Priority
		}
		return a.Line < b.Line
	})
	return out
}

func renderTasksPane(
	tasks []model.Task,
	cursor int,
	focused bool,
	now time.Time,
	st styles,
	width, height int,
) string {
	innerW := maxInt(width-4, 6)
	innerH := maxInt(height-2, 1)

	hdr := st.dateHeader.Render("TASKS")
	if focused {
		hdr = st.dateToday.Render("TASKS")
	}
	countStr := st.itemMuted.Render(fmt.Sprintf("  (%d)", len(tasks)))
	rows := make([]string, 0, len(tasks)+3)
	rows = append(
		rows,
		hdr+countStr,
		st.divider.Render(strings.Repeat("─", minInt(innerW, 40))),
	)

	todayKey := now.In(time.Local).Format("2006-01-02")
	cursorRow := 0
	if len(tasks) == 0 {
		msg := st.itemMuted.Render("No open tasks. Use ':todo <text>' or 'a' to add.")
		rows = append(rows, truncateRunes(msg, innerW))
	} else {
		for i, t := range tasks {
			sel := focused && i == cursor
			if sel {
				cursorRow = len(rows)
			}
			rows = append(rows, formatTaskRow(t, sel, todayKey, innerW, st))
		}
	}

	startRow, endRow := visibleWindow(len(rows), cursorRow, innerH)
	body := strings.Join(rows[startRow:endRow], "\n")
	paneStyle := st.pane
	if focused {
		paneStyle = st.paneFocused
	}
	return paneStyle.Width(width).Height(height).Render(body)
}

func formatTaskRow(t model.Task, selected bool, todayKey string, maxW int, st styles) string {
	marker := "  "
	if selected {
		marker = "> "
	}
	prio := ""
	if t.Priority != "" {
		prio = "(" + t.Priority + ") "
	}
	dueSuffix := ""
	if t.Due != "" {
		dueSuffix = "  " + formatTaskDue(t.Due)
	}
	avail := maxW - len(marker) - len(prio) - len(dueSuffix)
	if avail < 4 {
		avail = 4
	}
	title := truncateRunes(t.Text, avail)
	if selected {
		raw := marker + prio + title + dueSuffix
		return st.itemSelected.Width(maxW).Render(truncateRunes(raw, maxW))
	}
	prioStyled := renderTaskPriority(t.Priority, st)
	if prioStyled != "" {
		prioStyled += " "
	}
	dueStyled := ""
	if t.Due != "" {
		dueLbl := formatTaskDue(t.Due)
		if t.Due <= todayKey {
			dueStyled = "  " + st.prioHigh.Render(dueLbl)
		} else {
			dueStyled = "  " + st.itemMuted.Render(dueLbl)
		}
	}
	return marker + prioStyled + st.item.Render(title) + dueStyled
}

func renderTaskPriority(prio string, st styles) string {
	switch prio {
	case "A":
		return st.prioHigh.Render("(A)")
	case "B":
		return st.prioMed.Render("(B)")
	case "C":
		return st.prioLow.Render("(C)")
	case "":
		return ""
	default:
		return st.itemMuted.Render("(" + prio + ")")
	}
}

func formatTaskDue(due string) string {
	if len(due) == 10 && due[4] == '-' && due[7] == '-' {
		return "due:" + due[5:]
	}
	return "due:" + due
}

func formatTimeBlockSeed(t model.Task, anchor time.Time) string {
	day := anchor.In(time.Local).Format("2006-01-02")
	return strings.TrimSpace(t.Text) + " " + day + " "
}
