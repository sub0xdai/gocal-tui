package tui

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/sub0xdai/gocal-tui/internal/model"
	"github.com/sub0xdai/gocal-tui/internal/nlp"
	"github.com/sub0xdai/gocal-tui/internal/sync"
)

var ErrOffline = errors.New("tui: offline write unavailable")

type Cache interface {
	Calendars(ctx context.Context) ([]model.Calendar, error)
	UpsertCalendars(ctx context.Context, calendars []model.Calendar) error
	Events(ctx context.Context, from, to time.Time) ([]model.Event, error)
	UpsertEvents(ctx context.Context, events []model.Event) error
	DeleteEvent(ctx context.Context, calendarID, eventID string) error
	EnqueueOp(ctx context.Context, op model.PendingOp) (int64, error)
	PendingOpCount(ctx context.Context) (int, error)
}

type Syncer interface {
	Sync(ctx context.Context) (sync.Result, error)
	Full(ctx context.Context) (sync.Result, error)
}

type Writer interface {
	Insert(ctx context.Context, event model.Event) (model.Event, error)
	Patch(ctx context.Context, event model.Event) (model.Event, error)
	Delete(ctx context.Context, calendarID, eventID string) error
}

type Options struct {
	Theme     string
	SaveTheme func(themeID string) error
}

type viewMode int

const (
	viewAgenda viewMode = iota
	viewWeek
	viewMonth
)

type syncDoneMsg struct {
	result sync.Result
	err    error
}

type insertDoneMsg struct {
	tempID     string
	calendarID string
	event      model.Event
	err        error
}

type patchDoneMsg struct {
	prev  model.Event
	event model.Event
	err   error
}

type deleteDoneMsg struct {
	prev model.Event
	err  error
}

type App struct {
	ctx          context.Context
	cache        Cache
	syncer       Syncer
	writer       Writer
	now          func() time.Time
	themeID      string
	saveTheme    func(string) error
	styles       styles
	width        int
	height       int
	view         viewMode
	anchor       time.Time
	calendars    []model.Calendar
	events       []model.Event
	visible      []model.Event
	cursor       int
	filterActive bool
	filterQuery  string
	filterInput  textInput
	modal        modalState
	syncing      bool
	lastSync     time.Time
	pendingCount int
	statusMsg    string
	errMsg       string
	tempSeq      int
}

func Run(ctx context.Context, cache Cache, syncer Syncer, writer Writer, opts Options) error {
	app := newApp(ctx, cache, syncer, writer, time.Now, opts)
	_, err := tea.NewProgram(app, tea.WithContext(ctx)).Run()
	return err
}

func newApp(
	ctx context.Context,
	cache Cache,
	syncer Syncer,
	writer Writer,
	now func() time.Time,
	opts Options,
) *App {
	if ctx == nil {
		ctx = context.Background()
	}
	if now == nil {
		now = time.Now
	}
	fi := newInput("filter events...", "", 30)
	fi.Prompt = "/ "

	th := DefaultTheme()
	if found, ok := ThemeByID(opts.Theme); ok {
		th = found
	}

	a := &App{
		ctx:         ctx,
		cache:       cache,
		syncer:      syncer,
		writer:      writer,
		now:         now,
		themeID:     th.ID,
		saveTheme:   opts.SaveTheme,
		styles:      newStyles(th.palette),
		width:       100,
		height:      30,
		view:        viewAgenda,
		anchor:      now().In(time.Local),
		filterInput: fi,
	}
	a.reloadFromCache()
	a.jumpCursorToNext()
	return a
}

func (a *App) Init() tea.Cmd {
	if a.syncer == nil {
		return nil
	}
	a.syncing = true
	return a.syncCmd()
}

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		a.width = m.Width
		a.height = m.Height
		return a, nil
	case syncDoneMsg:
		return a.handleSyncDone(m)
	case insertDoneMsg:
		return a.handleInsertDone(m)
	case patchDoneMsg:
		return a.handlePatchDone(m)
	case deleteDoneMsg:
		return a.handleDeleteDone(m)
	case tea.KeyPressMsg:
		return a.handleKey(m)
	case tea.MouseClickMsg:
		return a.handleMouseClick(m)
	case tea.MouseWheelMsg:
		return a.handleMouseWheel(m)
	}
	if a.modal.active() {
		return a, a.modal.updateInput(msg)
	}
	if a.filterActive {
		var cmd tea.Cmd
		a.filterInput, cmd = a.filterInput.Update(msg)
		a.filterQuery = a.filterInput.Value()
		a.rebuildVisible()
		return a, cmd
	}
	return a, nil
}

func (a *App) View() tea.View {
	hdr := a.renderHeader()
	bar := a.renderStatusBar()
	bodyH := maxInt(a.height-2, 4)

	var body string
	switch {
	case a.modal.isDocked():
		dock := renderDockedModal(a.modal, a.now(), a.styles, a.width)
		dockH := lipgloss.Height(dock)
		mainH := maxInt(bodyH-dockH, 4)
		body = lipgloss.JoinVertical(lipgloss.Left, a.renderMainView(mainH), dock)
	case a.modal.kind == modalTheme:
		body = renderThemeModal(a.modal, a.styles, a.width, bodyH)
	case a.modal.kind == modalHelp:
		body = renderHelpModal(a.styles, a.width, bodyH)
	default:
		body = a.renderMainView(bodyH)
	}

	content := lipgloss.JoinVertical(lipgloss.Left, hdr, body, bar)
	v := tea.NewView(content)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func (a *App) renderMainView(height int) string {
	switch a.view {
	case viewWeek:
		return renderWeekView(a.visible, a.cursor, a.anchor, a.now(), a.styles, a.width, height)
	case viewMonth:
		return renderMonthView(a.visible, a.cursor, a.anchor, a.now(), a.styles, a.width, height)
	default:
		return renderAgendaView(a.visible, a.cursor, a.now(), a.styles, a.width, height)
	}
}

func (a *App) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return a, tea.Quit
	}
	if a.modal.active() {
		return a.handleModalKey(msg)
	}
	if a.filterActive {
		return a.handleFilterKey(msg)
	}
	return a.handleNormalKey(msg)
}

func (a *App) handleFilterKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		a.filterActive = false
		a.filterInput.Blur()
		return a, nil
	case "esc":
		a.filterActive = false
		a.filterInput.Blur()
		a.filterInput.SetValue("")
		a.filterQuery = ""
		a.rebuildVisible()
		return a, nil
	}
	var cmd tea.Cmd
	a.filterInput, cmd = a.filterInput.Update(msg)
	a.filterQuery = a.filterInput.Value()
	a.rebuildVisible()
	return a, cmd
}

func (a *App) handleNormalKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	a.errMsg = ""
	a.statusMsg = ""
	switch msg.String() {
	case "q":
		return a, tea.Quit
	case "1":
		a.view = viewAgenda
		a.rebuildVisible()
	case "2":
		a.view = viewWeek
		a.rebuildVisible()
	case "3":
		a.view = viewMonth
		a.rebuildVisible()
	case "j", "down":
		if a.cursor+1 < len(a.visible) {
			a.cursor++
		}
	case "k", "up":
		if a.cursor > 0 {
			a.cursor--
		}
	case "g":
		a.cursor = 0
	case "G":
		if len(a.visible) > 0 {
			a.cursor = len(a.visible) - 1
		}
	case "h", "left":
		a.shiftAnchor(-1)
	case "l", "right":
		a.shiftAnchor(1)
	case "t":
		a.anchor = a.now().In(time.Local)
		a.reloadFromCache()
		a.jumpCursorToNext()
	case "/":
		a.filterActive = true
		return a, a.filterInput.Focus()
	case "esc":
		if a.filterQuery != "" {
			a.filterQuery = ""
			a.filterInput.SetValue("")
			a.rebuildVisible()
		}
		a.errMsg = ""
	case "r":
		return a.triggerSync()
	case "T":
		a.modal = openThemeModal(a.themeID)
	case "?":
		a.modal = modalState{kind: modalHelp}
	case "a", "n", "e", "N", "d":
		return a.openWriteModal(msg.String())
	}
	return a, nil
}

func (a *App) openWriteModal(key string) (tea.Model, tea.Cmd) {
	a.errMsg = ""
	switch key {
	case "a", "n":
		a.modal = openAddModal(a.width)
	case "e":
		if ev, ok := a.selectedEvent(); ok {
			a.modal = openEditModal(ev, a.width)
		}
	case "N":
		if ev, ok := a.selectedEvent(); ok {
			a.modal = openNotesModal(ev, a.width)
		}
	case "d":
		if ev, ok := a.selectedEvent(); ok {
			a.modal = openDeleteModal(ev)
		}
	}
	return a, nil
}

func (a *App) handleModalKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if a.modal.kind == modalTheme {
		return a.handleThemeModalKey(key)
	}
	if a.modal.kind == modalHelp {
		if key == "esc" || key == "?" || key == "q" || key == "enter" {
			a.modal = modalState{}
		}
		return a, nil
	}
	if key == "esc" {
		a.modal = modalState{}
		return a, nil
	}
	if a.modal.kind == modalDelete {
		if key == "y" {
			return a.submitDelete()
		}
		if key == "n" {
			a.modal = modalState{}
		}
		return a, nil
	}
	if key == "enter" {
		return a.submitModal()
	}
	return a, a.modal.updateInput(msg)
}

func (a *App) handleThemeModalKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc", "q":
		a.applyTheme(a.modal.prevTheme)
		a.modal = modalState{}
	case "j", "down":
		a.shiftTheme(1)
	case "k", "up":
		a.shiftTheme(-1)
	case "enter":
		th := builtinThemes[a.modal.themeIdx]
		a.applyTheme(th.ID)
		a.modal = modalState{}
		if a.saveTheme != nil {
			if err := a.saveTheme(th.ID); err != nil {
				a.errMsg = err.Error()
				return a, nil
			}
		}
		a.statusMsg = "theme: " + th.Name
	}
	return a, nil
}

func (a *App) shiftTheme(delta int) {
	n := len(builtinThemes)
	a.modal.themeIdx = (a.modal.themeIdx + delta + n) % n
	a.applyTheme(builtinThemes[a.modal.themeIdx].ID)
}

func (a *App) applyTheme(id string) {
	th := DefaultTheme()
	if found, ok := ThemeByID(id); ok {
		th = found
	}
	a.themeID = th.ID
	a.styles = newStyles(th.palette)
}

func (a *App) submitModal() (tea.Model, tea.Cmd) {
	switch a.modal.kind {
	case modalAdd:
		text := strings.TrimSpace(a.modal.input.Value())
		res, err := nlp.Parse(text, a.now(), time.Local)
		if err != nil {
			a.modal.errMsg = err.Error()
			return a, nil
		}
		ev := res.Event
		ev.CalendarID = a.primaryCalendarID()
		return a.createEvent(ev)
	case modalEdit:
		return a.submitEdit()
	case modalNotes:
		return a.submitNotes()
	}
	return a, nil
}

func (a *App) createEvent(ev model.Event) (tea.Model, tea.Cmd) {
	a.tempSeq++
	tempID := fmt.Sprintf("local-%d", a.tempSeq)
	ev.ID = tempID
	a.modal = modalState{}

	if a.cache != nil {
		if err := a.ensureLocalCalendar(ev.CalendarID); err != nil {
			a.errMsg = err.Error()
			return a, nil
		}
		if err := a.cache.UpsertEvents(a.ctx, []model.Event{ev}); err != nil {
			a.errMsg = err.Error()
			return a, nil
		}
		if a.writer == nil {
			if err := a.enqueueLocalOp(model.OpCreate, ev); err != nil {
				a.errMsg = err.Error()
				return a, nil
			}
			a.reloadFromCache()
			return a, nil
		}
		a.reloadFromCache()
	}
	if a.writer == nil {
		return a, nil
	}
	a.statusMsg = "saving..."
	return a, a.insertCmd(tempID, ev)
}

func (a *App) submitEdit() (tea.Model, tea.Cmd) {
	prev := a.modal.target
	text := strings.TrimSpace(a.modal.input.Value())
	res, err := nlp.Parse(text, a.now(), time.Local)
	if err != nil {
		a.modal.errMsg = err.Error()
		return a, nil
	}
	updated := prev
	updated.Summary = res.Event.Summary
	updated.Kind = res.Event.Kind
	updated.Start = res.Event.Start
	updated.End = res.Event.End
	updated.Location = res.Event.Location
	updated.Description = res.Event.Description
	updated.Priority = res.Event.Priority
	updated.Tags = res.Event.Tags
	updated.Status = model.Confirmed
	a.modal = modalState{}

	return a.applyEventUpdate(prev, updated)
}

func (a *App) submitNotes() (tea.Model, tea.Cmd) {
	prev := a.modal.target
	updated := prev
	updated.Description = strings.TrimSpace(a.modal.input.Value())
	a.modal = modalState{}
	return a.applyEventUpdate(prev, updated)
}

func (a *App) applyEventUpdate(prev, updated model.Event) (tea.Model, tea.Cmd) {

	if a.cache != nil {
		if err := a.cache.UpsertEvents(a.ctx, []model.Event{updated}); err != nil {
			a.errMsg = err.Error()
			return a, nil
		}
		if a.writer == nil {
			if err := a.enqueueLocalOp(model.OpUpdate, updated); err != nil {
				a.errMsg = err.Error()
				return a, nil
			}
			a.reloadFromCache()
			return a, nil
		}
		a.reloadFromCache()
	}
	if a.writer == nil {
		return a, nil
	}
	a.statusMsg = "updating..."
	return a, a.patchCmd(prev, updated)
}

func (a *App) submitDelete() (tea.Model, tea.Cmd) {
	prev := a.modal.target
	a.modal = modalState{}

	if a.cache != nil {
		if err := a.cache.DeleteEvent(a.ctx, prev.CalendarID, prev.ID); err != nil {
			a.errMsg = err.Error()
			return a, nil
		}
		if a.writer == nil {
			if err := a.enqueueLocalOp(model.OpDelete, prev); err != nil {
				a.errMsg = err.Error()
				return a, nil
			}
			a.reloadFromCache()
			return a, nil
		}
		a.reloadFromCache()
	}
	if a.writer == nil {
		return a, nil
	}
	a.statusMsg = "deleting..."
	return a, a.deleteCmd(prev)
}

func (a *App) ensureLocalCalendar(calendarID string) error {
	for _, c := range a.calendars {
		if c.ID == calendarID {
			return nil
		}
	}
	return a.cache.UpsertCalendars(a.ctx, []model.Calendar{{
		ID:       calendarID,
		Summary:  calendarID,
		Primary:  calendarID == "primary",
		Selected: true,
	}})
}

func (a *App) enqueueLocalOp(kind model.OpKind, ev model.Event) error {
	_, err := a.cache.EnqueueOp(a.ctx, model.PendingOp{
		Kind:       kind,
		CalendarID: ev.CalendarID,
		EventID:    ev.ID,
		Event:      ev,
		CreatedAt:  a.now().UTC(),
	})
	return err
}

func (a *App) triggerSync() (tea.Model, tea.Cmd) {
	if a.syncer == nil {
		a.reloadFromCache()
		a.statusMsg = "local mode (connect Google with 'gocal-tui auth')"
		return a, nil
	}
	a.syncing = true
	a.errMsg = ""
	return a, a.syncCmd()
}

func (a *App) syncCmd() tea.Cmd {
	syncer := a.syncer
	ctx := a.ctx
	return func() tea.Msg {
		res, err := syncer.Sync(ctx)
		return syncDoneMsg{result: res, err: err}
	}
}

func (a *App) insertCmd(tempID string, ev model.Event) tea.Cmd {
	writer := a.writer
	ctx := a.ctx
	return func() tea.Msg {
		created, err := writer.Insert(ctx, ev)
		return insertDoneMsg{
			tempID:     tempID,
			calendarID: ev.CalendarID,
			event:      created,
			err:        err,
		}
	}
}

func (a *App) patchCmd(prev, updated model.Event) tea.Cmd {
	writer := a.writer
	ctx := a.ctx
	return func() tea.Msg {
		saved, err := writer.Patch(ctx, updated)
		return patchDoneMsg{prev: prev, event: saved, err: err}
	}
}

func (a *App) deleteCmd(prev model.Event) tea.Cmd {
	writer := a.writer
	ctx := a.ctx
	return func() tea.Msg {
		err := writer.Delete(ctx, prev.CalendarID, prev.ID)
		return deleteDoneMsg{prev: prev, err: err}
	}
}

func (a *App) handleSyncDone(m syncDoneMsg) (tea.Model, tea.Cmd) {
	a.syncing = false
	if m.err != nil {
		a.errMsg = m.err.Error()
		return a, nil
	}
	a.errMsg = ""
	a.lastSync = m.result.FinishedAt
	if a.lastSync.IsZero() {
		a.lastSync = a.now()
	}
	a.reloadFromCache()
	return a, nil
}

func (a *App) handleInsertDone(m insertDoneMsg) (tea.Model, tea.Cmd) {
	a.statusMsg = ""
	if m.err != nil {
		a.errMsg = m.err.Error()
		if a.cache != nil {
			_ = a.cache.DeleteEvent(a.ctx, m.calendarID, m.tempID)
			a.reloadFromCache()
		}
		return a, nil
	}
	a.errMsg = ""
	if a.cache != nil {
		_ = a.cache.DeleteEvent(a.ctx, m.calendarID, m.tempID)
		if err := a.cache.UpsertEvents(a.ctx, []model.Event{m.event}); err != nil {
			a.errMsg = err.Error()
			return a, nil
		}
		a.reloadFromCache()
	}
	return a, nil
}

func (a *App) handlePatchDone(m patchDoneMsg) (tea.Model, tea.Cmd) {
	a.statusMsg = ""
	if m.err != nil {
		a.errMsg = m.err.Error()
		if a.cache != nil {
			_ = a.cache.UpsertEvents(a.ctx, []model.Event{m.prev})
			a.reloadFromCache()
		}
		return a, nil
	}
	a.errMsg = ""
	if a.cache != nil {
		if err := a.cache.UpsertEvents(a.ctx, []model.Event{m.event}); err != nil {
			a.errMsg = err.Error()
			return a, nil
		}
		a.reloadFromCache()
	}
	return a, nil
}

func (a *App) handleDeleteDone(m deleteDoneMsg) (tea.Model, tea.Cmd) {
	a.statusMsg = ""
	if m.err != nil {
		a.errMsg = m.err.Error()
		if a.cache != nil {
			_ = a.cache.UpsertEvents(a.ctx, []model.Event{m.prev})
			a.reloadFromCache()
		}
		return a, nil
	}
	a.errMsg = ""
	return a, nil
}

func (a *App) shiftAnchor(dir int) {
	switch a.view {
	case viewWeek:
		a.anchor = a.anchor.AddDate(0, 0, dir*7)
	case viewMonth:
		a.anchor = a.anchor.AddDate(0, dir, 0)
	default:
		a.anchor = a.anchor.AddDate(0, 0, dir)
	}
	a.reloadFromCache()
}

func (a *App) reloadFromCache() {
	if a.cache == nil {
		return
	}
	cals, err := a.cache.Calendars(a.ctx)
	if err == nil {
		a.calendars = cals
	}
	from := a.anchor.AddDate(0, 0, -30)
	to := a.anchor.AddDate(0, 0, 180)
	evs, err := a.cache.Events(a.ctx, from, to)
	if err != nil {
		a.errMsg = err.Error()
		return
	}
	sortEvents(evs)
	a.events = evs
	if count, err := a.cache.PendingOpCount(a.ctx); err == nil {
		a.pendingCount = count
	}
	a.rebuildVisible()
}

func (a *App) rebuildVisible() {
	var selectedID string
	if ev, ok := a.selectedEvent(); ok {
		selectedID = ev.CalendarID + "/" + ev.ID
	}

	q := strings.ToLower(strings.TrimSpace(a.filterQuery))
	loc := time.Local
	dayStart := time.Date(a.anchor.Year(), a.anchor.Month(), a.anchor.Day(), 0, 0, 0, 0, loc)
	wStart := weekStart(a.anchor.In(loc))
	wEnd := wStart.AddDate(0, 0, 7)
	mStart, mEnd, _ := monthGridBounds(a.anchor.In(loc))

	out := make([]model.Event, 0, len(a.events))
	for _, ev := range a.events {
		if ev.Status == model.Cancelled {
			continue
		}
		switch a.view {
		case viewWeek:
			if !eventOverlapsDay(ev, wStart, wEnd) {
				continue
			}
		case viewMonth:
			if !eventOverlapsDay(ev, mStart, mEnd) {
				continue
			}
		default:
			agendaEnd := dayStart.AddDate(0, 0, 14)
			if !eventOverlapsDay(ev, dayStart, agendaEnd) {
				continue
			}
		}
		if q != "" && !matchesFilter(ev, q) {
			continue
		}
		out = append(out, ev)
	}
	a.visible = out

	if selectedID != "" {
		for i, ev := range a.visible {
			if ev.CalendarID+"/"+ev.ID == selectedID {
				a.cursor = i
				return
			}
		}
	}
	if a.cursor >= len(a.visible) {
		a.cursor = maxInt(len(a.visible)-1, 0)
	}
}

func (a *App) jumpCursorToNext() {
	idx := findNextEventIndex(a.visible, a.now())
	if idx >= 0 {
		a.cursor = idx
	} else {
		a.cursor = 0
	}
}

func (a *App) selectedEvent() (model.Event, bool) {
	if a.cursor < 0 || a.cursor >= len(a.visible) {
		return model.Event{}, false
	}
	return a.visible[a.cursor], true
}

func (a *App) primaryCalendarID() string {
	for _, c := range a.calendars {
		if c.Primary {
			return c.ID
		}
	}
	if len(a.calendars) > 0 {
		return a.calendars[0].ID
	}
	return "primary"
}

func (a *App) renderHeader() string {
	agendaTab := a.styles.headerMuted.Render("1 AGENDA")
	weekTab := a.styles.headerMuted.Render("2 WEEK")
	monthTab := a.styles.headerMuted.Render("3 MONTH")
	switch a.view {
	case viewAgenda:
		agendaTab = a.styles.headerActive.Render("1 AGENDA")
	case viewWeek:
		weekTab = a.styles.headerActive.Render("2 WEEK")
	case viewMonth:
		monthTab = a.styles.headerActive.Render("3 MONTH")
	}

	var dateLabel string
	switch a.view {
	case viewWeek:
		ws := weekStart(a.anchor.In(time.Local))
		we := ws.AddDate(0, 0, 6)
		dateLabel = fmt.Sprintf("%s - %s", ws.Format("02 Jan"), we.Format("02 Jan 2006"))
	case viewMonth:
		dateLabel = a.anchor.In(time.Local).Format("January 2006")
	default:
		as := a.anchor.In(time.Local)
		ae := as.AddDate(0, 0, 13)
		dateLabel = fmt.Sprintf("%s - %s", as.Format("02 Jan"), ae.Format("02 Jan 2006"))
	}

	left := agendaTab + " " + weekTab + " " + monthTab + " " + a.styles.header.Render(dateLabel)
	if a.filterActive {
		left = left + " " + a.filterInput.View(a.styles)
	} else if a.filterQuery != "" {
		left = left + " " + a.styles.statusSync.Render("FILTER: "+a.filterQuery)
	}
	return a.styles.header.Width(a.width).MaxWidth(a.width).Render(left)
}

func (a *App) renderStatusBar() string {
	hints := "j/k nav  h/l date  1/2/3 view  / find  a/e/N/d edit  T theme  ? help  q quit"
	var right string
	switch {
	case a.errMsg != "":
		maxErr := maxInt(a.width-18, 24)
		right = a.styles.statusError.Render("ERR: " + truncateRunes(a.errMsg, maxErr))
	case a.statusMsg != "":
		right = a.styles.statusSync.Render(a.statusMsg)
	case a.syncing:
		right = a.styles.statusSync.Render("syncing...")
	case !a.lastSync.IsZero():
		right = a.styles.statusSync.Render("synced " + a.lastSync.In(time.Local).Format("15:04:05"))
	case a.syncer == nil:
		right = a.styles.itemMuted.Render("local")
	default:
		right = a.styles.itemMuted.Render("ready")
	}
	if a.syncer != nil && a.pendingCount > 0 {
		badge := a.styles.statusSync.Render(fmt.Sprintf("%d pending", a.pendingCount))
		right = badge + "  " + right
	}

	avail := maxInt(a.width-lipgloss.Width(right)-4, 0)
	left := truncateRunes(hints, avail)
	gap := maxInt(a.width-lipgloss.Width(left)-lipgloss.Width(right)-2, 1)
	line := left + strings.Repeat(" ", gap) + right
	return a.styles.statusBar.Width(a.width).MaxWidth(a.width).Render(line)
}

func sortEvents(events []model.Event) {
	sort.Slice(events, func(i, j int) bool {
		if !events[i].Start.Equal(events[j].Start) {
			return events[i].Start.Before(events[j].Start)
		}
		if !events[i].End.Equal(events[j].End) {
			return events[i].End.Before(events[j].End)
		}
		if events[i].Summary != events[j].Summary {
			return events[i].Summary < events[j].Summary
		}
		return events[i].ID < events[j].ID
	})
}

func matchesFilter(ev model.Event, q string) bool {
	if strings.Contains(strings.ToLower(ev.Summary), q) ||
		strings.Contains(strings.ToLower(ev.Location), q) ||
		strings.Contains(strings.ToLower(ev.Description), q) ||
		strings.Contains(strings.ToLower(ev.Organizer), q) {
		return true
	}
	if lbl := strings.ToLower(ev.Priority.Label()); lbl != "" && strings.Contains(lbl, q) {
		return true
	}
	for _, t := range ev.Tags {
		if strings.Contains("#"+strings.ToLower(t), q) {
			return true
		}
	}
	return false
}
