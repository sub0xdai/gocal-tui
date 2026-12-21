package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	cache, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = cache.Close() })
	return cache
}

func TestOpenCreatesSchema(t *testing.T) {
	cache := openTestStore(t)

	for _, table := range []string{"calendars", "events", "sync_state"} {
		var name string
		query := "SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?"
		if err := cache.db.QueryRow(query, table).Scan(&name); err != nil {
			t.Fatalf("table %q: %v", table, err)
		}
	}

	var version int
	if err := cache.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("read version: %v", err)
	}
	if version != len(migrations) {
		t.Fatalf("schema version = %d, want %d", version, len(migrations))
	}
}

func TestOpenIsIdempotent(t *testing.T) {
	cache, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := cache.migrate(); err != nil {
		t.Fatalf("remigrate: %v", err)
	}
	if err := cache.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestCalendarsUpsertUpdateAndOrder(t *testing.T) {
	cache := openTestStore(t)
	ctx := context.Background()

	initial := []model.Calendar{
		{ID: "work", Summary: "Work", TimeZone: "UTC", Selected: true},
		{ID: "main", Summary: "Zebra", TimeZone: "America/New_York", Primary: true, Selected: true},
		{ID: "alpha", Summary: "Alpha", BackgroundColor: "#112233", Selected: false},
	}
	if err := cache.UpsertCalendars(ctx, initial); err != nil {
		t.Fatalf("upsert calendars: %v", err)
	}

	got, err := cache.Calendars(ctx)
	if err != nil {
		t.Fatalf("calendars: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("len(calendars) = %d, want 3", len(got))
	}
	wantOrder := []string{"main", "alpha", "work"}
	for i, wantID := range wantOrder {
		if got[i].ID != wantID {
			t.Fatalf("calendars[%d].ID = %q, want %q", i, got[i].ID, wantID)
		}
	}
	if !got[0].Primary || !got[0].Selected {
		t.Fatalf("primary calendar flags = (%v, %v), want (true, true)",
			got[0].Primary, got[0].Selected)
	}
	if got[1].Primary || got[1].Selected {
		t.Fatalf("alpha calendar flags = (%v, %v), want (false, false)",
			got[1].Primary, got[1].Selected)
	}

	updated := []model.Calendar{
		{
			ID:              "work",
			Summary:         "Aardvark",
			Description:     "Updated",
			TimeZone:        "Europe/London",
			BackgroundColor: "#abcdef",
			Primary:         false,
			Selected:        false,
		},
	}
	if err := cache.UpsertCalendars(ctx, updated); err != nil {
		t.Fatalf("update calendar: %v", err)
	}

	got, err = cache.Calendars(ctx)
	if err != nil {
		t.Fatalf("calendars after update: %v", err)
	}
	if got[1].ID != "work" || got[1].Summary != "Aardvark" || got[1].Description != "Updated" {
		t.Fatalf("updated calendar = %+v", got[1])
	}
	if got[1].Selected {
		t.Fatalf("updated work calendar Selected = true, want false")
	}
}

func TestEventUpsertUpdateFetchAndDelete(t *testing.T) {
	cache := openTestStore(t)
	ctx := context.Background()

	cals := []model.Calendar{{ID: "primary", Summary: "Primary", Primary: true, Selected: true}}
	if err := cache.UpsertCalendars(ctx, cals); err != nil {
		t.Fatalf("upsert calendars: %v", err)
	}

	if _, err := cache.Event(ctx, "primary", "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing event err = %v, want ErrNotFound", err)
	}

	start := time.Date(2026, 6, 10, 14, 0, 0, 0, time.UTC)
	end := time.Date(2026, 6, 10, 15, 0, 0, 0, time.UTC)
	ev := model.Event{
		CalendarID:  "primary",
		ID:          "ev-1",
		Summary:     "Standup",
		Description: "Daily sync",
		Location:    "Room 1",
		Kind:        model.Timed,
		Start:       start,
		End:         end,
		Status:      model.Confirmed,
		HTMLLink:    "https://example.com/ev-1",
		MeetingLink: "https://meet.example.com/abc",
		Organizer:   "alice@example.com",
		ETag:        "etag-1",
		RecurringID: "rec-1",
	}
	if err := cache.UpsertEvents(ctx, []model.Event{ev}); err != nil {
		t.Fatalf("upsert event: %v", err)
	}

	got, err := cache.Event(ctx, "primary", "ev-1")
	if err != nil {
		t.Fatalf("fetch event: %v", err)
	}
	if !reflect.DeepEqual(got, ev) {
		t.Fatalf("got event %+v, want %+v", got, ev)
	}

	ev.Summary = "Updated Standup"
	ev.Status = model.Tentative
	ev.End = end.Add(30 * time.Minute)
	if err := cache.UpsertEvents(ctx, []model.Event{ev}); err != nil {
		t.Fatalf("update event: %v", err)
	}

	got, err = cache.Event(ctx, "primary", "ev-1")
	if err != nil {
		t.Fatalf("fetch updated event: %v", err)
	}
	if !reflect.DeepEqual(got, ev) {
		t.Fatalf("got updated event %+v, want %+v", got, ev)
	}

	if err := cache.DeleteEvent(ctx, "primary", "ev-1"); err != nil {
		t.Fatalf("delete event: %v", err)
	}
	if _, err := cache.Event(ctx, "primary", "ev-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete err = %v, want ErrNotFound", err)
	}
}

func TestEventsRangeOverlapAndFiltering(t *testing.T) {
	cache := openTestStore(t)
	ctx := context.Background()

	cals := []model.Calendar{
		{ID: "sel", Summary: "Selected", Selected: true},
		{ID: "unsel", Summary: "Unselected", Selected: false},
	}
	if err := cache.UpsertCalendars(ctx, cals); err != nil {
		t.Fatalf("upsert calendars: %v", err)
	}

	base := time.Date(2026, 6, 10, 10, 0, 0, 0, time.UTC)
	from := base
	to := base.Add(2 * time.Hour)

	events := []model.Event{
		{
			CalendarID: "sel", ID: "before", Summary: "Ends at from",
			Kind: model.Timed, Start: base.Add(-time.Hour), End: from, Status: model.Confirmed,
		},
		{
			CalendarID: "sel", ID: "overlap-start", Summary: "Overlaps start",
			Kind: model.Timed, Start: base.Add(-30 * time.Minute),
			End: base.Add(30 * time.Minute), Status: model.Confirmed,
		},
		{
			CalendarID: "sel", ID: "inside-late", Summary: "Inside later",
			Kind: model.Timed, Start: base.Add(time.Hour),
			End: base.Add(90 * time.Minute), Status: model.Confirmed,
		},
		{
			CalendarID: "sel", ID: "inside-early", Summary: "Inside earlier",
			Kind: model.Timed, Start: base.Add(15 * time.Minute),
			End: base.Add(45 * time.Minute), Status: model.Tentative,
		},
		{
			CalendarID: "sel", ID: "overlap-end", Summary: "Overlaps end",
			Kind: model.Timed, Start: base.Add(90 * time.Minute),
			End: base.Add(3 * time.Hour), Status: model.Confirmed,
		},
		{
			CalendarID: "sel", ID: "after", Summary: "Starts at to",
			Kind: model.Timed, Start: to, End: to.Add(time.Hour), Status: model.Confirmed,
		},
		{
			CalendarID: "sel", ID: "cancelled", Summary: "Cancelled",
			Kind: model.Timed, Start: base.Add(30 * time.Minute),
			End: base.Add(time.Hour), Status: model.Cancelled,
		},
		{
			CalendarID: "unsel", ID: "hidden", Summary: "Unselected cal",
			Kind: model.Timed, Start: base.Add(30 * time.Minute),
			End: base.Add(time.Hour), Status: model.Confirmed,
		},
	}
	if err := cache.UpsertEvents(ctx, events); err != nil {
		t.Fatalf("upsert events: %v", err)
	}

	got, err := cache.Events(ctx, from, to)
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	wantIDs := []string{"overlap-start", "inside-early", "inside-late", "overlap-end"}
	if len(got) != len(wantIDs) {
		t.Fatalf("len(events) = %d, want %d (%+v)", len(got), len(wantIDs), got)
	}
	for i, wantID := range wantIDs {
		if got[i].ID != wantID {
			t.Fatalf("events[%d].ID = %q, want %q", i, got[i].ID, wantID)
		}
	}
}

func TestSyncStateRoundTrip(t *testing.T) {
	cache := openTestStore(t)
	ctx := context.Background()

	cals := []model.Calendar{{ID: "primary", Summary: "Primary", Primary: true, Selected: true}}
	if err := cache.UpsertCalendars(ctx, cals); err != nil {
		t.Fatalf("upsert calendars: %v", err)
	}

	got, err := cache.SyncState(ctx, "primary")
	if err != nil {
		t.Fatalf("absent sync state err: %v", err)
	}
	if got != nil {
		t.Fatalf("absent sync state = %+v, want nil", got)
	}

	first := model.SyncState{
		CalendarID: "primary",
		Token:      "tok-1",
		WindowFrom: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		WindowTo:   time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		SyncedAt:   time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	}
	if err := cache.PutSyncState(ctx, first); err != nil {
		t.Fatalf("put sync state: %v", err)
	}

	got, err = cache.SyncState(ctx, "primary")
	if err != nil {
		t.Fatalf("get sync state: %v", err)
	}
	if got == nil || *got != first {
		t.Fatalf("got sync state %+v, want %+v", got, first)
	}

	second := first
	second.Token = "tok-2"
	second.SyncedAt = first.SyncedAt.Add(time.Hour)
	if err := cache.PutSyncState(ctx, second); err != nil {
		t.Fatalf("update sync state: %v", err)
	}

	got, err = cache.SyncState(ctx, "primary")
	if err != nil {
		t.Fatalf("get updated sync state: %v", err)
	}
	if got == nil || *got != second {
		t.Fatalf("got updated sync state %+v, want %+v", got, second)
	}
}

func TestPendingOpsQueue(t *testing.T) {
	cache := openTestStore(t)
	ctx := context.Background()

	n, err := cache.PendingOpCount(ctx)
	if err != nil || n != 0 {
		t.Fatalf("initial count = %d, err = %v", n, err)
	}

	ev := model.Event{
		CalendarID: "primary",
		ID:         "local-1",
		Summary:    "Offline Meeting",
		Kind:       model.Timed,
		Start:      time.Date(2026, 6, 10, 9, 0, 0, 0, time.UTC),
		End:        time.Date(2026, 6, 10, 10, 0, 0, 0, time.UTC),
		Status:     model.Confirmed,
	}
	id1, err := cache.EnqueueOp(ctx, model.PendingOp{
		Kind:       model.OpCreate,
		CalendarID: "primary",
		EventID:    "local-1",
		Event:      ev,
		CreatedAt:  time.Date(2026, 6, 10, 8, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("enqueue 1: %v", err)
	}
	id2, err := cache.EnqueueOp(ctx, model.PendingOp{
		Kind:       model.OpDelete,
		CalendarID: "primary",
		EventID:    "ev-old",
		CreatedAt:  time.Date(2026, 6, 10, 8, 1, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("enqueue 2: %v", err)
	}

	n, err = cache.PendingOpCount(ctx)
	if err != nil || n != 2 {
		t.Fatalf("count = %d, err = %v, want 2", n, err)
	}
	ops, err := cache.PendingOps(ctx)
	if err != nil || len(ops) != 2 {
		t.Fatalf("ops = %d, err = %v", len(ops), err)
	}
	if ops[0].ID != id1 || ops[0].Kind != model.OpCreate || ops[0].Event.Summary != "Offline Meeting" {
		t.Fatalf("unexpected first op: %+v", ops[0])
	}
	if ops[1].ID != id2 || ops[1].Kind != model.OpDelete || ops[1].EventID != "ev-old" {
		t.Fatalf("unexpected second op: %+v", ops[1])
	}

	if err := cache.DeletePendingOp(ctx, id1); err != nil {
		t.Fatalf("delete op 1: %v", err)
	}
	n, err = cache.PendingOpCount(ctx)
	if err != nil || n != 1 {
		t.Fatalf("count after delete = %d, err = %v, want 1", n, err)
	}

	_, err = cache.EnqueueOp(ctx, model.PendingOp{
		Kind:       model.OpCreate,
		CalendarID: "primary",
		EventID:    "local-2",
		Event:      model.Event{CalendarID: "primary", ID: "local-2", Summary: "Draft"},
	})
	if err != nil {
		t.Fatalf("enqueue local-2 create: %v", err)
	}
	_, err = cache.EnqueueOp(ctx, model.PendingOp{
		Kind:       model.OpUpdate,
		CalendarID: "primary",
		EventID:    "local-2",
		Event:      model.Event{CalendarID: "primary", ID: "local-2", Summary: "Draft v2"},
	})
	if err != nil {
		t.Fatalf("enqueue local-2 update: %v", err)
	}
	ops, err = cache.PendingOps(ctx)
	if err != nil || len(ops) != 2 ||
		ops[1].Kind != model.OpCreate || ops[1].Event.Summary != "Draft v2" {
		t.Fatalf("expected coalesced create with Draft v2, got %+v", ops)
	}

	_, err = cache.EnqueueOp(ctx, model.PendingOp{
		Kind:       model.OpDelete,
		CalendarID: "primary",
		EventID:    "local-2",
	})
	if err != nil {
		t.Fatalf("enqueue local-2 delete: %v", err)
	}
	n, err = cache.PendingOpCount(ctx)
	if err != nil || n != 1 {
		t.Fatalf("expected local-2 create cancelled on delete, count = %d", n)
	}

	_, err = cache.EnqueueOp(ctx, model.PendingOp{
		Kind:       model.OpUpdate,
		CalendarID: "primary",
		EventID:    "srv-1",
		Event:      model.Event{CalendarID: "primary", ID: "srv-1", Summary: "Edit 1"},
	})
	if err != nil {
		t.Fatalf("enqueue srv-1 update 1: %v", err)
	}
	_, err = cache.EnqueueOp(ctx, model.PendingOp{
		Kind:       model.OpUpdate,
		CalendarID: "primary",
		EventID:    "srv-1",
		Event:      model.Event{CalendarID: "primary", ID: "srv-1", Summary: "Edit 2"},
	})
	if err != nil {
		t.Fatalf("enqueue srv-1 update 2: %v", err)
	}
	ops, err = cache.PendingOps(ctx)
	if err != nil || len(ops) != 2 || ops[1].Event.Summary != "Edit 2" {
		t.Fatalf("expected coalesced update with Edit 2, got %+v", ops)
	}

	_, err = cache.EnqueueOp(ctx, model.PendingOp{
		Kind:       model.OpDelete,
		CalendarID: "primary",
		EventID:    "local-orphan",
	})
	if err != nil {
		t.Fatalf("enqueue local-orphan delete: %v", err)
	}
	n, err = cache.PendingOpCount(ctx)
	if err != nil || n != 2 {
		t.Fatalf("expected local-orphan delete not enqueued, count = %d", n)
	}
}

func TestEventPriorityAndTagsRoundTrip(t *testing.T) {
	cache := openTestStore(t)
	ctx := context.Background()
	if err := cache.UpsertCalendars(ctx, []model.Calendar{
		{ID: "primary", Summary: "Primary", Primary: true, Selected: true},
	}); err != nil {
		t.Fatalf("upsert calendar: %v", err)
	}
	ev := model.Event{
		CalendarID: "primary",
		ID:         "ev-pt",
		Summary:    "Launch",
		Kind:       model.Timed,
		Start:      time.Date(2026, 6, 10, 9, 0, 0, 0, time.UTC),
		End:        time.Date(2026, 6, 10, 10, 0, 0, 0, time.UTC),
		Status:     model.Confirmed,
		Priority:   model.PriorityHigh,
		Tags:       []string{"work", "launch"},
	}
	if err := cache.UpsertEvents(ctx, []model.Event{ev}); err != nil {
		t.Fatalf("upsert event: %v", err)
	}
	got, err := cache.Event(ctx, "primary", "ev-pt")
	if err != nil {
		t.Fatalf("get event: %v", err)
	}
	if got.Priority != model.PriorityHigh || len(got.Tags) != 2 || got.Tags[0] != "work" {
		t.Fatalf("unexpected priority/tags: %+v", got)
	}
	byID, err := cache.EventByID(ctx, "ev-pt")
	if err != nil {
		t.Fatalf("EventByID: %v", err)
	}
	if byID.ID != "ev-pt" || byID.CalendarID != "primary" {
		t.Fatalf("unexpected EventByID result: %+v", byID)
	}
	if _, err := cache.EventByID(ctx, "does-not-exist"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if err := cache.UpsertCalendars(ctx, []model.Calendar{
		{ID: "work", Summary: "Work", Selected: true},
	}); err != nil {
		t.Fatalf("upsert work calendar: %v", err)
	}
	dup := ev
	dup.CalendarID = "work"
	if err := cache.UpsertEvents(ctx, []model.Event{dup}); err != nil {
		t.Fatalf("upsert dup event: %v", err)
	}
	if _, err := cache.EventByID(ctx, "ev-pt"); !errors.Is(err, ErrAmbiguousEvent) {
		t.Fatalf("expected ErrAmbiguousEvent, got %v", err)
	}
}

func TestUnscheduledDoneAndLegacyTodoImport(t *testing.T) {
	cache := openTestStore(t)
	ctx := context.Background()
	if err := cache.UpsertCalendars(ctx, []model.Calendar{
		{ID: "primary", Summary: "Primary", Primary: true, Selected: true},
	}); err != nil {
		t.Fatalf("upsert calendar: %v", err)
	}

	todoPath := filepath.Join(t.TempDir(), "todo.txt")
	content := "(A) 2026-12-10 Ship unified items +gocal @dev\n" +
		"x 2026-12-11 2026-12-10 Already done\n" +
		"(C) Read book @study\n"
	if err := os.WriteFile(todoPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write todo.txt: %v", err)
	}
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	n, err := cache.ImportTodoFileOnce(ctx, todoPath, "primary", now)
	if err != nil || n != 3 {
		t.Fatalf("ImportTodoFileOnce = (%d, %v), want (3, nil)", n, err)
	}
	n2, err := cache.ImportTodoFileOnce(ctx, todoPath, "primary", now)
	if err != nil || n2 != 0 {
		t.Fatalf("second ImportTodoFileOnce = (%d, %v), want (0, nil)", n2, err)
	}

	open, err := cache.UnscheduledEvents(ctx, false)
	if err != nil || len(open) != 2 {
		t.Fatalf("open unscheduled = %d err=%v, want 2", len(open), err)
	}
	if open[0].Summary != "Ship unified items" || open[0].Priority != model.PriorityHigh {
		t.Fatalf("unexpected first item: %+v", open[0])
	}
	if err := cache.SetEventDone(ctx, "primary", open[0].ID, true); err != nil {
		t.Fatalf("SetEventDone: %v", err)
	}
	openAfter, err := cache.UnscheduledEvents(ctx, false)
	if err != nil || len(openAfter) != 1 {
		t.Fatalf("open after done = %d err=%v, want 1", len(openAfter), err)
	}
	all, err := cache.UnscheduledEvents(ctx, true)
	if err != nil || len(all) != 3 {
		t.Fatalf("all unscheduled = %d err=%v, want 3", len(all), err)
	}
}

func TestSyncTodoFileUpdatesAndSchedulesDue(t *testing.T) {
	cache := openTestStore(t)
	ctx := context.Background()
	if err := cache.UpsertCalendars(ctx, []model.Calendar{
		{ID: "primary", Summary: "Primary", Primary: true, Selected: true},
	}); err != nil {
		t.Fatalf("upsert calendar: %v", err)
	}

	todoPath := filepath.Join(t.TempDir(), "todo.txt")
	v1 := "(B) 2026-12-20 buy macbook @shops due:2026-12-20\n" +
		"(A) build honeypot +sec\n"
	if err := os.WriteFile(todoPath, []byte(v1), 0o600); err != nil {
		t.Fatalf("write v1: %v", err)
	}
	n, err := cache.SyncTodoFile(ctx, todoPath, "primary", time.UTC)
	if err != nil || n != 2 {
		t.Fatalf("SyncTodoFile v1 = (%d, %v), want (2, nil)", n, err)
	}
	day := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	evs, err := cache.Events(ctx, day, day.AddDate(0, 0, 1))
	if err != nil || len(evs) != 1 || evs[0].Summary != "buy macbook" ||
		evs[0].Location != "shops" || evs[0].Priority != model.PriorityMed {
		t.Fatalf("scheduled due task = %+v err=%v", evs, err)
	}
	backlog, err := cache.UnscheduledEvents(ctx, false)
	if err != nil || len(backlog) != 1 || backlog[0].Summary != "build honeypot" {
		t.Fatalf("backlog = %+v err=%v", backlog, err)
	}

	v2 := "x 2026-12-20 2026-12-20 build honeypot +sec\n" +
		"(C) read book +study\n"
	if err := os.WriteFile(todoPath, []byte(v2), 0o600); err != nil {
		t.Fatalf("write v2: %v", err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(todoPath, future, future)

	n2, err := cache.SyncTodoFile(ctx, todoPath, "primary", time.UTC)
	if err != nil || n2 != 2 {
		t.Fatalf("SyncTodoFile v2 = (%d, %v), want (2, nil)", n2, err)
	}
	evsAfter, err := cache.Events(ctx, day, day.AddDate(0, 0, 1))
	if err != nil || len(evsAfter) != 0 {
		t.Fatalf("expected removed due task gone, got %+v err=%v", evsAfter, err)
	}
	openAfter, err := cache.UnscheduledEvents(ctx, false)
	if err != nil || len(openAfter) != 1 || openAfter[0].Summary != "read book" {
		t.Fatalf("open after v2 = %+v err=%v", openAfter, err)
	}
}

func TestDeleteMasterPurgesRecurringInstancesAndRecurrenceRoundTrip(t *testing.T) {
	cache := openTestStore(t)
	ctx := context.Background()
	if err := cache.UpsertCalendars(ctx, []model.Calendar{
		{ID: "primary", Summary: "Primary", Primary: true, Selected: true},
	}); err != nil {
		t.Fatalf("upsert calendar: %v", err)
	}
	base := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	evs := []model.Event{
		{
			CalendarID:  "primary",
			ID:          "cara_20261221",
			RecurringID: "cara",
			Summary:     "Zoom with Cara",
			Kind:        model.Timed,
			Start:       base,
			End:         base.Add(time.Hour),
			Status:      model.Confirmed,
		},
		{
			CalendarID:  "primary",
			ID:          "cara_20261228",
			RecurringID: "cara",
			Summary:     "Zoom with Cara",
			Kind:        model.Timed,
			Start:       base.AddDate(0, 0, 7),
			End:         base.AddDate(0, 0, 7).Add(time.Hour),
			Status:      model.Confirmed,
		},
		{
			CalendarID: "primary",
			ID:         "standup",
			Summary:    "Standup",
			Kind:       model.Timed,
			Start:      base,
			End:        base.Add(30 * time.Minute),
			Status:     model.Confirmed,
			Recurrence: []string{"RRULE:FREQ=WEEKLY;BYDAY=MO,WE,FR"},
		},
	}
	if err := cache.UpsertEvents(ctx, evs); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	got, err := cache.Event(ctx, "primary", "standup")
	if err != nil || len(got.Recurrence) != 1 ||
		got.Recurrence[0] != "RRULE:FREQ=WEEKLY;BYDAY=MO,WE,FR" {
		t.Fatalf("recurrence round-trip = %+v err=%v", got.Recurrence, err)
	}
	if err := cache.DeleteEvent(ctx, "primary", "cara"); err != nil {
		t.Fatalf("delete master: %v", err)
	}
	remaining, err := cache.Events(ctx, base.AddDate(0, 0, -1), base.AddDate(0, 0, 30))
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	if len(remaining) != 1 || remaining[0].ID != "standup" {
		t.Fatalf("expected only standup left after series delete, got %+v", remaining)
	}
}
