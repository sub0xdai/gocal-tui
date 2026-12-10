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
	modalNotes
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
		m.kind == modalNotes ||
		m.kind == modalDelete
}

func openAddModal(width int) modalState {
	w := maxInt(width-10, 24)
	ti := newInput("", "", w)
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

func openNotesModal(ev model.Event, width int) modalState {
	w := maxInt(width-10, 24)
	oneLine := strings.Join(strings.Fields(ev.Description), " ")
	ti := newInput("Type notes for this event...", oneLine, w)
	ti.Focus()
	return modalState{
		kind:   modalNotes,
		input:  ti,
		target: ev,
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
	if m.kind != modalAdd && m.kind != modalEdit && m.kind != modalNotes {
		return nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	m.errMsg = ""
	return cmd
}

func renderDockedModal(m modalState, now time.Time, st styles, width int) string {
	boxW := maxInt(width, 32)
	innerW := maxInt(boxW-6, 20)

	switch m.kind {
	case modalAdd, modalEdit:
		title := "ADD EVENT"
		if m.kind == modalEdit {
			title = "EDIT EVENT"
		}
		m.input.SetWidth(innerW - 2)
		body := []string{
			"",
			m.input.View(st),
			"",
			renderComposerPreview(m, now, st, innerW),
		}
		return renderDockedBox(title, "[enter] save · [esc] cancel", body, st, boxW)
	case modalNotes:
		m.input.SetWidth(innerW - 2)
		body := []string{
			st.itemMuted.Render("Event: ") +
				st.detailValue.Render(truncateRunes(eventTitle(m.target), innerW-7)),
			"",
			m.input.View(st),
		}
		return renderDockedBox("NOTES", "[enter] save · [esc] cancel", body, st, boxW)
	case modalDelete:
		prompt := fmt.Sprintf(
			"Delete %q (%s)?",
			eventTitle(m.target),
			formatDetailTime(m.target),
		)
		body := []string{
			st.detailValue.Render(truncateRunes(prompt, innerW)),
		}
		return renderDockedBox("DELETE EVENT", "[y] confirm · [n/esc] cancel", body, st, boxW)
	}
	return ""
}

func renderComposerPreview(m modalState, now time.Time, st styles, innerW int) string {
	if m.errMsg != "" {
		return st.modalError.Render(truncateRunes(m.errMsg, innerW))
	}
	raw := strings.TrimSpace(m.input.Value())
	if raw == "" {
		return renderFormatHint(st)
	}
	res, err := nlp.Parse(raw, now, time.Local)
	if err != nil {
		return st.modalError.Render(truncateRunes(err.Error(), innerW))
	}
	ev := res.Event
	parts := []string{st.hintDate.Render("→ " + formatDetailTime(ev))}
	if badge := renderPriorityBadge(ev.Priority, st); badge != "" {
		parts = append(parts, badge)
	}
	parts = append(parts, st.detailValue.Render(ev.Summary))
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
		st.detailValue.Render("Lunch ") +
		st.hintDate.Render("tomorrow 12:30 ") +
		st.hintLoc.Render("@Cafe ") +
		st.prioHigh.Render("p1 ") +
		st.tagBadge.Render("#work ") +
		st.hintNote.Render("// bring slides")
}

func renderDockedBox(title, footer string, body []string, st styles, width int) string {
	b := st.dockBorder
	innerW := maxInt(width-2, 10)
	maxRowW := maxInt(innerW-4, 4)
	clip := lipgloss.NewStyle().MaxWidth(maxRowW)

	tl, tr, bl, br := "┌", "┐", "└", "┘"
	if st.rounded {
		tl, tr, bl, br = "╭", "╮", "╰", "╯"
	}

	titleSeg := " " + st.modalTitle.Render(title) + " "
	topFill := maxInt(innerW-1-lipgloss.Width(titleSeg), 1)
	top := b.Render(tl+"─") + titleSeg + b.Render(strings.Repeat("─", topFill)+tr)

	lines := make([]string, 0, len(body)+2)
	lines = append(lines, top)
	for _, row := range body {
		content := "  " + clip.Render(row)
		pad := maxInt(innerW-lipgloss.Width(content), 0)
		lines = append(lines, b.Render("│")+content+strings.Repeat(" ", pad)+b.Render("│"))
	}

	footClip := lipgloss.NewStyle().MaxWidth(maxInt(innerW-5, 4)).Render(st.modalHint.Render(footer))
	footSeg := " " + footClip + " "
	botFill := maxInt(innerW-2-lipgloss.Width(footSeg), 1)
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
		st.detailLabel.Render("NAVIGATION"),
		row("j/k  g/G", "Move down/up  |  Jump to first/last event"),
		row("h/l  t", "Prev/next day, week, or month  |  Jump to today"),
		row("1 / 2 / 3", "Switch between Day, Week, and Month views"),
		row("/  r  T", "Search (#work, p1)  |  Sync  |  Pick theme"),
		"",
		st.detailLabel.Render("EVENTS & NOTES"),
		row("a  |  e", "Add event in plain English  |  Edit selected event"),
		row("N  |  d", "Add/edit notes on event  |  Delete event"),
		"",
		st.detailLabel.Render("HOW TO TYPE EVENTS (PLAIN ENGLISH)"),
		row("Date/Time", "today, tomorrow, next fri, Dec 15, 2pm, 9-11am, for 45m"),
		row("Place", `@Cafe  or  @"Blue Bottle"`),
		row("Priority", "p1 (high), p2 (medium), p3 (low)"),
		row("Tags", "#work  #personal  #errands"),
		row("Notes", "// anything after // becomes the event note"),
		st.itemMuted.Render("Ex: ") +
			st.detailValue.Render("Roadmap next mon 10am for 1h @HQ p1 #work // slides"),
		st.modalHint.Render("[?/esc/q] close help"),
	}
	maxInner := maxInt(height-4, 6)
	if len(lines) > maxInner {
		lines = lines[:maxInner]
	}
	box := st.modalBox.Width(boxW).Padding(0, 2).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}
