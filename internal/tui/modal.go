package tui

import (
	"errors"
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
	modalQuickAdd
	modalCreate
	modalEdit
	modalDelete
	modalTheme
)

const (
	fieldTitle = iota
	fieldDate
	fieldStart
	fieldEnd
	fieldLocation
	fieldDescription
	fieldCount
)

var formLabels = [fieldCount]string{
	"Title",
	"Date (YYYY-MM-DD)",
	"Start (HH:MM, blank=all day)",
	"End (HH:MM)",
	"Location",
	"Description",
}

type modalState struct {
	kind      modalKind
	inputs    []textInput
	focus     int
	target    model.Event
	themeIdx  int
	prevTheme string
	errMsg    string
}

func (m modalState) active() bool {
	return m.kind != modalNone
}

func openQuickAddModal(width int) modalState {
	w := minInt(maxInt(width-16, 24), 56)
	ti := newInput("Lunch with Alex tomorrow 12:30", "", w)
	ti.Focus()
	return modalState{
		kind:   modalQuickAdd,
		inputs: []textInput{ti},
		focus:  0,
	}
}

func openCreateModal(anchor time.Time, width int) modalState {
	w := minInt(maxInt(width-16, 24), 56)
	local := anchor.In(time.Local)
	inputs := make([]textInput, fieldCount)
	inputs[fieldTitle] = newInput("Event title", "", w)
	inputs[fieldDate] = newInput("YYYY-MM-DD", local.Format("2006-01-02"), w)
	inputs[fieldStart] = newInput("HH:MM", "09:00", w)
	inputs[fieldEnd] = newInput("HH:MM", "10:00", w)
	inputs[fieldLocation] = newInput("Optional location", "", w)
	inputs[fieldDescription] = newInput("Optional description", "", w)
	inputs[fieldTitle].Focus()
	return modalState{
		kind:   modalCreate,
		inputs: inputs,
		focus:  fieldTitle,
	}
}

func openEditModal(ev model.Event, width int) modalState {
	w := minInt(maxInt(width-16, 24), 56)
	startStr := ""
	endStr := ""
	if ev.Kind != model.AllDay {
		startStr = ev.Start.In(time.Local).Format("15:04")
		endStr = ev.End.In(time.Local).Format("15:04")
	}
	inputs := make([]textInput, fieldCount)
	inputs[fieldTitle] = newInput("Event title", ev.Summary, w)
	inputs[fieldDate] = newInput("YYYY-MM-DD", ev.Start.In(time.Local).Format("2006-01-02"), w)
	inputs[fieldStart] = newInput("HH:MM", startStr, w)
	inputs[fieldEnd] = newInput("HH:MM", endStr, w)
	inputs[fieldLocation] = newInput("Optional location", ev.Location, w)
	inputs[fieldDescription] = newInput("Optional description", ev.Description, w)
	inputs[fieldTitle].Focus()
	return modalState{
		kind:   modalEdit,
		inputs: inputs,
		focus:  fieldTitle,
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

func (m *modalState) shiftFocus(delta int) tea.Cmd {
	if len(m.inputs) == 0 {
		return nil
	}
	m.inputs[m.focus].Blur()
	m.focus = (m.focus + delta + len(m.inputs)) % len(m.inputs)
	return m.inputs[m.focus].Focus()
}

func (m *modalState) updateFocused(msg tea.Msg) tea.Cmd {
	if m.focus < 0 || m.focus >= len(m.inputs) {
		return nil
	}
	var cmd tea.Cmd
	m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
	return cmd
}

func parseEventForm(
	m modalState,
	calendarID string,
	existing model.Event,
	loc *time.Location,
) (model.Event, error) {
	if len(m.inputs) < fieldCount {
		return model.Event{}, errors.New("incomplete form")
	}
	title := strings.TrimSpace(m.inputs[fieldTitle].Value())
	if title == "" {
		return model.Event{}, errors.New("title is required")
	}
	dateStr := strings.TrimSpace(m.inputs[fieldDate].Value())
	day, err := time.ParseInLocation("2006-01-02", dateStr, loc)
	if err != nil {
		return model.Event{}, errors.New("date must be YYYY-MM-DD")
	}

	startStr := strings.TrimSpace(m.inputs[fieldStart].Value())
	endStr := strings.TrimSpace(m.inputs[fieldEnd].Value())
	kind, startTime, endTime, err := parseEventTimes(day, startStr, endStr, loc)
	if err != nil {
		return model.Event{}, err
	}

	ev := existing
	if ev.CalendarID == "" {
		ev.CalendarID = calendarID
	}
	ev.Summary = title
	ev.Kind = kind
	ev.Start = startTime
	ev.End = endTime
	ev.Location = strings.TrimSpace(m.inputs[fieldLocation].Value())
	ev.Description = strings.TrimSpace(m.inputs[fieldDescription].Value())
	ev.Status = model.Confirmed
	return ev, nil
}

func parseEventTimes(
	day time.Time,
	startStr, endStr string,
	loc *time.Location,
) (model.Kind, time.Time, time.Time, error) {
	if startStr == "" && endStr == "" {
		s := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
		return model.AllDay, s, s.AddDate(0, 0, 1), nil
	}
	st, err := time.Parse("15:04", startStr)
	if err != nil {
		return "", time.Time{}, time.Time{}, errors.New("start must be HH:MM")
	}
	et, err := time.Parse("15:04", endStr)
	if err != nil {
		return "", time.Time{}, time.Time{}, errors.New("end must be HH:MM")
	}
	startTime := time.Date(day.Year(), day.Month(), day.Day(), st.Hour(), st.Minute(), 0, 0, loc)
	endTime := time.Date(day.Year(), day.Month(), day.Day(), et.Hour(), et.Minute(), 0, 0, loc)
	if !endTime.After(startTime) {
		return "", time.Time{}, time.Time{}, errors.New("end must be after start")
	}
	return model.Timed, startTime, endTime, nil
}

func renderModal(m modalState, now time.Time, st styles, width, height int) string {
	boxW := minInt(maxInt(width-8, 30), 66)
	var lines []string

	switch m.kind {
	case modalQuickAdd:
		lines = renderQuickAddLines(m, now, st, boxW-6)
	case modalCreate, modalEdit:
		lines = renderFormLines(m, st)
	case modalDelete:
		prompt := fmt.Sprintf("Delete %q?", eventTitle(m.target))
		lines = append(lines,
			st.modalTitle.Render("DELETE EVENT"),
			"",
			st.detailValue.Render(truncateRunes(prompt, boxW-6)),
			st.itemMuted.Render(formatDetailTime(m.target)),
			"",
			st.modalHint.Render("[y] confirm delete   [n/esc] cancel"),
		)
	case modalTheme:
		lines = renderThemeLines(m, st, boxW-6)
	}

	if m.errMsg != "" {
		lines = append(lines, "", st.modalError.Render(m.errMsg))
	}

	box := st.modalBox.Width(boxW).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

func renderQuickAddLines(m modalState, now time.Time, st styles, innerW int) []string {
	lines := []string{
		st.modalTitle.Render("QUICK ADD"),
		"",
		st.modalLabelActive.Render("Natural language event"),
		m.inputs[0].View(st),
		"",
	}
	raw := strings.TrimSpace(m.inputs[0].Value())
	if raw == "" {
		lines = append(
			lines,
			st.modalHint.Render("e.g. Lunch with Alex tomorrow 12:30 for 45m @Cafe"),
		)
	} else {
		res, err := nlp.Parse(raw, now, time.Local)
		if err != nil {
			lines = append(lines, st.modalError.Render("preview: "+err.Error()))
		} else {
			ev := res.Event
			lines = append(
				lines,
				st.detailLabel.Render("PREVIEW"),
				detailField("TITLE", ev.Summary, innerW, st.detailLabel, st.detailValue),
				detailField("WHEN ", formatDetailTime(ev), innerW, st.detailLabel, st.detailValue),
			)
			if ev.Location != "" {
				f := detailField("LOC  ", ev.Location, innerW, st.detailLabel, st.detailValue)
				lines = append(lines, f)
			}
		}
	}
	lines = append(lines, "", st.modalHint.Render("[enter] submit   [esc] cancel"))
	return lines
}

func renderFormLines(m modalState, st styles) []string {
	title := "NEW EVENT"
	if m.kind == modalEdit {
		title = "EDIT EVENT"
	}
	lines := []string{st.modalTitle.Render(title), ""}
	for i, lbl := range formLabels {
		lStyle := st.modalLabel
		if i == m.focus {
			lStyle = st.modalLabelActive
		}
		lines = append(lines, lStyle.Render(lbl), m.inputs[i].View(st))
	}
	hint := "[tab] next  [shift+tab] prev  [enter] save  [esc] cancel"
	return append(lines, "", st.modalHint.Render(hint))
}

func renderThemeLines(m modalState, st styles, innerW int) []string {
	lines := []string{st.modalTitle.Render("SELECT THEME"), ""}
	for i, th := range builtinThemes {
		marker := "  "
		row := fmt.Sprintf("%s%-16s  %s", marker, th.ID, th.Name)
		if i == m.themeIdx {
			row = fmt.Sprintf("> %-16s  %s", th.ID, th.Name)
			lines = append(lines, st.itemSelected.Width(innerW).Render(truncateRunes(row, innerW)))
		} else {
			lines = append(lines, st.item.Render(truncateRunes(row, innerW)))
		}
	}
	lines = append(lines, "", st.modalHint.Render("[j/k] preview   [enter] save   [esc] cancel"))
	return lines
}
