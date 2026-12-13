package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
)

func renderBacklogPane(
	items []model.Event,
	cursor int,
	focused bool,
	st styles,
	width, height int,
) string {
	innerW := maxInt(width-4, 6)
	innerH := maxInt(height-2, 1)

	hdr := st.dateHeader.Render("BACKLOG")
	if focused {
		hdr = st.dateToday.Render("BACKLOG")
	}
	countStr := st.itemMuted.Render(fmt.Sprintf("  (%d)", len(items)))
	rows := make([]string, 0, len(items)+3)
	rows = append(
		rows,
		hdr+countStr,
		st.divider.Render(strings.Repeat("─", minInt(innerW, 40))),
	)

	cursorRow := 0
	if len(items) == 0 {
		msg := st.itemMuted.Render("Empty backlog. Press 'a' without a date to add.")
		rows = append(rows, truncateRunes(msg, innerW))
	} else {
		for i, ev := range items {
			sel := focused && i == cursor
			if sel {
				cursorRow = len(rows)
			}
			rows = append(rows, formatBacklogRow(ev, sel, innerW, st))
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

func formatBacklogRow(ev model.Event, selected bool, maxW int, st styles) string {
	marker := "  "
	if selected {
		marker = "> "
	}
	donePrefix := ""
	if ev.Done {
		donePrefix = "[x] "
	}
	prioRaw := ""
	if lbl := ev.Priority.Label(); lbl != "" {
		prioRaw = "[" + lbl + "] "
	}
	tagsRaw := ""
	if len(ev.Tags) > 0 {
		tagsRaw = "  " + formatTagsInline(ev.Tags)
	}
	avail := maxW - len(marker) - len(donePrefix) - len(prioRaw) - len(tagsRaw)
	if avail < 4 {
		tagsRaw = ""
		avail = maxW - len(marker) - len(donePrefix) - len(prioRaw)
	}
	if avail < 4 {
		avail = 4
	}
	title := truncateRunes(eventTitle(ev), avail)
	if selected {
		raw := marker + donePrefix + prioRaw + title + tagsRaw
		return st.itemSelected.Width(maxW).Render(truncateRunes(raw, maxW))
	}
	prioStyled := renderPriorityBadge(ev.Priority, st)
	if prioStyled != "" {
		prioStyled += " "
	}
	tagsStyled := ""
	if tagsRaw != "" {
		tagsStyled = "  " + st.tagBadge.Render(strings.TrimSpace(tagsRaw))
	}
	titleStyled := st.item.Render(donePrefix + title)
	if ev.Done {
		titleStyled = st.itemMuted.Render(donePrefix + title)
	}
	return marker + prioStyled + titleStyled + tagsStyled
}

func formatScheduleSeed(anchor time.Time) string {
	return anchor.In(time.Local).Format("2006-01-02") + " "
}
