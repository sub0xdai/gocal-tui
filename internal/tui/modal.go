package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/sub0xdai/gocal-tui/internal/model"
	"github.com/sub0xdai/gocal-tui/internal/nlp"
)

type modalKind int

const (
	modalNone modalKind = iota
	modalAdd
	modalEdit
	modalSchedule
	modalCommand
	modalDelete
	modalTheme
	modalHelp
)

type modalState struct {
	kind      modalKind
	input     textInput
	target    model.Event
	themeIdx  int
	prevTheme string
	errMsg    string
}

func (m modalState) active() bool {
	return m.kind != modalNone
}

func (m modalState) isDocked() bool {
	return m.kind == modalAdd ||
		m.kind == modalEdit ||
		m.kind == modalSchedule ||
		m.kind == modalCommand ||
		m.kind == modalDelete
}

func openAddModal(width int) modalState {
	return openAddModalWithText("", width)
}

func openAddModalWithText(initial string, width int) modalState {
	w := maxInt(width-10, 24)
	ti := newInput("", initial, w)
	ti.Focus()
	return modalState{
		kind:  modalAdd,
		input: ti,
	}
}

func openEditModal(ev model.Event, width int) modalState {
	w := maxInt(width-10, 24)
	initial := nlp.Format(ev, time.Local)
	ti := newInput("", initial, w)
	ti.Focus()
	return modalState{
		kind:   modalEdit,
		input:  ti,
		target: ev,
	}
}

func openScheduleModal(ev model.Event, anchor time.Time, width int) modalState {
	w := maxInt(width-10, 24)
	ti := newInput("tomorrow 14:00 or 2026-12-15 09:00-10:00", formatScheduleSeed(anchor), w)
	ti.Focus()
	return modalState{
		kind:   modalSchedule,
		input:  ti,
		target: ev,
	}
}

func openCommandModal(width int) modalState {
	return openCommandModalWithText("", width)
}

func openCommandModalWithText(initial string, width int) modalState {
	w := maxInt(width-10, 24)
	ti := newInput("", initial, w)
	ti.Prompt = ": "
	ti.Focus()
	return modalState{
		kind:  modalCommand,
		input: ti,
	}
}

func openDeleteModal(ev model.Event) modalState {
	return modalState{
		kind:   modalDelete,
		target: ev,
	}
}

func openThemeModal(currentID string) modalState {
	return modalState{
		kind:      modalTheme,
		themeIdx:  themeIndexByID(currentID),
		prevTheme: currentID,
	}
}

func (m *modalState) updateInput(msg tea.Msg) tea.Cmd {
	if m.kind != modalAdd && m.kind != modalEdit &&
		m.kind != modalSchedule && m.kind != modalCommand {
		return nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	m.errMsg = ""
	return cmd
}

func renderFloatingModal(m modalState, now, defaultDay time.Time, st styles, width int) string {
	boxW := minInt(maxInt(width-8, 36), 76)
	innerW := maxInt(boxW-6, 20)

	switch m.kind {
	case modalAdd, modalEdit:
		title := "ADD ITEM"
		footer := "[enter] save · [esc] cancel"
		if m.kind == modalEdit {
			title = "EDIT ITEM"
			footer = "[enter] save · [ctrl+e] open in nvim · [esc] cancel"
		}
		m.input.SetWidth(innerW - 2)
		body := []string{
			"",
			m.input.View(st),
			"",
			renderComposerPreview(m, now, defaultDay, st, innerW),
		}
		return renderFloatingBox(title, footer, body, st, boxW)
	case modalSchedule:
		m.input.SetWidth(innerW - 2)
		body := []string{
			st.itemMuted.Render("Item: ") +
				st.detailValue.Render(truncateRunes(eventTitle(m.target), innerW-6)),
			m.input.View(st),
			renderSchedulePreview(m, now, defaultDay, st, innerW),
		}
		return renderFloatingBox("SCHEDULE ITEM", "[enter] schedule · [esc] cancel", body, st, boxW)
	case modalCommand:
		m.input.SetWidth(innerW - 2)
		body := []string{
			m.input.View(st),
			renderCommandPreview(m, now, defaultDay, st, innerW),
		}
		return renderFloatingBox("COMMAND", "[enter] run · [esc] cancel", body, st, boxW)
	case modalDelete:
		prompt := fmt.Sprintf(
			"Delete %q (%s)?",
			eventTitle(m.target),
			formatDetailTime(m.target),
		)
		body := []string{
			st.detailValue.Render(truncateRunes(prompt, innerW)),
		}
		if m.target.IsRecurring() {
			return renderFloatingBox(
				"DELETE RECURRING ITEM",
				"[o/y] this occurrence · [s] entire series · [n/esc] cancel",
				body, st, boxW,
			)
		}
		return renderFloatingBox("DELETE ITEM", "[y] confirm · [n/esc] cancel", body, st, boxW)
	}
	return ""
}

func renderCommandPreview(m modalState, now, defaultDay time.Time, st styles, innerW int) string {
	if m.errMsg != "" {
		return st.modalError.Render(truncateRunes(m.errMsg, innerW))
	}
	raw := strings.TrimSpace(m.input.Value())
	if raw == "" {
		return st.itemMuted.Render(
			"commands: add | backlog | edit | open | theme | sync | today | q",
		)
	}
	cmd, arg := splitCommandInput(raw)
	switch cmd {
	case "q", "quit":
		return st.hintDate.Render("→ quit gocal")
	case "sync", "w":
		return st.hintDate.Render("→ sync Google Calendar")
	case "today", "t":
		return st.hintDate.Render("→ jump to today")
	case "day", "1":
		return st.hintDate.Render("→ switch to 1 DAY view")
	case "week", "2":
		return st.hintDate.Render("→ switch to 2 WEEK view")
	case "month", "3":
		return st.hintDate.Render("→ switch to 3 MONTH view")
	case "help", "h":
		return st.hintDate.Render("→ open help guide")
	case "backlog", "tasks":
		return st.hintDate.Render("→ toggle unscheduled backlog pane")
	case "edit":
		return st.hintDate.Render("→ open selected item in $EDITOR (YAML+Markdown)")
	case "open":
		return st.hintDate.Render("→ open selected item meeting/calendar link")
	case "theme":
		if arg == "" {
			return st.hintDate.Render("→ open theme picker")
		}
		if th, ok := ThemeByID(arg); ok {
			return st.hintDate.Render("→ switch theme to " + th.Name)
		}
		return st.modalError.Render("unknown theme: " + arg)
	case "add", "a":
		if arg == "" {
			return renderFormatHint(st)
		}
		return renderNLPPreviewLine(arg, now, defaultDay, st, innerW)
	default:
		return renderNLPPreviewLine(raw, now, defaultDay, st, innerW)
	}
}

func splitCommandInput(raw string) (string, string) {
	s := strings.TrimLeft(strings.TrimSpace(raw), ":")
	fields := strings.SplitN(s, " ", 2)
	cmd := strings.ToLower(strings.TrimSpace(fields[0]))
	arg := ""
	if len(fields) == 2 {
		arg = strings.TrimSpace(fields[1])
	}
	return cmd, arg
}

func renderComposerPreview(m modalState, now, defaultDay time.Time, st styles, innerW int) string {
	if m.errMsg != "" {
		return st.modalError.Render(truncateRunes(m.errMsg, innerW))
	}
	raw := strings.TrimSpace(m.input.Value())
	if raw == "" {
		return renderFormatHint(st)
	}
	return renderNLPPreviewLine(raw, now, defaultDay, st, innerW)
}

func renderSchedulePreview(m modalState, now, defaultDay time.Time, st styles, innerW int) string {
	if m.errMsg != "" {
		return st.modalError.Render(truncateRunes(m.errMsg, innerW))
	}
	raw := strings.TrimSpace(m.input.Value())
	if raw == "" {
		return st.itemMuted.Render("type a date/time: tomorrow 14:00 · fri 9-10am · 2026-12-20")
	}
	probe := eventTitle(m.target) + " " + raw
	res, err := nlp.ParseItem(probe, now, defaultDay, time.Local)
	if err != nil {
		return st.modalError.Render(truncateRunes(err.Error(), innerW))
	}
	if res.Event.Kind == model.Unscheduled {
		return st.itemMuted.Render("add a date or time to place on calendar")
	}
	return st.hintDate.Render("→ " + formatDetailTime(res.Event))
}

func renderNLPPreviewLine(raw string, now, defaultDay time.Time, st styles, innerW int) string {
	res, err := nlp.ParseItem(raw, now, defaultDay, time.Local)
	if err != nil {
		return st.modalError.Render(truncateRunes(err.Error(), innerW))
	}
	ev := res.Event
	parts := []string{st.hintDate.Render("→ " + formatDetailTime(ev))}
	if badge := renderPriorityBadge(ev.Priority, st); badge != "" {
		parts = append(parts, badge)
	}
	parts = append(parts, st.detailValue.Render(ev.Summary))
	if rec := nlp.FormatRecurrence(ev.Recurrence); rec != "" {
		parts = append(parts, st.hintDate.Render("↻ "+rec))
	}
	if ev.Location != "" {
		parts = append(parts, st.hintLoc.Render("@"+ev.Location))
	}
	if len(ev.Tags) > 0 {
		parts = append(parts, st.tagBadge.Render(formatTagsInline(ev.Tags)))
	}
	if ev.Description != "" {
		parts = append(parts, st.hintNote.Render("// "+ev.Description))
	}
	sep := st.itemMuted.Render(" · ")
	return strings.Join(parts, sep)
}

func renderFormatHint(st styles) string {
	return st.itemMuted.Render("format: ") +
		st.prioHigh.Render("(A) ") +
		st.detailValue.Render("Lunch ") +
		st.hintDate.Render("tomorrow 12:30 ") +
		st.hintLoc.Render("@Cafe ") +
		st.tagBadge.Render("+work ") +
		st.hintNote.Render("// bring slides")
}

func renderFloatingBox(title, footer string, body []string, st styles, width int) string {
	b := st.dockBorder
	innerW := maxInt(width-2, 10)
	maxRowW := maxInt(innerW-4, 4)

	tl, tr, bl, br := "┌", "┐", "└", "┘"
	if st.rounded {
		tl, tr, bl, br = "╭", "╮", "╰", "╯"
	}

	titleSeg := " " + st.modalTitle.Render(title) + " "
	topFill := maxInt(innerW-1-fastVisibleWidth(titleSeg), 1)
	top := b.Render(tl+"─") + titleSeg + b.Render(strings.Repeat("─", topFill)+tr)

	vbar := b.Render("│")
	lines := make([]string, 0, len(body)+2)
	lines = append(lines, top)
	for _, row := range body {
		if fastVisibleWidth(row) > maxRowW {
			row = ansiSliceCols(row, 0, maxRowW)
		}
		content := "  " + row
		pad := maxInt(innerW-fastVisibleWidth(content), 0)
		lines = append(lines, vbar+content+strings.Repeat(" ", pad)+vbar)
	}

	footMax := maxInt(innerW-5, 4)
	footRendered := st.modalHint.Render(truncateRunes(footer, footMax))
	footSeg := " " + footRendered + " "
	botFill := maxInt(innerW-2-fastVisibleWidth(footSeg), 1)
	bot := b.Render(bl+strings.Repeat("─", botFill)) + footSeg + b.Render("──"+br)
	lines = append(lines, bot)
	return strings.Join(lines, "\n")
}

func renderThemeModal(m modalState, st styles, width, height int) string {
	boxW := minInt(maxInt(width-8, 30), 66)
	innerW := boxW - 6
	lines := []string{st.modalTitle.Render("SELECT THEME"), ""}
	for i, th := range builtinThemes {
		row := fmt.Sprintf("  %-16s  %s", th.ID, th.Name)
		if i == m.themeIdx {
			row = fmt.Sprintf("> %-16s  %s", th.ID, th.Name)
			lines = append(lines, st.itemSelected.Width(innerW).Render(truncateRunes(row, innerW)))
		} else {
			lines = append(lines, st.item.Render(truncateRunes(row, innerW)))
		}
	}
	lines = append(lines, "", st.modalHint.Render("[j/k] preview   [enter] save   [esc] cancel"))
	box := st.modalBox.Width(boxW).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

func renderHelpModal(st styles, width, height int) string {
	boxW := minInt(maxInt(width-4, 44), 76)
	row := func(k, desc string) string {
		return st.statusKey.Render(fmt.Sprintf("%-10s", k)) + " " + st.detailValue.Render(desc)
	}
	lines := []string{
		st.modalTitle.Render("HELP — QUICK GUIDE"),
		st.detailLabel.Render("NAVIGATION (NVIM MODES)"),
		row("h/j/k/l", "Move across days/cells (Month/Week) or events (Day)"),
		row("[ / ] H/L", "Jump prev/next day, week, or month  |  t: today"),
		row("Enter/Esc", "Drill into Month day events (DAY mode)  |  Esc back"),
		row("1 / 2 / 3", "Switch Day, Week, Month  |  gg/G: first/last event"),
		row(":  |  /", "Command line (:add, :todo, :edit, :open, :q)  |  Search"),
		"",
		st.detailLabel.Render("ITEMS & WORKFLOW"),
		row("a  |  e", "Quick-add / inline plain-English edit (Ctrl+E -> nvim)"),
		row("E  |  x", "Open full item in Neovim  |  Toggle done on any item"),
		row("b  |  d", "Schedule backlog item  |  Delete item"),
		row("s  |  Tab", "Toggle Backlog pane  |  Switch Calendar/Backlog focus"),
		"",
		st.detailLabel.Render("HOW TO TYPE EVENTS (PLAIN ENGLISH)"),
		row("Date/Time", "today, tomorrow, next fri, Dec 15, 2pm, 9-11am, for 45m"),
		row("Repeat", "daily, weekly, every mon, every 2 weeks, until 2027-03-01"),
		row("Place", `@Cafe  or  @"Blue Bottle"`),
		row("Priority", "(A) high, (B) medium, (C) low  (p1/p2/p3 also work)"),
		row("Tags", "+work  #work  #personal  +errands"),
		row("Notes", "// anything after // becomes the event note"),
		st.itemMuted.Render("Ex: ") +
			st.detailValue.Render("(A) Roadmap next mon 10am for 1h @HQ +work // slides"),
		st.modalHint.Render("[?/esc/q] close help"),
	}
	maxInner := maxInt(height-4, 6)
	if len(lines) > maxInner {
		lines = lines[:maxInner]
	}
	box := st.modalBox.Width(boxW).Padding(0, 2).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}
