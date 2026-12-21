package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/sub0xdai/gocal-tui/internal/eventdoc"
	"github.com/sub0xdai/gocal-tui/internal/model"
	"github.com/sub0xdai/gocal-tui/internal/sync"
)

type fakeCache struct {
	calendars []model.Calendar
	events    map[string]model.Event
	ops       []model.PendingOp
	nextOpID  int64
}

func newFakeCache(cals []model.Calendar, evs []model.Event) *fakeCache {
	m := make(map[string]model.Event, len(evs))
	for _, ev := range evs {
		m[ev.CalendarID+"/"+ev.ID] = ev
	}
	return &fakeCache{calendars: cals, events: m}
}

func (f *fakeCache) Calendars(ctx context.Context) ([]model.Calendar, error) {
	return append([]model.Calendar(nil), f.calendars...), nil
}

func (f *fakeCache) UpsertCalendars(ctx context.Context, calendars []model.Calendar) error {
	for _, c := range calendars {
		found := false
		for i := range f.calendars {
			if f.calendars[i].ID == c.ID {
				f.calendars[i] = c
				found = true
				break
			}
		}
		if !found {
			f.calendars = append(f.calendars, c)
		}
	}
	return nil
}

func (f *fakeCache) Events(ctx context.Context, from, to time.Time) ([]model.Event, error) {
	out := make([]model.Event, 0, len(f.events))
	for _, ev := range f.events {
		if ev.Kind == model.Unscheduled {
			continue
		}
		if ev.End.Before(from) || ev.Start.After(to) {
			continue
		}
		out = append(out, ev)
	}
	return out, nil
}

func (f *fakeCache) UnscheduledEvents(
	ctx context.Context,
	includeDone bool,
) ([]model.Event, error) {
	out := make([]model.Event, 0, len(f.events))
	for _, ev := range f.events {
		if ev.Kind != model.Unscheduled {
			continue
		}
		if !includeDone && ev.Done {
			continue
		}
		out = append(out, ev)
	}
	return out, nil
}

func (f *fakeCache) UpsertEvents(ctx context.Context, events []model.Event) error {
	for _, ev := range events {
		f.events[ev.CalendarID+"/"+ev.ID] = ev
	}
	return nil
}

func (f *fakeCache) SetEventDone(ctx context.Context, calendarID, eventID string, done bool) error {
	key := calendarID + "/" + eventID
	ev, ok := f.events[key]
	if !ok {
		return errors.New("not found")
	}
	ev.Done = done
	f.events[key] = ev
	return nil
}

func (f *fakeCache) DeleteEvent(ctx context.Context, calendarID, eventID string) error {
	for k, ev := range f.events {
		if ev.CalendarID == calendarID && (ev.ID == eventID || ev.RecurringID == eventID) {
			delete(f.events, k)
		}
	}
	return nil
}

func (f *fakeCache) EnqueueOp(ctx context.Context, op model.PendingOp) (int64, error) {
	f.nextOpID++
	op.ID = f.nextOpID
	f.ops = append(f.ops, op)
	return op.ID, nil
}

func (f *fakeCache) PendingOpCount(ctx context.Context) (int, error) {
	return len(f.ops), nil
}

type fakeSyncer struct {
	calls int
	fn    func(ctx context.Context) (sync.Result, error)
}

func (f *fakeSyncer) Sync(ctx context.Context) (sync.Result, error) {
	f.calls++
	if f.fn != nil {
		return f.fn(ctx)
	}
	return sync.Result{FinishedAt: time.Now()}, nil
}

func (f *fakeSyncer) Full(ctx context.Context) (sync.Result, error) {
	return f.Sync(ctx)
}

type fakeWriter struct {
	insertFn func(ctx context.Context, ev model.Event) (model.Event, error)
	patchFn  func(ctx context.Context, ev model.Event) (model.Event, error)
	deleteFn func(ctx context.Context, calID, evID string) error
}

func (f *fakeWriter) Insert(ctx context.Context, ev model.Event) (model.Event, error) {
	return f.insertFn(ctx, ev)
}

func (f *fakeWriter) Patch(ctx context.Context, ev model.Event) (model.Event, error) {
	return f.patchFn(ctx, ev)
}

func (f *fakeWriter) Delete(ctx context.Context, calID, evID string) error {
	return f.deleteFn(ctx, calID, evID)
}

func keyPress(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}
	r := []rune(s)
	return tea.KeyPressMsg{Code: r[0], Text: s}
}

func typeString(a *App, s string) {
	for _, r := range s {
		a.Update(keyPress(string(r)))
	}
}

func sampleEvents(base time.Time) ([]model.Calendar, []model.Event) {
	cals := []model.Calendar{{ID: "primary", Summary: "Main", Primary: true, Selected: true}}
	d0 := time.Date(base.Year(), base.Month(), base.Day(), 9, 0, 0, 0, time.Local)
	d1 := d0.Add(2 * time.Hour)
	d2 := d0.AddDate(0, 0, 2)
	evs := []model.Event{
		{
			CalendarID:  "primary",
			ID:          "ev-1",
			Summary:     "Standup",
			Location:    "Room A",
			MeetingLink: "https://meet.example/standup",
			Organizer:   "lead@example.com",
			Description: "Daily check-in",
			Kind:        model.Timed,
			Start:       d0,
			End:         d0.Add(30 * time.Minute),
			Status:      model.Confirmed,
		},
		{
			CalendarID: "primary",
			ID:         "ev-2",
			Summary:    "Design Review",
			Location:   "HQ",
			Kind:       model.Timed,
			Start:      d1,
			End:        d1.Add(time.Hour),
			Status:     model.Confirmed,
		},
		{
			CalendarID: "primary",
			ID:         "ev-3",
			Summary:    "Company Offsite",
			Kind:       model.AllDay,
			Start:      time.Date(d2.Year(), d2.Month(), d2.Day(), 0, 0, 0, 0, time.Local),
			End:        time.Date(d2.Year(), d2.Month(), d2.Day()+1, 0, 0, 0, 0, time.Local),
			Status:     model.Confirmed,
		},
	}
	return cals, evs
}

func TestInstantLoadAndInitSync(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cals, evs := sampleEvents(now)
	cache := newFakeCache(cals, evs[:1])

	syncer := &fakeSyncer{
		fn: func(ctx context.Context) (sync.Result, error) {
			_ = cache.UpsertEvents(ctx, evs[1:])
			return sync.Result{Events: 2, FinishedAt: now.Add(time.Second)}, nil
		},
	}

	app := newApp(context.Background(), cache, syncer, nil, func() time.Time { return now }, Options{})
	if len(app.visible) != 1 || app.visible[0].Summary != "Standup" {
		t.Fatalf("expected instant load of 1 cached event, got %d", len(app.visible))
	}

	cmd := app.Init()
	if cmd == nil {
		t.Fatal("expected Init to return sync command")
	}
	msg := cmd()
	app.Update(msg)

	if syncer.calls != 1 {
		t.Fatalf("expected 1 sync call, got %d", syncer.calls)
	}
	if len(app.visible) != 2 {
		t.Fatalf("expected 2 events on today after sync refresh, got %d", len(app.visible))
	}
	view := app.View().Content
	if !strings.Contains(view, "Design Review") || !strings.Contains(view, "1 DAY") {
		t.Fatal("expected rendered day view to contain synced event and 1 DAY tab")
	}
	app.Update(keyPress("l"))
	if !strings.Contains(app.View().Content, "No events on this day") {
		t.Fatal("expected empty-day message on day with no events")
	}
	app.Update(keyPress("l"))
	if len(app.visible) != 1 || app.visible[0].Summary != "Company Offsite" {
		t.Fatalf("expected Company Offsite on +2d, got %+v", app.visible)
	}
}

func TestNavigationViewSwitchAndResize(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cals, evs := sampleEvents(now)
	cache := newFakeCache(cals, evs)
	app := newApp(context.Background(), cache, nil, nil, func() time.Time { return now }, Options{})

	app.Update(keyPress("j"))
	if app.cursor != 1 {
		t.Fatalf("expected cursor 1 after j, got %d", app.cursor)
	}
	app.Update(keyPress("k"))
	if app.cursor != 0 {
		t.Fatalf("expected cursor 0 after k, got %d", app.cursor)
	}

	app.Update(keyPress("2"))
	if app.view != viewWeek {
		t.Fatal("expected week view after pressing 2")
	}
	weekOut := app.View().Content
	if !strings.Contains(weekOut, "Mon") || !strings.Contains(weekOut, "Sun") {
		t.Fatal("expected week view columns Mon..Sun")
	}

	prevAnchor := app.anchor
	app.Update(keyPress("l"))
	if !app.anchor.Equal(prevAnchor.AddDate(0, 0, 1)) {
		t.Fatalf("expected +1 day column in week view on l, got %v", app.anchor)
	}
	app.Update(keyPress("h"))
	if !app.anchor.Equal(prevAnchor) {
		t.Fatalf("expected anchor restored after h, got %v", app.anchor)
	}
	app.Update(keyPress("]"))
	if !app.anchor.Equal(prevAnchor.AddDate(0, 0, 7)) {
		t.Fatalf("expected +7 days in week view on ], got %v", app.anchor)
	}
	app.Update(keyPress("["))
	if !app.anchor.Equal(prevAnchor) {
		t.Fatalf("expected anchor restored after [, got %v", app.anchor)
	}

	app.Update(keyPress("1"))
	if app.view != viewAgenda {
		t.Fatal("expected agenda view after pressing 1")
	}
	app.Update(keyPress("l"))
	if !app.anchor.Equal(prevAnchor.AddDate(0, 0, 1)) {
		t.Fatalf("expected +1 day in agenda view, got %v", app.anchor)
	}
	app.Update(keyPress("t"))
	if app.anchor.Format("2006-01-02") != now.Format("2006-01-02") {
		t.Fatalf("expected anchor reset to today, got %v", app.anchor)
	}

	for _, sz := range [][2]int{{120, 35}, {70, 24}, {40, 18}} {
		app.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		if app.View().Content == "" {
			t.Fatalf("empty view at size %dx%d", sz[0], sz[1])
		}
	}
}

func TestFilterAndClear(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cals, evs := sampleEvents(now)
	cache := newFakeCache(cals, evs)
	app := newApp(context.Background(), cache, nil, nil, func() time.Time { return now }, Options{})

	app.Update(keyPress("/"))
	typeString(app, "design")
	if len(app.visible) != 1 || app.visible[0].ID != "ev-2" {
		t.Fatalf("expected 1 filtered event ev-2, got %d", len(app.visible))
	}

	app.Update(keyPress("enter"))
	if app.filterActive || app.filterQuery != "design" {
		t.Fatal("expected filter kept after enter")
	}

	app.Update(keyPress("esc"))
	if app.filterQuery != "" || len(app.visible) != 2 {
		t.Fatalf("expected filter cleared on esc, got query=%q len=%d", app.filterQuery, len(app.visible))
	}
}

func TestManualRefreshAndErrorSurfacing(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cals, evs := sampleEvents(now)
	cache := newFakeCache(cals, evs)
	syncErr := errors.New("network timeout")
	syncer := &fakeSyncer{
		fn: func(ctx context.Context) (sync.Result, error) {
			return sync.Result{}, syncErr
		},
	}

	app := newApp(context.Background(), cache, syncer, nil, func() time.Time { return now }, Options{})
	_, cmd := app.Update(keyPress("r"))
	if cmd == nil {
		t.Fatal("expected sync cmd on r")
	}
	app.Update(cmd())

	if !strings.Contains(app.View().Content, "network timeout") {
		t.Fatal("expected sync error in status bar")
	}

	app.Update(keyPress("2"))
	if app.errMsg != "" {
		t.Fatalf("expected error cleared on next keypress, got %q", app.errMsg)
	}

	app.Update(keyPress("a"))
	if app.modal.kind != modalAdd {
		t.Fatalf("expected 'a' to open add modal in local mode, got %v", app.modal.kind)
	}
}

func TestQuickAddModal(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cals, evs := sampleEvents(now)
	cache := newFakeCache(cals, evs)
	var inserted model.Event
	writer := &fakeWriter{
		insertFn: func(ctx context.Context, ev model.Event) (model.Event, error) {
			inserted = ev
			ev.ID = "srv-qa-1"
			return ev, nil
		},
	}

	app := newApp(
		context.Background(), cache, nil, writer, func() time.Time { return now }, Options{},
	)
	app.Update(keyPress("a"))
	if app.modal.kind != modalAdd {
		t.Fatal("expected add modal")
	}
	emptyView := app.View().Content
	if !strings.Contains(emptyView, "ADD ITEM") ||
		!strings.Contains(emptyView, "format:") ||
		!strings.Contains(emptyView, "Standup") {
		t.Fatalf("expected docked ADD ITEM with format hint and visible agenda:\n%s", emptyView)
	}

	typeString(app, "Coffee with Sam tomorrow 10am for 45m @Blue Bottle // bring laptop")
	preview := app.View().Content
	for _, want := range []string{"→", "Coffee with Sam", "10:00-10:45", "@Blue Bottle"} {
		if !strings.Contains(preview, want) {
			t.Fatalf("expected %q in docked preview:\n%s", want, preview)
		}
	}

	_, cmd := app.Update(keyPress("enter"))
	if cmd == nil {
		t.Fatal("expected insert command from add modal")
	}
	app.Update(cmd())

	if inserted.Summary != "Coffee with Sam" ||
		inserted.Location != "Blue Bottle" ||
		inserted.Description != "bring laptop" {
		t.Fatalf("unexpected inserted event: %+v", inserted)
	}
	if _, ok := cache.events["primary/srv-qa-1"]; !ok {
		t.Fatal("expected added event in cache")
	}
	app.Update(keyPress("l"))
	if len(app.visible) != 1 || app.visible[0].ID != "srv-qa-1" {
		t.Fatalf("expected quick-added event visible on tomorrow, got %+v", app.visible)
	}
}

func TestQuickAddOfflineLocalNLP(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cache := newFakeCache(nil, nil)
	app := newApp(
		context.Background(), cache, nil, nil, func() time.Time { return now }, Options{},
	)

	app.Update(keyPress("a"))
	app.Update(keyPress("enter"))
	if app.modal.kind != modalAdd || app.modal.errMsg == "" {
		t.Fatal("expected empty add to stay open with error")
	}

	typeString(app, "Dentist tomorrow 2pm @Clinic")
	app.Update(keyPress("enter"))
	if app.modal.active() {
		t.Fatalf("expected modal closed, err=%q", app.modal.errMsg)
	}
	if len(cache.events) != 1 || len(cache.ops) != 1 || cache.ops[0].Kind != model.OpCreate {
		t.Fatalf(
			"expected 1 local event and 1 pending op, got %d / %d",
			len(cache.events), len(cache.ops),
		)
	}
	ev := cache.ops[0].Event
	if ev.Summary != "Dentist" || ev.Location != "Clinic" || ev.Kind != model.Timed {
		t.Fatalf("unexpected parsed offline event: %+v", ev)
	}
}

func TestThemePickerLivePreviewPersistAndCancel(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cache := newFakeCache(nil, nil)
	var saved string
	opts := Options{
		Theme: "brutalist",
		SaveTheme: func(id string) error {
			saved = id
			return nil
		},
	}
	app := newApp(context.Background(), cache, nil, nil, func() time.Time { return now }, opts)

	app.Update(keyPress("T"))
	if app.modal.kind != modalTheme {
		t.Fatal("expected theme modal on T")
	}
	if !strings.Contains(app.View().Content, "SELECT THEME") {
		t.Fatal("expected theme modal title in view")
	}

	app.Update(keyPress("j"))
	if app.themeID != "nord" {
		t.Fatalf("expected live preview nord, got %q", app.themeID)
	}
	app.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if app.themeID != "catppuccin" {
		t.Fatalf("expected wheel down preview catppuccin, got %q", app.themeID)
	}
	app.Update(keyPress("esc"))
	if app.themeID != "brutalist" || saved != "" {
		t.Fatalf("expected revert to brutalist on esc, got theme=%q saved=%q", app.themeID, saved)
	}

	app.Update(keyPress("T"))
	app.Update(keyPress("j"))
	app.Update(keyPress("enter"))
	if app.themeID != "nord" || saved != "nord" {
		t.Fatalf("expected saved nord, got theme=%q saved=%q", app.themeID, saved)
	}
	if !strings.Contains(app.statusMsg, "Nord") {
		t.Fatalf("expected theme status message, got %q", app.statusMsg)
	}

	if th, ok := ThemeByID("monochrome"); !ok || th.ID != "brutalist" {
		t.Fatalf("expected monochrome alias to resolve brutalist, got %+v ok=%v", th, ok)
	}
	if th, ok := ThemeByID("koda"); !ok || th.ID != "koda" {
		t.Fatalf("expected koda theme, got %+v ok=%v", th, ok)
	}
	if th, ok := ThemeByID("terminal"); !ok || th.ID != "terminal" {
		t.Fatalf("expected terminal theme, got %+v ok=%v", th, ok)
	}
	app.Update(keyPress("a"))
	for _, th := range Themes() {
		app.applyTheme(th.ID)
		out := app.View().Content
		if out == "" {
			t.Fatalf("empty view for theme %q", th.ID)
		}
		if th.palette.rounded && !strings.Contains(out, "╭") {
			t.Fatalf("expected rounded corners for theme %q", th.ID)
		}
		if !th.palette.rounded && !strings.Contains(out, "┌") {
			t.Fatalf("expected sharp corners for theme %q", th.ID)
		}
	}
}

func TestCreateOptimisticReconcileAndRollback(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cals, evs := sampleEvents(now)
	cache := newFakeCache(cals, evs)
	writer := &fakeWriter{
		insertFn: func(ctx context.Context, ev model.Event) (model.Event, error) {
			ev.ID = "srv-new-1"
			return ev, nil
		},
	}

	app := newApp(
		context.Background(), cache, nil, writer, func() time.Time { return now }, Options{},
	)
	app.Update(keyPress("n"))
	typeString(app, "Sprint Planning today 14:00")
	_, cmd := app.Update(keyPress("enter"))
	if cmd == nil {
		t.Fatal("expected insert command")
	}
	tempKey1 := fmt.Sprintf("primary/local-%d-1", now.UnixNano())
	if _, ok := cache.events[tempKey1]; !ok {
		t.Fatal("expected optimistic temp event in cache before server reply")
	}

	app.Update(cmd())
	if _, ok := cache.events[tempKey1]; ok {
		t.Fatal("expected temp event removed after reconciliation")
	}
	if _, ok := cache.events["primary/srv-new-1"]; !ok {
		t.Fatal("expected server event saved in cache")
	}

	writer.insertFn = func(ctx context.Context, ev model.Event) (model.Event, error) {
		return model.Event{}, errors.New("quota exceeded")
	}
	app.Update(keyPress("n"))
	typeString(app, "Failing Event today 15:00")
	_, cmd = app.Update(keyPress("enter"))
	tempKey2 := fmt.Sprintf("primary/local-%d-2", now.UnixNano())
	if _, ok := cache.events[tempKey2]; !ok {
		t.Fatal("expected optimistic temp event before rollback")
	}
	app.Update(cmd())
	if _, ok := cache.events[tempKey2]; ok {
		t.Fatal("expected temp event rolled back on error")
	}
	if !strings.Contains(app.errMsg, "quota exceeded") {
		t.Fatalf("expected error in status bar, got %q", app.errMsg)
	}
}

func TestEditAndDeleteWithRollback(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cals, evs := sampleEvents(now)
	cache := newFakeCache(cals, evs)
	writer := &fakeWriter{
		patchFn: func(ctx context.Context, ev model.Event) (model.Event, error) {
			return model.Event{}, errors.New("patch failed")
		},
		deleteFn: func(ctx context.Context, calID, evID string) error {
			return errors.New("delete failed")
		},
	}

	app := newApp(
		context.Background(), cache, nil, writer, func() time.Time { return now }, Options{},
	)
	ev, _ := app.selectedEvent()
	edited := ev
	edited.Description = "Daily check-in v2"
	editPath := filepath.Join(t.TempDir(), "edit.md")
	doc := eventdoc.Encode(edited, time.Local)
	if err := os.WriteFile(editPath, []byte(doc), 0o600); err != nil {
		t.Fatalf("write edit doc: %v", err)
	}
	_, cmd := app.Update(editorDoneMsg{prev: ev, path: editPath})
	if cache.events["primary/ev-1"].Description != "Daily check-in v2" {
		t.Fatalf(
			"expected optimistic edit in cache, got %q",
			cache.events["primary/ev-1"].Description,
		)
	}
	if cache.events["primary/ev-1"].MeetingLink != "https://meet.example/standup" {
		t.Fatal("expected MeetingLink preserved across editor edit")
	}
	app.Update(cmd())
	if cache.events["primary/ev-1"].Description != "Daily check-in" {
		t.Fatalf(
			"expected rollback on patch error, got %q",
			cache.events["primary/ev-1"].Description,
		)
	}
	if !strings.Contains(app.errMsg, "patch failed") {
		t.Fatalf("expected patch error, got %q", app.errMsg)
	}

	app.Update(keyPress("d"))
	app.Update(keyPress("n"))
	if app.modal.active() {
		t.Fatal("expected delete modal closed on n")
	}

	app.Update(keyPress("d"))
	_, cmd = app.Update(keyPress("y"))
	if _, ok := cache.events["primary/ev-1"]; ok {
		t.Fatal("expected optimistic delete from cache")
	}
	app.Update(cmd())
	if _, ok := cache.events["primary/ev-1"]; !ok {
		t.Fatal("expected event restored on delete error")
	}
	if !strings.Contains(app.errMsg, "delete failed") {
		t.Fatalf("expected delete error, got %q", app.errMsg)
	}
}

func TestMouseSupport(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cals, evs := sampleEvents(now)
	cache := newFakeCache(cals, evs)
	writer := &fakeWriter{}
	app := newApp(
		context.Background(), cache, nil, writer, func() time.Time { return now }, Options{},
	)
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	if app.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("expected MouseModeCellMotion, got %v", app.View().MouseMode)
	}

	app.Update(tea.MouseClickMsg{X: 5, Y: 5, Button: tea.MouseLeft})
	if app.cursor != 1 {
		t.Fatalf("expected clicking second day event row to select idx 1, got %d", app.cursor)
	}

	app.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if app.cursor != 0 {
		t.Fatalf("expected wheel up to move cursor to 0, got %d", app.cursor)
	}
	app.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if app.cursor != 1 {
		t.Fatalf("expected wheel down to move cursor to 1, got %d", app.cursor)
	}

	app.Update(tea.MouseClickMsg{X: 10, Y: 0, Button: tea.MouseLeft})
	if app.view != viewWeek {
		t.Fatal("expected clicking 2 WEEK tab to switch to week view")
	}

	colW := 100 / 7
	friX := 4*colW + 2
	app.Update(tea.MouseClickMsg{X: friX, Y: 4, Button: tea.MouseLeft})
	if app.cursor != 2 {
		t.Fatalf("expected Friday cell click to select idx 2, got %d", app.cursor)
	}

	app.Update(tea.MouseClickMsg{X: 3, Y: 0, Button: tea.MouseLeft})
	if app.view != viewAgenda {
		t.Fatal("expected clicking 1 AGENDA tab to switch to agenda view")
	}
}

func TestOfflineLocalFirstWritesAndPendingCounter(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cache := newFakeCache(nil, nil)
	app := newApp(context.Background(), cache, nil, nil, func() time.Time { return now }, Options{})

	app.Update(keyPress("n"))
	if app.modal.kind != modalAdd {
		t.Fatalf("expected add modal offline, got kind=%v err=%q", app.modal.kind, app.errMsg)
	}
	typeString(app, "Offline Event today 10:00")
	app.Update(keyPress("enter"))

	if len(cache.events) != 1 || len(cache.ops) != 1 || cache.ops[0].Kind != model.OpCreate {
		t.Fatalf("expected 1 local event and 1 create op, got events=%d ops=%d",
			len(cache.events), len(cache.ops))
	}
	if app.pendingCount != 1 || !strings.Contains(app.View().Content, "local") {
		t.Fatalf("expected 'local' status in local-only mode, count=%d", app.pendingCount)
	}

	ev, _ := app.selectedEvent()
	edited := ev
	edited.Summary = "Offline Event Edited"
	editPath := filepath.Join(t.TempDir(), "edit.md")
	doc := eventdoc.Encode(edited, time.Local)
	if err := os.WriteFile(editPath, []byte(doc), 0o600); err != nil {
		t.Fatalf("write edit doc: %v", err)
	}
	app.Update(editorDoneMsg{prev: ev, path: editPath})
	if app.pendingCount != 2 {
		t.Fatalf("expected pendingCount=2 after local edit, got %d", app.pendingCount)
	}

	app.syncer = &fakeSyncer{}
	if !strings.Contains(app.View().Content, "2 pending") {
		t.Fatal("expected '2 pending' in status bar when syncer is attached")
	}

	app.Update(keyPress("d"))
	app.Update(keyPress("y"))
	if len(cache.events) != 0 || app.pendingCount != 3 {
		t.Fatalf("expected 0 events and 3 pending after local delete, got %d / %d",
			len(cache.events), app.pendingCount)
	}
}

func TestPrioritiesTagsNotesDockAndHelpModal(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cals, evs := sampleEvents(now)
	evs[1].Priority = model.PriorityHigh
	evs[1].Tags = []string{"work", "design"}
	cache := newFakeCache(cals, evs)
	app := newApp(context.Background(), cache, nil, nil, func() time.Time { return now }, Options{})

	app.Update(keyPress("?"))
	if app.modal.kind != modalHelp {
		t.Fatal("expected help modal on ?")
	}
	helpView := app.View().Content
	for _, want := range []string{"HELP", "HOW TO TYPE EVENTS", "(A) high", "+work", "//"} {
		if !strings.Contains(helpView, want) {
			t.Fatalf("expected %q in help modal:\n%s", want, helpView)
		}
	}
	app.Update(keyPress("?"))
	if app.modal.active() {
		t.Fatal("expected help modal closed on ?")
	}

	app.Update(keyPress("j"))
	view := app.View().Content
	for _, want := range []string{"[A]", "#work", "NOTES", "press e to edit or E for nvim"} {
		if !strings.Contains(view, want) {
			t.Fatalf("expected %q in agenda/detail view:\n%s", want, view)
		}
	}

	ev2, _ := app.selectedEvent()
	editedEv2 := ev2
	editedEv2.Description = "Bring architecture slides"
	notePath := filepath.Join(t.TempDir(), "note.md")
	doc := eventdoc.Encode(editedEv2, time.Local)
	if err := os.WriteFile(notePath, []byte(doc), 0o600); err != nil {
		t.Fatalf("write note doc: %v", err)
	}
	app.Update(editorDoneMsg{prev: ev2, path: notePath})
	if cache.events["primary/ev-2"].Description != "Bring architecture slides" {
		t.Fatalf("expected saved note, got %q", cache.events["primary/ev-2"].Description)
	}

	app.Update(keyPress("/"))
	typeString(app, "#design")
	app.Update(keyPress("enter"))
	if len(app.visible) != 1 || app.visible[0].ID != "ev-2" {
		t.Fatalf("expected #design filter to match ev-2, got %d", len(app.visible))
	}
	app.Update(keyPress("esc"))

	app.Update(keyPress("/"))
	typeString(app, "a")
	app.Update(keyPress("enter"))
	if len(app.visible) == 0 {
		t.Fatalf("expected priority filter to match ev-2, got %d", len(app.visible))
	}
}

func TestMonthViewNavigationRenderAndMouse(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cals, evs := sampleEvents(now)
	cache := newFakeCache(cals, evs)
	app := newApp(context.Background(), cache, nil, nil, func() time.Time { return now }, Options{})
	app.Update(tea.WindowSizeMsg{Width: 105, Height: 34})

	app.Update(keyPress("3"))
	if app.view != viewMonth {
		t.Fatal("expected viewMonth after pressing 3")
	}
	monthOut := app.View().Content
	for _, want := range []string{"3 MONTH", "June 2026", "Mon", "Sun", "10*", "Standup"} {
		if !strings.Contains(monthOut, want) {
			t.Fatalf("expected %q in month view:\n%s", want, monthOut)
		}
	}

	app.Update(keyPress("]"))
	if app.anchor.Month() != time.July || !strings.Contains(app.View().Content, "July 2026") {
		t.Fatalf("expected July 2026 after ], got anchor=%v", app.anchor)
	}
	app.Update(keyPress("["))
	if app.anchor.Month() != time.June {
		t.Fatalf("expected June 2026 after [, got anchor=%v", app.anchor)
	}

	app.Update(keyPress("1"))
	app.Update(tea.MouseClickMsg{X: 20, Y: 0, Button: tea.MouseLeft})
	if app.view != viewMonth {
		t.Fatal("expected clicking 3 MONTH tab to switch to month view")
	}

	colW := 105 / 7
	friX := 4*colW + 2
	app.Update(tea.MouseClickMsg{X: friX, Y: 7, Button: tea.MouseLeft})
	if app.cursor != 2 {
		t.Fatalf("expected clicking June 12 cell to select ev-3 (idx 2), got %d", app.cursor)
	}

	app.Update(tea.WindowSizeMsg{Width: 70, Height: 22})
	if app.View().Content == "" {
		t.Fatal("expected non-empty month view at 70x22")
	}
}

func TestLayoutDimensionsExactFit(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cals, evs := sampleEvents(now)
	evs[0].Priority = model.PriorityHigh
	evs[0].Tags = []string{"work", "urgent"}
	cache := newFakeCache(cals, evs)
	app := newApp(context.Background(), cache, nil, nil, func() time.Time { return now }, Options{})

	checkFit := func(label string, w, h int) {
		t.Helper()
		content := app.View().Content
		lines := strings.Split(content, "\n")
		if len(lines) > h {
			t.Fatalf("%s (%dx%d): rendered %d lines, exceeds height %d", label, w, h, len(lines), h)
		}
		for i, ln := range lines {
			if lw := lipgloss.Width(ln); lw > w {
				t.Fatalf("%s (%dx%d): line %d visual width %d exceeds %d", label, w, h, i, lw, w)
			}
		}
	}

	for _, sz := range [][2]int{{100, 30}, {80, 24}} {
		w, h := sz[0], sz[1]
		app.Update(tea.WindowSizeMsg{Width: w, Height: h})

		app.Update(keyPress("1"))
		checkFit("agenda", w, h)

		app.Update(keyPress("2"))
		checkFit("week", w, h)

		app.Update(keyPress("3"))
		checkFit("month", w, h)

		app.Update(keyPress("a"))
		longInput := "Very long event title tomorrow 10am-11:30am " +
			"@Conference Room B p1 #work #launch // extra detailed notes here"
		typeString(app, longInput)
		checkFit("docked-add-long", w, h)
		app.Update(keyPress("esc"))

		app.Update(keyPress("?"))
		checkFit("help", w, h)
		app.Update(keyPress("esc"))
	}

	app.Update(keyPress("1"))
	app.Update(keyPress("G"))
	if app.cursor != len(app.visible)-1 {
		t.Fatalf("expected G to jump to last event, got %d", app.cursor)
	}
	app.Update(keyPress("g"))
	app.Update(keyPress("g"))
	if app.cursor != 0 {
		t.Fatalf("expected gg to jump to first event, got %d", app.cursor)
	}
}

func TestTextInputScrollingAndWordEditing(t *testing.T) {
	st := newStyles(DefaultTheme().palette)
	ti := newInput("", "", 20)
	ti.Focus()

	long := "Ship release tomorrow 10am @HQ p1 #work // very long note"
	for _, r := range long {
		ti, _ = ti.Update(keyPress(string(r)))
	}
	rendered := ti.View(st)
	if w := lipgloss.Width(rendered); w > 20+len(ti.Prompt) {
		t.Fatalf("scrolled input width = %d, exceeds %d", w, 20+len(ti.Prompt))
	}

	ti, _ = ti.Update(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	if strings.HasSuffix(ti.Value(), "note") {
		t.Fatalf("expected ctrl+w to delete last word, got %q", ti.Value())
	}

	ti, _ = ti.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	ti, _ = ti.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModAlt})
	ti, _ = ti.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if ti.Value() != "Ship " {
		t.Fatalf("expected alt+right + ctrl+k to leave 'Ship ', got %q", ti.Value())
	}
}

func TestNvimMonthSpatialAndDayDrillDown(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cals, evs := sampleEvents(now)
	cache := newFakeCache(cals, evs)
	app := newApp(context.Background(), cache, nil, nil, func() time.Time { return now }, Options{})
	app.Update(tea.WindowSizeMsg{Width: 105, Height: 34})

	app.Update(keyPress("3"))
	if app.modeLabel() != "NORMAL" {
		t.Fatalf("expected NORMAL mode, got %q", app.modeLabel())
	}
	app.Update(keyPress("j"))
	if app.anchor.Day() != 17 {
		t.Fatalf("expected j in month grid to move +7d to June 17, got %v", app.anchor)
	}
	app.Update(keyPress("k"))
	if app.anchor.Day() != 10 {
		t.Fatalf("expected k in month grid to move -7d to June 10, got %v", app.anchor)
	}
	app.Update(keyPress("l"))
	if app.anchor.Day() != 11 {
		t.Fatalf("expected l in month grid to move +1d to June 11, got %v", app.anchor)
	}
	app.Update(keyPress("h"))
	if app.anchor.Day() != 10 {
		t.Fatalf("expected h in month grid to move -1d to June 10, got %v", app.anchor)
	}

	app.Update(keyPress("enter"))
	if !app.monthDrill || app.modeLabel() != "DAY" {
		t.Fatalf("expected DAY mode on enter, drill=%v mode=%q", app.monthDrill, app.modeLabel())
	}
	if !strings.Contains(app.View().Content, "DAY") {
		t.Fatal("expected DAY mode badge in status bar")
	}
	if app.cursor != 0 {
		t.Fatalf("expected cursor 0 on June 10 first event, got %d", app.cursor)
	}
	app.Update(keyPress("j"))
	if app.cursor != 1 {
		t.Fatalf("expected j in DAY mode to select second June 10 event, got %d", app.cursor)
	}
	app.Update(keyPress("esc"))
	if app.monthDrill || app.modeLabel() != "NORMAL" {
		t.Fatalf("expected esc to exit DAY mode, drill=%v mode=%q", app.monthDrill, app.modeLabel())
	}
}

func TestNvimCommandLine(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cals, evs := sampleEvents(now)
	cache := newFakeCache(cals, evs)
	var savedTheme string
	opts := Options{
		Theme: "terminal",
		SaveTheme: func(id string) error {
			savedTheme = id
			return nil
		},
	}
	app := newApp(context.Background(), cache, nil, nil, func() time.Time { return now }, opts)

	app.Update(keyPress(":"))
	if app.modal.kind != modalCommand || app.modeLabel() != "COMMAND" {
		t.Fatalf("expected COMMAND modal on :, kind=%v mode=%q", app.modal.kind, app.modeLabel())
	}
	typeString(app, "theme nord")
	if !strings.Contains(app.View().Content, "switch theme to Nord") {
		t.Fatalf("expected live command preview for theme nord:\n%s", app.View().Content)
	}
	app.Update(keyPress("enter"))
	if app.themeID != "nord" || savedTheme != "nord" {
		t.Fatalf("expected theme nord applied & saved, got %q / %q", app.themeID, savedTheme)
	}

	app.Update(keyPress("3"))
	app.Update(keyPress("l"))
	app.Update(keyPress(":"))
	typeString(app, "Dentist 2pm @Clinic")
	app.Update(keyPress("enter"))
	if len(cache.ops) != 1 {
		t.Fatalf("expected 1 created op from plain-English command line, got %d", len(cache.ops))
	}
	created := cache.ops[0].Event
	if created.Summary != "Dentist" || created.Start.In(time.Local).Day() != 11 {
		t.Fatalf("expected Dentist on focused June 11, got %+v", created)
	}

	app.Update(keyPress(":"))
	typeString(app, "week")
	app.Update(keyPress("enter"))
	if app.view != viewWeek {
		t.Fatalf("expected :week to switch to viewWeek, got %v", app.view)
	}
}

func TestUnifiedBacklogScheduleDoneAndToggle(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cals, evs := sampleEvents(now)
	evs = append(evs, model.Event{
		CalendarID: "primary",
		ID:         "local-backlog-1",
		Summary:    "Build a honeypot",
		Kind:       model.Unscheduled,
		Status:     model.Confirmed,
		Priority:   model.PriorityHigh,
		Tags:       []string{"sec"},
	})
	cache := newFakeCache(cals, evs)
	app := newApp(context.Background(), cache, nil, nil, func() time.Time { return now }, Options{})
	app.Update(tea.WindowSizeMsg{Width: 110, Height: 32})

	if !app.showBacklog || len(app.backlog) != 1 {
		t.Fatalf("expected backlog rail open with 1 item, show=%v len=%d",
			app.showBacklog, len(app.backlog))
	}
	if !strings.Contains(app.View().Content, "Build a honeypot") {
		t.Fatal("expected backlog item rendered in 1 DAY view")
	}

	app.Update(keyPress("a"))
	typeString(app, "Read book p2 #study")
	app.Update(keyPress("enter"))
	if len(app.backlog) != 2 {
		t.Fatalf("expected unscheduled quick-add to add to backlog, len=%d", len(app.backlog))
	}

	app.Update(keyPress("tab"))
	if !app.focusBacklog || app.modeLabel() != "BACKLOG" {
		t.Fatalf("expected BACKLOG focus on tab, focus=%v mode=%q",
			app.focusBacklog, app.modeLabel())
	}

	app.Update(keyPress("b"))
	if app.modal.kind != modalSchedule {
		t.Fatalf("expected b to open modalSchedule, got %v", app.modal.kind)
	}
	typeString(app, "15:00")
	app.Update(keyPress("enter"))
	if len(app.backlog) != 1 {
		t.Fatalf("expected scheduled item promoted out of backlog, remaining=%d", len(app.backlog))
	}
	if len(app.visible) != 3 {
		t.Fatalf("expected scheduled item visible on today, visible=%d", len(app.visible))
	}

	app.Update(keyPress("tab"))
	app.Update(keyPress("x"))
	if len(app.backlog) != 0 {
		t.Fatalf("expected backlog item marked done, remaining=%d", len(app.backlog))
	}

	app.Update(keyPress("s"))
	if app.showBacklog || app.focusBacklog {
		t.Fatalf("expected s to hide backlog rail, show=%v focus=%v",
			app.showBacklog, app.focusBacklog)
	}

	app.Update(keyPress("e"))
	if app.modal.kind != modalEdit || !strings.Contains(app.View().Content, "[ctrl+e] open in nvim") {
		t.Fatalf("expected inline EDIT ITEM modal on e, kind=%v", app.modal.kind)
	}
	typeString(app, " // quick note")
	app.Update(keyPress("enter"))
	if app.modal.active() {
		t.Fatal("expected edit modal closed on enter")
	}
	app.Update(keyPress("e"))
	_, cmd := app.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl})
	if app.modal.active() || cmd == nil {
		t.Fatalf("expected ctrl+e to escalate from inline edit to external editor")
	}
}

func TestInitialViewDateHostNvimAndWatchReload(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cals, evs := sampleEvents(now)
	cache := newFakeCache(cals, evs)
	watchFile := filepath.Join(t.TempDir(), "cache.db")
	if err := os.WriteFile(watchFile, []byte("v1"), 0o600); err != nil {
		t.Fatalf("write watch file: %v", err)
	}
	targetDate := now.AddDate(0, 0, 2)
	app := newApp(context.Background(), cache, nil, nil, func() time.Time { return now }, Options{
		InitialView: "week",
		InitialDate: targetDate,
		WatchPaths:  []string{watchFile},
	})
	if app.view != viewWeek {
		t.Fatalf("expected viewWeek, got %v", app.view)
	}
	if app.anchor.Format("2006-01-02") != targetDate.Format("2006-01-02") {
		t.Fatalf("anchor = %s, want %s", app.anchor.Format("2006-01-02"), targetDate.Format("2006-01-02"))
	}

	extra := model.Event{
		CalendarID: "primary",
		ID:         "ev-new",
		Summary:    "Added From CLI",
		Kind:       model.Timed,
		Start:      now.Add(4 * time.Hour),
		End:        now.Add(5 * time.Hour),
		Status:     model.Confirmed,
	}
	_ = cache.UpsertEvents(context.Background(), []model.Event{extra})
	if err := os.WriteFile(watchFile, []byte("v2-mutated"), 0o600); err != nil {
		t.Fatalf("mutate watch file: %v", err)
	}
	_, cmd := app.Update(watchTickMsg{})
	if cmd == nil {
		t.Fatal("expected watchTickMsg to schedule next tick")
	}
	found := false
	for _, ev := range app.events {
		if ev.ID == "ev-new" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected watchTickMsg to reload new event from cache")
	}

	t.Setenv("NVIM", "/tmp/nvim.test.sock")
	t.Setenv("GOCAL_NVIM_NEST", "")
	if got := hostNvimServer("nvim"); got != "/tmp/nvim.test.sock" {
		t.Fatalf("hostNvimServer(nvim) = %q, want socket", got)
	}
	if got := hostNvimServer("nano"); got != "" {
		t.Fatalf("hostNvimServer(nano) = %q, want empty", got)
	}
	t.Setenv("GOCAL_NVIM_NEST", "1")
	if got := hostNvimServer("nvim"); got != "" {
		t.Fatalf("expected GOCAL_NVIM_NEST=1 to disable host nvim, got %q", got)
	}

	err := waitForSentinel(
		context.Background(),
		filepath.Join(t.TempDir(), "missing.sock"),
		filepath.Join(t.TempDir(), "done"),
	)
	if !errors.Is(err, ErrHostNvimClosed) {
		t.Fatalf("expected ErrHostNvimClosed when server socket missing, got %v", err)
	}
}

func TestDeleteRecurringSeriesInTUI(t *testing.T) {
	now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.Local)
	evs := []model.Event{
		{
			CalendarID:  "primary",
			ID:          "cara_1",
			RecurringID: "cara",
			Summary:     "Zoom with Cara",
			Kind:        model.Timed,
			Start:       now.Add(time.Hour),
			End:         now.Add(2 * time.Hour),
			Status:      model.Confirmed,
		},
		{
			CalendarID:  "primary",
			ID:          "cara_2",
			RecurringID: "cara",
			Summary:     "Zoom with Cara",
			Kind:        model.Timed,
			Start:       now.AddDate(0, 0, 7).Add(time.Hour),
			End:         now.AddDate(0, 0, 7).Add(2 * time.Hour),
			Status:      model.Confirmed,
		},
	}
	cals := []model.Calendar{{ID: "primary", Summary: "Primary", Primary: true, Selected: true}}
	cache := newFakeCache(cals, evs)
	var deleted []string
	writer := &fakeWriter{
		deleteFn: func(_ context.Context, calID, evID string) error {
			deleted = append(deleted, calID+"/"+evID)
			return nil
		},
	}
	app := newApp(
		context.Background(),
		cache,
		nil,
		writer,
		func() time.Time { return now },
		Options{},
	)

	m, _ := app.Update(keyPress("d"))
	app = m.(*App)
	if app.modal.kind != modalDelete {
		t.Fatalf("expected modalDelete, got %v", app.modal.kind)
	}
	m, cmd := app.Update(keyPress("s"))
	app = m.(*App)
	if cmd == nil {
		t.Fatal("expected deleteCmd for series")
	}
	_ = cmd()
	if len(deleted) != 1 || deleted[0] != "primary/cara" {
		t.Fatalf("expected master series deleted, got %v", deleted)
	}
	if len(cache.events) != 0 {
		t.Fatalf("expected all recurring instances purged from cache, got %d", len(cache.events))
	}
}
