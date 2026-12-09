package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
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
		if ev.End.Before(from) || ev.Start.After(to) {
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

func (f *fakeCache) DeleteEvent(ctx context.Context, calendarID, eventID string) error {
	delete(f.events, calendarID+"/"+eventID)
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
	quickAddFn func(ctx context.Context, calID, text string) (model.Event, error)
	insertFn   func(ctx context.Context, ev model.Event) (model.Event, error)
	patchFn    func(ctx context.Context, ev model.Event) (model.Event, error)
	deleteFn   func(ctx context.Context, calID, evID string) error
}

func (f *fakeWriter) QuickAdd(ctx context.Context, calID, text string) (model.Event, error) {
	return f.quickAddFn(ctx, calID, text)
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

	app := newApp(context.Background(), cache, syncer, nil, func() time.Time { return now })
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
	if len(app.visible) != 3 {
		t.Fatalf("expected 3 events after sync refresh, got %d", len(app.visible))
	}
	view := app.View().Content
	if !strings.Contains(view, "Design Review") {
		t.Fatal("expected rendered view to contain synced event")
	}
}

func TestNavigationViewSwitchAndResize(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cals, evs := sampleEvents(now)
	cache := newFakeCache(cals, evs)
	app := newApp(context.Background(), cache, nil, nil, func() time.Time { return now })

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
	if !app.anchor.Equal(prevAnchor.AddDate(0, 0, 7)) {
		t.Fatalf("expected +7 days in week view, got %v", app.anchor)
	}
	app.Update(keyPress("h"))
	if !app.anchor.Equal(prevAnchor) {
		t.Fatalf("expected anchor restored after h, got %v", app.anchor)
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
	app := newApp(context.Background(), cache, nil, nil, func() time.Time { return now })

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
	if app.filterQuery != "" || len(app.visible) != 3 {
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

	app := newApp(context.Background(), cache, syncer, nil, func() time.Time { return now })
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
	if app.modal.kind != modalCreate {
		t.Fatalf("expected 'a' to open create modal in local mode, got %v", app.modal.kind)
	}
}

func TestQuickAddModal(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cals, evs := sampleEvents(now)
	cache := newFakeCache(cals, evs)
	created := model.Event{
		CalendarID: "primary",
		ID:         "srv-qa-1",
		Summary:    "Coffee with Sam",
		Kind:       model.Timed,
		Start:      now.Add(4 * time.Hour),
		End:        now.Add(5 * time.Hour),
		Status:     model.Confirmed,
	}
	writer := &fakeWriter{
		quickAddFn: func(ctx context.Context, calID, text string) (model.Event, error) {
			if calID != "primary" || text != "Coffee tomorrow" {
				t.Fatalf("unexpected quickadd args: %q %q", calID, text)
			}
			return created, nil
		},
	}

	app := newApp(context.Background(), cache, nil, writer, func() time.Time { return now })
	app.Update(keyPress("a"))
	if app.modal.kind != modalQuickAdd {
		t.Fatal("expected quick-add modal")
	}
	typeString(app, "Coffee tomorrow")
	_, cmd := app.Update(keyPress("enter"))
	if cmd == nil {
		t.Fatal("expected quick-add command")
	}
	app.Update(cmd())

	if _, ok := cache.events["primary/srv-qa-1"]; !ok {
		t.Fatal("expected quick-added event in cache")
	}
	if len(app.visible) != 4 {
		t.Fatalf("expected 4 visible events, got %d", len(app.visible))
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

	app := newApp(context.Background(), cache, nil, writer, func() time.Time { return now })
	app.Update(keyPress("n"))
	typeString(app, "Sprint Planning")
	_, cmd := app.Update(keyPress("enter"))
	if cmd == nil {
		t.Fatal("expected insert command")
	}
	if _, ok := cache.events["primary/local-1"]; !ok {
		t.Fatal("expected optimistic temp event in cache before server reply")
	}

	app.Update(cmd())
	if _, ok := cache.events["primary/local-1"]; ok {
		t.Fatal("expected temp event removed after reconciliation")
	}
	if _, ok := cache.events["primary/srv-new-1"]; !ok {
		t.Fatal("expected server event saved in cache")
	}

	writer.insertFn = func(ctx context.Context, ev model.Event) (model.Event, error) {
		return model.Event{}, errors.New("quota exceeded")
	}
	app.Update(keyPress("n"))
	typeString(app, "Failing Event")
	_, cmd = app.Update(keyPress("enter"))
	if _, ok := cache.events["primary/local-2"]; !ok {
		t.Fatal("expected optimistic temp event before rollback")
	}
	app.Update(cmd())
	if _, ok := cache.events["primary/local-2"]; ok {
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

	app := newApp(context.Background(), cache, nil, writer, func() time.Time { return now })
	app.Update(keyPress("e"))
	if app.modal.kind != modalEdit {
		t.Fatal("expected edit modal")
	}
	typeString(app, " v2")
	_, cmd := app.Update(keyPress("enter"))
	if cache.events["primary/ev-1"].Summary != "Standup v2" {
		t.Fatalf("expected optimistic edit in cache, got %q", cache.events["primary/ev-1"].Summary)
	}
	app.Update(cmd())
	if cache.events["primary/ev-1"].Summary != "Standup" {
		t.Fatalf("expected rollback on patch error, got %q", cache.events["primary/ev-1"].Summary)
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
	app := newApp(context.Background(), cache, nil, writer, func() time.Time { return now })
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	if app.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("expected MouseModeCellMotion, got %v", app.View().MouseMode)
	}

	app.Update(tea.MouseClickMsg{X: 5, Y: 4, Button: tea.MouseLeft})
	if app.cursor != 1 {
		t.Fatalf("expected clicking second agenda event row to select idx 1, got %d", app.cursor)
	}

	app.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if app.cursor != 2 {
		t.Fatalf("expected wheel down to move cursor to 2, got %d", app.cursor)
	}
	app.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if app.cursor != 1 {
		t.Fatalf("expected wheel up to move cursor to 1, got %d", app.cursor)
	}

	app.Update(tea.MouseClickMsg{X: 13, Y: 0, Button: tea.MouseLeft})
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

	app.Update(keyPress("n"))
	app.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if app.modal.focus != 1 {
		t.Fatalf("expected wheel down in modal to focus field 1, got %d", app.modal.focus)
	}
	app.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if app.modal.focus != 0 {
		t.Fatalf("expected wheel up in modal to focus field 0, got %d", app.modal.focus)
	}
}

func TestOfflineLocalFirstWritesAndPendingCounter(t *testing.T) {
	now := time.Date(2026, 6, 10, 8, 30, 0, 0, time.Local)
	cache := newFakeCache(nil, nil)
	app := newApp(context.Background(), cache, nil, nil, func() time.Time { return now })

	app.Update(keyPress("n"))
	if app.modal.kind != modalCreate {
		t.Fatalf("expected create modal offline, got kind=%v err=%q", app.modal.kind, app.errMsg)
	}
	typeString(app, "Offline Event")
	app.Update(keyPress("enter"))

	if len(cache.events) != 1 || len(cache.ops) != 1 || cache.ops[0].Kind != model.OpCreate {
		t.Fatalf("expected 1 local event and 1 create op, got events=%d ops=%d",
			len(cache.events), len(cache.ops))
	}
	if app.pendingCount != 1 || !strings.Contains(app.View().Content, "local") {
		t.Fatalf("expected 'local' status in local-only mode, count=%d", app.pendingCount)
	}

	app.Update(keyPress("e"))
	typeString(app, " Edited")
	app.Update(keyPress("enter"))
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
