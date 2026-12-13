package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/sub0xdai/gocal-tui/internal/eventdoc"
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

type TaskSource interface {
	Path() string
	List(ctx context.Context) ([]model.Task, error)
	Add(ctx context.Context, text string) (model.Task, error)
	Done(ctx context.Context, line int) error
}

type Options struct {
	Theme       string
	SaveTheme   func(themeID string) error
	Tasks       TaskSource
	ShowTasks   bool
	Editor      string
	OpenURL     func(url string) error
	InitialView string
	InitialDate time.Time
	WatchPaths  []string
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

type tasksLoadedMsg struct {
	tasks []model.Task
	err   error
}

type taskOpDoneMsg struct {
	status string
	err    error
}

type editorDoneMsg struct {
	prev       model.Event
	path       string
	cleanupDir string
	err        error
}

type todoEditorDoneMsg struct {
	err error
}

type watchTickMsg struct{}

type openURLDoneMsg struct {
	err error
}

type App struct {
	ctx          context.Context
	cache        Cache
	syncer       Syncer
	writer       Writer
	taskSrc      TaskSource
	editor       string
	openURL      func(string) error
	now          func() time.Time
	themeID      string
	saveTheme    func(string) error
	styles       styles
	width        int
	height       int
	view         viewMode
	anchor       time.Time
	monthDrill   bool
	pendingKey   string
	showTasks    bool
	focusTasks   bool
	tasks        []model.Task
	taskCursor   int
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
	statusMsg      string
	errMsg         string
	tempSeq        int
	watchPaths     []string
	watchToken     string
	hostEditActive bool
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

	openURL := opts.OpenURL
	if openURL == nil {
		openURL = openURLDefault
	}

	initialView := parseViewMode(opts.InitialView)
	anchor := now().In(time.Local)
	if !opts.InitialDate.IsZero() {
		anchor = opts.InitialDate.In(time.Local)
	}

	a := &App{
		ctx:         ctx,
		cache:       cache,
		syncer:      syncer,
		writer:      writer,
		taskSrc:     opts.Tasks,
		editor:      opts.Editor,
		openURL:     openURL,
		now:         now,
		themeID:     th.ID,
		saveTheme:   opts.SaveTheme,
		styles:      newStyles(th.palette),
		width:       100,
		height:      30,
		view:        initialView,
		anchor:      anchor,
		showTasks:   opts.Tasks != nil && opts.ShowTasks,
		filterInput: fi,
		watchPaths:  append([]string(nil), opts.WatchPaths...),
		watchToken:  fileWatchFingerprint(opts.WatchPaths),
	}
	a.reloadFromCache()
	a.jumpCursorToNext()
	if a.showTasks {
		a.reloadTasksSync()
	}
	return a
}

func parseViewMode(raw string) viewMode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "week", "w", "2":
		return viewWeek
	case "month", "m", "3":
		return viewMonth
	default:
		return viewAgenda
	}
}

func (a *App) Init() tea.Cmd {
	var cmds []tea.Cmd
	if a.syncer != nil {
		a.syncing = true
		cmds = append(cmds, a.syncCmd())
	}
	if len(a.watchPaths) > 0 {
		cmds = append(cmds, watchTickCmd())
	}
	if len(cmds) == 0 {
		return nil
	}
	if len(cmds) == 1 {
		return cmds[0]
	}
	return tea.Batch(cmds...)
}

func watchTickCmd() tea.Cmd {
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg {
		return watchTickMsg{}
	})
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
	case tasksLoadedMsg:
		return a.handleTasksLoaded(m)
	case taskOpDoneMsg:
		return a.handleTaskOpDone(m)
	case editorDoneMsg:
		return a.handleEditorDone(m)
	case todoEditorDoneMsg:
		return a.handleTodoEditorDone(m)
	case watchTickMsg:
		return a.handleWatchTick()
	case openURLDoneMsg:
		if m.err != nil {
			a.errMsg = m.err.Error()
		}
		return a, nil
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
		dock := renderDockedModal(a.modal, a.now(), a.anchor, a.styles, a.width)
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
		return renderMonthView(
			a.visible, a.cursor, a.anchor, a.now(), a.monthDrill, a.styles, a.width, height,
		)
	default:
		rail := taskRailState{
			tasks:   a.tasks,
			cursor:  a.taskCursor,
			show:    a.showTasks,
			focused: a.focusTasks,
		}
		return renderAgendaView(
			a.visible, a.cursor, a.anchor, a.now(), rail, a.styles, a.width, height,
		)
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
	key := msg.String()
	if a.pendingKey == "g" {
		a.pendingKey = ""
		return a.handleGPrefixKey(key)
	}
	if key == "g" {
		a.pendingKey = "g"
		return a, nil
	}
	if a.view == viewAgenda && a.showTasks && a.focusTasks {
		return a.handleTasksKey(key)
	}
	switch key {
	case "q":
		return a, tea.Quit
	case "1":
		a.view = viewAgenda
		a.monthDrill = false
		a.rebuildVisible()
	case "2":
		a.view = viewWeek
		a.monthDrill = false
		a.focusTasks = false
		a.rebuildVisible()
	case "3":
		a.view = viewMonth
		a.monthDrill = false
		a.focusTasks = false
		a.rebuildVisible()
	case "j", "down":
		a.moveVertical(1)
	case "k", "up":
		a.moveVertical(-1)
	case "h", "left":
		a.moveHorizontal(-1)
	case "l", "right":
		a.moveHorizontal(1)
	case "[", "H":
		a.shiftPeriod(-1)
	case "]", "L":
		a.shiftPeriod(1)
	case "enter":
		if a.view == viewMonth && !a.monthDrill {
			a.monthDrill = true
			a.snapCursorToAnchor()
		}
	case "G":
		a.jumpCursorEdge(false)
	case "t":
		a.anchor = a.now().In(time.Local)
		a.reloadFromCache()
		a.jumpCursorToNext()
	case "/":
		a.filterActive = true
		return a, a.filterInput.Focus()
	case ":":
		a.modal = openCommandModal(a.width)
	case "esc":
		if a.monthDrill {
			a.monthDrill = false
			return a, nil
		}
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
	case "E":
		return a.openSelectedInEditor()
	case "s":
		return a.toggleTasksRail()
	case "tab":
		return a.toggleTasksFocus()
	case "a", "n", "e", "N", "d":
		return a.openWriteModal(key)
	}
	return a, nil
}

func (a *App) handleGPrefixKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "g":
		if a.view == viewAgenda && a.showTasks && a.focusTasks {
			a.taskCursor = 0
			return a, nil
		}
		a.jumpCursorEdge(true)
	case "x":
		return a.openSelectedLink()
	}
	return a, nil
}

func (a *App) handleTasksKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "q":
		return a, tea.Quit
	case "1":
		a.focusTasks = false
	case "2":
		a.view = viewWeek
		a.focusTasks = false
		a.rebuildVisible()
	case "3":
		a.view = viewMonth
		a.focusTasks = false
		a.rebuildVisible()
	case "j", "down":
		if a.taskCursor+1 < len(a.tasks) {
			a.taskCursor++
		}
	case "k", "up":
		if a.taskCursor > 0 {
			a.taskCursor--
		}
	case "G":
		if len(a.tasks) > 0 {
			a.taskCursor = len(a.tasks) - 1
		}
	case "x":
		return a.completeSelectedTask()
	case "b":
		return a.timeBlockSelectedTask()
	case "E":
		return a.openTasksFileInEditor()
	case "a":
		a.modal = openCommandModalWithText("todo ", a.width)
	case ":":
		a.modal = openCommandModal(a.width)
	case "s":
		return a.toggleTasksRail()
	case "tab", "esc":
		a.focusTasks = false
	case "r":
		return a.triggerSync()
	case "?":
		a.modal = modalState{kind: modalHelp}
	}
	return a, nil
}

func (a *App) moveVertical(delta int) {
	if a.view == viewMonth && !a.monthDrill {
		a.moveAnchorDays(delta * 7)
		return
	}
	if a.view == viewWeek || (a.view == viewMonth && a.monthDrill) {
		a.moveCursorWithinDay(delta)
		return
	}
	next := a.cursor + delta
	if next >= 0 && next < len(a.visible) {
		a.cursor = next
	}
}

func (a *App) moveHorizontal(delta int) {
	if a.view == viewMonth && a.monthDrill {
		a.moveAnchorDays(delta)
		return
	}
	a.moveAnchorDays(delta)
}

func (a *App) moveAnchorDays(days int) {
	a.anchor = a.anchor.AddDate(0, 0, days)
	a.reloadFromCache()
	a.snapCursorToAnchor()
}

func (a *App) shiftPeriod(dir int) {
	switch a.view {
	case viewWeek:
		a.anchor = a.anchor.AddDate(0, 0, dir*7)
	case viewMonth:
		a.anchor = a.anchor.AddDate(0, dir, 0)
	default:
		a.anchor = a.anchor.AddDate(0, 0, dir)
	}
	a.reloadFromCache()
	a.snapCursorToAnchor()
}

func (a *App) dayEventIndices(day time.Time) []int {
	loc := time.Local
	d := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
	dEnd := d.AddDate(0, 0, 1)
	var idxs []int
	for i, ev := range a.visible {
		if eventOverlapsDay(ev, d, dEnd) {
			idxs = append(idxs, i)
		}
	}
	return idxs
}

func (a *App) moveCursorWithinDay(delta int) {
	idxs := a.dayEventIndices(a.anchor)
	if len(idxs) == 0 {
		a.cursor = -1
		return
	}
	pos := -1
	for i, idx := range idxs {
		if idx == a.cursor {
			pos = i
			break
		}
	}
	if pos < 0 {
		a.cursor = idxs[0]
		return
	}
	next := pos + delta
	if next >= 0 && next < len(idxs) {
		a.cursor = idxs[next]
	}
}

func (a *App) jumpCursorEdge(first bool) {
	if a.view == viewWeek || (a.view == viewMonth && a.monthDrill) {
		idxs := a.dayEventIndices(a.anchor)
		if len(idxs) == 0 {
			a.cursor = -1
			return
		}
		if first {
			a.cursor = idxs[0]
		} else {
			a.cursor = idxs[len(idxs)-1]
		}
		return
	}
	if len(a.visible) == 0 {
		a.cursor = 0
		return
	}
	if first {
		a.cursor = 0
	} else {
		a.cursor = len(a.visible) - 1
	}
}

func (a *App) snapCursorToAnchor() {
	if a.view == viewAgenda {
		if len(a.visible) == 0 {
			a.cursor = 0
		} else if a.cursor < 0 || a.cursor >= len(a.visible) {
			a.cursor = 0
		}
		return
	}
	idxs := a.dayEventIndices(a.anchor)
	if len(idxs) == 0 {
		a.cursor = -1
		return
	}
	for _, idx := range idxs {
		if idx == a.cursor {
			return
		}
	}
	a.cursor = idxs[0]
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
		res, err := nlp.ParseWithDefaultDate(text, a.now(), a.anchor, time.Local)
		if err != nil {
			a.modal.errMsg = err.Error()
			return a, nil
		}
		ev := res.Event
		ev.CalendarID = a.primaryCalendarID()
		return a.createEvent(ev)
	case modalCommand:
		return a.submitCommand()
	case modalEdit:
		return a.submitEdit()
	case modalNotes:
		return a.submitNotes()
	}
	return a, nil
}

func (a *App) submitCommand() (tea.Model, tea.Cmd) {
	raw := strings.TrimSpace(a.modal.input.Value())
	if raw == "" {
		a.modal = modalState{}
		return a, nil
	}
	cmd, arg := splitCommandInput(raw)
	switch cmd {
	case "q", "quit":
		a.modal = modalState{}
		return a, tea.Quit
	case "sync", "w":
		a.modal = modalState{}
		return a.triggerSync()
	case "today", "t":
		a.modal = modalState{}
		a.anchor = a.now().In(time.Local)
		a.reloadFromCache()
		a.jumpCursorToNext()
		return a, nil
	case "day", "1":
		a.modal = modalState{}
		a.view = viewAgenda
		a.monthDrill = false
		a.rebuildVisible()
		return a, nil
	case "week", "2":
		a.modal = modalState{}
		a.view = viewWeek
		a.monthDrill = false
		a.rebuildVisible()
		a.snapCursorToAnchor()
		return a, nil
	case "month", "3":
		a.modal = modalState{}
		a.view = viewMonth
		a.monthDrill = false
		a.rebuildVisible()
		a.snapCursorToAnchor()
		return a, nil
	case "help", "h":
		a.modal = modalState{kind: modalHelp}
		return a, nil
	case "tasks":
		a.modal = modalState{}
		return a.toggleTasksRail()
	case "todo":
		return a.execTodoCommand(arg)
	case "edit":
		a.modal = modalState{}
		return a.openSelectedInEditor()
	case "edit-tasks", "tasks-edit":
		a.modal = modalState{}
		return a.openTasksFileInEditor()
	case "open":
		a.modal = modalState{}
		return a.openSelectedLink()
	case "theme":
		return a.execThemeCommand(arg)
	case "add", "a":
		return a.execNLPAdd(arg)
	default:
		return a.execNLPAdd(raw)
	}
}

func (a *App) execThemeCommand(arg string) (tea.Model, tea.Cmd) {
	if arg == "" {
		a.modal = openThemeModal(a.themeID)
		return a, nil
	}
	th, ok := ThemeByID(arg)
	if !ok {
		a.modal.errMsg = "unknown theme: " + arg
		return a, nil
	}
	a.applyTheme(th.ID)
	a.modal = modalState{}
	if a.saveTheme != nil {
		if err := a.saveTheme(th.ID); err != nil {
			a.errMsg = err.Error()
			return a, nil
		}
	}
	a.statusMsg = "theme: " + th.Name
	return a, nil
}

func (a *App) execNLPAdd(text string) (tea.Model, tea.Cmd) {
	res, err := nlp.ParseWithDefaultDate(text, a.now(), a.anchor, time.Local)
	if err != nil {
		a.modal.errMsg = err.Error()
		return a, nil
	}
	ev := res.Event
	ev.CalendarID = a.primaryCalendarID()
	return a.createEvent(ev)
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
	if a.showTasks && a.taskSrc != nil {
		a.reloadTasksSync()
	}
	if a.syncer == nil {
		a.reloadFromCache()
		a.statusMsg = "local mode (connect Google with 'gocal auth')"
		return a, nil
	}
	a.syncing = true
	a.errMsg = ""
	return a, a.syncCmd()
}

func (a *App) toggleTasksRail() (tea.Model, tea.Cmd) {
	if a.taskSrc == nil {
		a.statusMsg = "no todo.txt configured"
		return a, nil
	}
	a.view = viewAgenda
	a.showTasks = !a.showTasks
	if !a.showTasks {
		a.focusTasks = false
		return a, nil
	}
	a.reloadTasksSync()
	return a, nil
}

func (a *App) toggleTasksFocus() (tea.Model, tea.Cmd) {
	if a.view != viewAgenda || a.taskSrc == nil {
		return a, nil
	}
	if !a.showTasks {
		a.showTasks = true
		a.reloadTasksSync()
		a.focusTasks = true
		return a, nil
	}
	a.focusTasks = !a.focusTasks
	return a, nil
}

func (a *App) reloadTasksSync() {
	if a.taskSrc == nil {
		return
	}
	list, err := a.taskSrc.List(a.ctx)
	if err != nil {
		a.tasks = nil
		a.taskCursor = 0
		return
	}
	a.tasks = filterOpenTasks(list)
	if a.taskCursor >= len(a.tasks) {
		a.taskCursor = maxInt(len(a.tasks)-1, 0)
	}
}

func (a *App) execTodoCommand(arg string) (tea.Model, tea.Cmd) {
	if a.taskSrc == nil {
		a.modal.errMsg = "no todo.txt configured"
		return a, nil
	}
	text := strings.TrimSpace(arg)
	if text == "" {
		a.modal.errMsg = "task text is required"
		return a, nil
	}
	if _, err := a.taskSrc.Add(a.ctx, text); err != nil {
		a.modal.errMsg = err.Error()
		return a, nil
	}
	a.modal = modalState{}
	a.showTasks = true
	a.reloadTasksSync()
	a.statusMsg = "task added"
	return a, nil
}

func (a *App) completeSelectedTask() (tea.Model, tea.Cmd) {
	if a.taskSrc == nil || a.taskCursor < 0 || a.taskCursor >= len(a.tasks) {
		return a, nil
	}
	target := a.tasks[a.taskCursor]
	if err := a.taskSrc.Done(a.ctx, target.Line); err != nil {
		a.errMsg = err.Error()
		return a, nil
	}
	a.reloadTasksSync()
	a.statusMsg = "done: " + truncateRunes(target.Text, 32)
	return a, nil
}

func (a *App) timeBlockSelectedTask() (tea.Model, tea.Cmd) {
	if a.taskCursor < 0 || a.taskCursor >= len(a.tasks) {
		return a, nil
	}
	seed := formatTimeBlockSeed(a.tasks[a.taskCursor], a.anchor)
	a.focusTasks = false
	a.modal = openAddModalWithText(seed, a.width)
	return a, nil
}

func (a *App) openSelectedInEditor() (tea.Model, tea.Cmd) {
	if a.hostEditActive {
		a.statusMsg = "editor already open in host nvim"
		return a, nil
	}
	ev, ok := a.selectedEvent()
	if !ok {
		return a, nil
	}
	cmd, viaHost, err := openEventInEditorCmd(a.ctx, ev, a.editor)
	if err != nil {
		a.errMsg = err.Error()
		return a, nil
	}
	if viaHost {
		a.hostEditActive = true
		a.statusMsg = "editing in host nvim..."
	}
	return a, cmd
}

func (a *App) openTasksFileInEditor() (tea.Model, tea.Cmd) {
	if a.hostEditActive {
		a.statusMsg = "editor already open in host nvim"
		return a, nil
	}
	if a.taskSrc == nil || strings.TrimSpace(a.taskSrc.Path()) == "" {
		a.statusMsg = "no todo.txt configured"
		return a, nil
	}
	line := 0
	if a.taskCursor >= 0 && a.taskCursor < len(a.tasks) {
		line = a.tasks[a.taskCursor].Line
	}
	cmd, viaHost, err := openFileAtLineCmd(a.ctx, a.taskSrc.Path(), line, a.editor)
	if err != nil {
		a.errMsg = err.Error()
		return a, nil
	}
	if viaHost {
		a.hostEditActive = true
		a.statusMsg = "editing todo.txt in host nvim..."
	}
	return a, cmd
}

func (a *App) handleEditorDone(m editorDoneMsg) (tea.Model, tea.Cmd) {
	a.hostEditActive = false
	if m.cleanupDir != "" {
		defer func() { _ = os.RemoveAll(m.cleanupDir) }()
	} else if m.path != "" {
		defer func() { _ = os.Remove(m.path) }()
	}
	if m.err != nil {
		a.errMsg = m.err.Error()
		return a, nil
	}
	raw, err := os.ReadFile(m.path)
	if err != nil {
		a.errMsg = err.Error()
		return a, nil
	}
	updated, err := eventdoc.Decode(m.prev, string(raw), time.Local)
	if err != nil {
		a.errMsg = err.Error()
		return a, nil
	}
	if eventdoc.EqualEditable(m.prev, updated) {
		a.statusMsg = "event unchanged"
		return a, nil
	}
	return a.applyEventUpdate(m.prev, updated)
}

func (a *App) handleTodoEditorDone(m todoEditorDoneMsg) (tea.Model, tea.Cmd) {
	a.hostEditActive = false
	if m.err != nil {
		a.errMsg = m.err.Error()
		return a, nil
	}
	a.reloadTasksSync()
	a.watchToken = fileWatchFingerprint(a.watchPaths)
	a.statusMsg = "tasks reloaded"
	return a, nil
}

func (a *App) handleWatchTick() (tea.Model, tea.Cmd) {
	if len(a.watchPaths) == 0 {
		return a, nil
	}
	next := fileWatchFingerprint(a.watchPaths)
	if next != a.watchToken && !a.modal.active() {
		a.watchToken = next
		a.reloadFromCache()
		if a.showTasks {
			a.reloadTasksSync()
		}
	}
	return a, watchTickCmd()
}

func (a *App) openSelectedLink() (tea.Model, tea.Cmd) {
	ev, ok := a.selectedEvent()
	if !ok {
		return a, nil
	}
	link, err := eventOpenURL(ev)
	if err != nil {
		a.statusMsg = "no link on selected event"
		return a, nil
	}
	opener := a.openURL
	a.statusMsg = "opening link..."
	return a, func() tea.Msg {
		return openURLDoneMsg{err: opener(link)}
	}
}

func (a *App) handleTasksLoaded(m tasksLoadedMsg) (tea.Model, tea.Cmd) {
	if m.err != nil {
		a.errMsg = m.err.Error()
		return a, nil
	}
	a.tasks = filterOpenTasks(m.tasks)
	if a.taskCursor >= len(a.tasks) {
		a.taskCursor = maxInt(len(a.tasks)-1, 0)
	}
	return a, nil
}

func (a *App) handleTaskOpDone(m taskOpDoneMsg) (tea.Model, tea.Cmd) {
	if m.err != nil {
		a.errMsg = m.err.Error()
		return a, nil
	}
	a.statusMsg = m.status
	a.reloadTasksSync()
	return a, nil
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
	a.watchToken = fileWatchFingerprint(a.watchPaths)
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
			dayEnd := dayStart.AddDate(0, 0, 1)
			if !eventOverlapsDay(ev, dayStart, dayEnd) {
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
	if a.view != viewAgenda {
		a.snapCursorToAnchor()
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
	agendaTab := a.styles.headerMuted.Render("1 DAY")
	weekTab := a.styles.headerMuted.Render("2 WEEK")
	monthTab := a.styles.headerMuted.Render("3 MONTH")
	switch a.view {
	case viewAgenda:
		agendaTab = a.styles.headerActive.Render("1 DAY")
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
		dateLabel = a.anchor.In(time.Local).Format("Mon 02 Jan 2006")
	}

	left := agendaTab + " " + weekTab + " " + monthTab + " " + a.styles.header.Render(dateLabel)
	if a.filterActive {
		left = left + " " + a.filterInput.View(a.styles)
	} else if a.filterQuery != "" {
		left = left + " " + a.styles.statusSync.Render("FILTER: "+a.filterQuery)
	}
	return a.styles.header.Width(a.width).MaxWidth(a.width).Render(left)
}

func (a *App) modeLabel() string {
	switch a.modal.kind {
	case modalAdd, modalEdit, modalNotes:
		return "INSERT"
	case modalCommand:
		return "COMMAND"
	case modalTheme:
		return "THEME"
	case modalHelp:
		return "HELP"
	case modalDelete:
		return "CONFIRM"
	}
	if a.filterActive {
		return "SEARCH"
	}
	if a.view == viewMonth && a.monthDrill {
		return "DAY"
	}
	if a.view == viewAgenda && a.showTasks && a.focusTasks {
		return "TASKS"
	}
	return "NORMAL"
}

func (a *App) renderStatusBar() string {
	badge := a.styles.modeBadge.Render(a.modeLabel())
	hints := "hjkl move  gg/G/gx  E edit  s/Tab tasks  : cmd  a/e/N/d edit  ? help"
	if a.view == viewAgenda && a.showTasks && a.focusTasks {
		hints = "j/k move  x done  b block  E nvim  a add  Tab events  s hide  ? help"
	} else if a.view == viewMonth && !a.monthDrill {
		hints = "hjkl day  Enter events  [/] month  1/2/3 view  : cmd  a add  ? help"
	} else if a.view == viewMonth && a.monthDrill {
		hints = "j/k event  a/e/N/d edit  Esc back to month  : cmd  ? help"
	}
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
		pBadge := a.styles.statusSync.Render(fmt.Sprintf("%d pending", a.pendingCount))
		right = pBadge + "  " + right
	}

	badgeW := lipgloss.Width(badge) + 2
	avail := maxInt(a.width-badgeW-lipgloss.Width(right)-4, 0)
	left := badge + "  " + truncateRunes(hints, avail)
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
