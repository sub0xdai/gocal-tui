package sync

import (
	"context"
	"testing"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
)

type fakeCache struct {
	calendars  []model.Calendar
	events     map[string]model.Event
	syncStates map[string]model.SyncState
	putHistory []model.SyncState
}

func newFakeCache() *fakeCache {
	return &fakeCache{
		events:     make(map[string]model.Event),
		syncStates: make(map[string]model.SyncState),
	}
}

func eventKey(calendarID, eventID string) string {
	return calendarID + "/" + eventID
}

func (c *fakeCache) Calendars(_ context.Context) ([]model.Calendar, error) {
	return c.calendars, nil
}

func (c *fakeCache) UpsertCalendars(_ context.Context, calendars []model.Calendar) error {
	c.calendars = append([]model.Calendar(nil), calendars...)
	return nil
}

func (c *fakeCache) UpsertEvents(_ context.Context, events []model.Event) error {
	for _, ev := range events {
		c.events[eventKey(ev.CalendarID, ev.ID)] = ev
	}
	return nil
}

func (c *fakeCache) DeleteEvent(_ context.Context, calendarID, eventID string) error {
	delete(c.events, eventKey(calendarID, eventID))
	return nil
}

func (c *fakeCache) SyncState(_ context.Context, calendarID string) (*model.SyncState, error) {
	state, ok := c.syncStates[calendarID]
	if !ok {
		return nil, nil
	}
	cp := state
	return &cp, nil
}

func (c *fakeCache) PutSyncState(_ context.Context, state model.SyncState) error {
	c.syncStates[state.CalendarID] = state
	c.putHistory = append(c.putHistory, state)
	return nil
}

type fakeSource struct {
	calendars []model.Calendar
	queries   []model.EventQuery
	handler   func(q model.EventQuery) (model.EventPage, error)
}

func (s *fakeSource) Calendars(_ context.Context) ([]model.Calendar, error) {
	return s.calendars, nil
}

func (s *fakeSource) Events(_ context.Context, query model.EventQuery) (model.EventPage, error) {
	s.queries = append(s.queries, query)
	return s.handler(query)
}

func TestSyncInitialFullWindowAndPagination(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	cache := newFakeCache()
	source := &fakeSource{
		calendars: []model.Calendar{
			{ID: "primary", Summary: "Primary", Primary: true, Selected: true},
		},
		handler: func(q model.EventQuery) (model.EventPage, error) {
			if q.PageToken == "" {
				return model.EventPage{
					Events: []model.Event{
						{CalendarID: "primary", ID: "e1", Summary: "One", Status: model.Confirmed},
					},
					NextPageToken: "p2",
				}, nil
			}
			return model.EventPage{
				Events: []model.Event{
					{CalendarID: "primary", ID: "e2", Summary: "Two", Status: model.Confirmed},
				},
				NextSyncToken: "sync-1",
			}, nil
		},
	}

	engine := New(cache, source).WithNow(func() time.Time { return now })
	res, err := engine.Sync(context.Background())
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if !res.Full || res.Calendars != 1 || res.Events != 2 || res.Deleted != 0 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if !res.FinishedAt.Equal(now) {
		t.Fatalf("FinishedAt = %v, want %v", res.FinishedAt, now)
	}

	wantFrom := now.Add(-30 * 24 * time.Hour)
	wantTo := now.Add(180 * 24 * time.Hour)
	if len(source.queries) != 2 {
		t.Fatalf("len(queries) = %d, want 2", len(source.queries))
	}
	for i, q := range source.queries {
		if q.SyncToken != "" || !q.From.Equal(wantFrom) || !q.To.Equal(wantTo) {
			t.Fatalf("query[%d] = %+v, want window [%v, %v]", i, q, wantFrom, wantTo)
		}
	}
	if source.queries[0].PageToken != "" || source.queries[1].PageToken != "p2" {
		t.Fatalf("page tokens = (%q, %q), want (\"\", \"p2\")",
			source.queries[0].PageToken, source.queries[1].PageToken)
	}
	if len(cache.events) != 2 {
		t.Fatalf("cached events = %d, want 2", len(cache.events))
	}
	state := cache.syncStates["primary"]
	if state.Token != "sync-1" || !state.WindowFrom.Equal(wantFrom) || !state.WindowTo.Equal(wantTo) {
		t.Fatalf("sync state = %+v", state)
	}
}

func TestSyncIncrementalUpsertAndDelete(t *testing.T) {
	now := time.Date(2026, 6, 16, 9, 0, 0, 0, time.UTC)
	cache := newFakeCache()
	cache.events[eventKey("primary", "old")] = model.Event{
		CalendarID: "primary", ID: "old", Summary: "Old", Status: model.Confirmed,
	}
	cache.syncStates["primary"] = model.SyncState{
		CalendarID: "primary",
		Token:      "sync-1",
	}

	source := &fakeSource{
		calendars: []model.Calendar{
			{ID: "primary", Summary: "Primary", Primary: true, Selected: true},
		},
		handler: func(q model.EventQuery) (model.EventPage, error) {
			return model.EventPage{
				Events: []model.Event{
					{CalendarID: "primary", ID: "new", Summary: "New", Status: model.Confirmed},
					{CalendarID: "primary", ID: "old", Status: model.Cancelled},
				},
				NextSyncToken: "sync-2",
			}, nil
		},
	}

	engine := New(cache, source).WithNow(func() time.Time { return now })
	res, err := engine.Sync(context.Background())
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if res.Full || res.Events != 1 || res.Deleted != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if len(source.queries) != 1 {
		t.Fatalf("len(queries) = %d, want 1", len(source.queries))
	}
	q := source.queries[0]
	if q.SyncToken != "sync-1" || !q.From.IsZero() || !q.To.IsZero() {
		t.Fatalf("incremental query = %+v", q)
	}
	if _, exists := cache.events[eventKey("primary", "old")]; exists {
		t.Fatalf("cancelled event was not deleted")
	}
	if _, exists := cache.events[eventKey("primary", "new")]; !exists {
		t.Fatalf("new event was not upserted")
	}
	if cache.syncStates["primary"].Token != "sync-2" {
		t.Fatalf("sync token = %q, want %q", cache.syncStates["primary"].Token, "sync-2")
	}
}

func TestSync410Recovery(t *testing.T) {
	now := time.Date(2026, 6, 17, 8, 0, 0, 0, time.UTC)
	cache := newFakeCache()
	cache.syncStates["primary"] = model.SyncState{
		CalendarID: "primary",
		Token:      "expired-tok",
	}

	source := &fakeSource{
		calendars: []model.Calendar{
			{ID: "primary", Summary: "Primary", Primary: true, Selected: true},
		},
		handler: func(q model.EventQuery) (model.EventPage, error) {
			if q.SyncToken == "expired-tok" {
				return model.EventPage{}, model.ErrSyncTokenExpired
			}
			return model.EventPage{
				Events: []model.Event{
					{CalendarID: "primary", ID: "e1", Summary: "Recovered", Status: model.Confirmed},
				},
				NextSyncToken: "fresh-tok",
			}, nil
		},
	}

	engine := New(cache, source).WithNow(func() time.Time { return now })
	res, err := engine.Sync(context.Background())
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if !res.Full || res.Events != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if len(source.queries) != 2 {
		t.Fatalf("len(queries) = %d, want 2", len(source.queries))
	}
	if source.queries[0].SyncToken != "expired-tok" {
		t.Fatalf("first query token = %q, want expired-tok", source.queries[0].SyncToken)
	}
	if source.queries[1].SyncToken != "" || source.queries[1].From.IsZero() {
		t.Fatalf("fallback query = %+v, want full window", source.queries[1])
	}
	if len(cache.putHistory) < 2 || cache.putHistory[0].Token != "" {
		t.Fatalf("expected token clear before full sync, history = %+v", cache.putHistory)
	}
	if cache.syncStates["primary"].Token != "fresh-tok" {
		t.Fatalf("final token = %q, want fresh-tok", cache.syncStates["primary"].Token)
	}
}

func TestFullIgnoresExistingTokenAndSkipsUnselected(t *testing.T) {
	now := time.Date(2026, 6, 18, 10, 0, 0, 0, time.UTC)
	cache := newFakeCache()
	cache.syncStates["primary"] = model.SyncState{
		CalendarID: "primary",
		Token:      "existing-tok",
	}

	source := &fakeSource{
		calendars: []model.Calendar{
			{ID: "primary", Summary: "Primary", Primary: true, Selected: true},
			{ID: "holidays", Summary: "Holidays", Selected: false},
		},
		handler: func(q model.EventQuery) (model.EventPage, error) {
			return model.EventPage{
				Events: []model.Event{
					{CalendarID: q.CalendarID, ID: "e1", Summary: "Event", Status: model.Confirmed},
				},
				NextSyncToken: "full-tok",
			}, nil
		},
	}

	engine := New(cache, source).WithNow(func() time.Time { return now })
	res, err := engine.Full(context.Background())
	if err != nil {
		t.Fatalf("full sync: %v", err)
	}
	if !res.Full || res.Calendars != 2 || res.Events != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if len(source.queries) != 1 {
		t.Fatalf("len(queries) = %d, want 1 (unselected calendar should be skipped)",
			len(source.queries))
	}
	q := source.queries[0]
	if q.CalendarID != "primary" || q.SyncToken != "" || q.From.IsZero() || q.To.IsZero() {
		t.Fatalf("full query = %+v", q)
	}
	if cache.syncStates["primary"].Token != "full-tok" {
		t.Fatalf("final token = %q, want full-tok", cache.syncStates["primary"].Token)
	}
}

type fakeQueue struct {
	ops []model.PendingOp
}

func (q *fakeQueue) PendingOps(ctx context.Context) ([]model.PendingOp, error) {
	return append([]model.PendingOp(nil), q.ops...), nil
}

func (q *fakeQueue) DeletePendingOp(ctx context.Context, id int64) error {
	out := q.ops[:0]
	for _, op := range q.ops {
		if op.ID != id {
			out = append(out, op)
		}
	}
	q.ops = out
	return nil
}

func (q *fakeQueue) RemapPendingEventID(
	ctx context.Context,
	calendarID, oldID, newID string,
) error {
	for i := range q.ops {
		if q.ops[i].CalendarID == calendarID && q.ops[i].EventID == oldID {
			q.ops[i].EventID = newID
		}
	}
	return nil
}

type fakeWriter struct {
	inserted []model.Event
	patched  []model.Event
	deleted  []string
}

func (w *fakeWriter) Insert(ctx context.Context, ev model.Event) (model.Event, error) {
	w.inserted = append(w.inserted, ev)
	ev.ID = "srv-created-1"
	return ev, nil
}

func (w *fakeWriter) Patch(ctx context.Context, ev model.Event) (model.Event, error) {
	w.patched = append(w.patched, ev)
	return ev, nil
}

func (w *fakeWriter) Delete(ctx context.Context, calendarID, eventID string) error {
	w.deleted = append(w.deleted, calendarID+"/"+eventID)
	return nil
}

func TestSyncFlushesPendingQueueWithTempIDRemap(t *testing.T) {
	now := time.Date(2026, 6, 18, 10, 0, 0, 0, time.UTC)
	cache := newFakeCache()
	cache.events["primary/local-1"] = model.Event{
		CalendarID: "primary",
		ID:         "local-1",
		Summary:    "Draft",
		Status:     model.Confirmed,
	}
	queue := &fakeQueue{
		ops: []model.PendingOp{
			{
				ID:         1,
				Kind:       model.OpCreate,
				CalendarID: "primary",
				EventID:    "local-1",
				Event:      cache.events["primary/local-1"],
			},
			{
				ID:         2,
				Kind:       model.OpUpdate,
				CalendarID: "primary",
				EventID:    "local-1",
				Event: model.Event{
					CalendarID: "primary",
					ID:         "local-1",
					Summary:    "Draft v2",
					Status:     model.Confirmed,
				},
			},
			{
				ID:         3,
				Kind:       model.OpDelete,
				CalendarID: "primary",
				EventID:    "old-ev",
			},
		},
	}
	writer := &fakeWriter{}
	source := &fakeSource{
		calendars: []model.Calendar{
			{ID: "primary", Summary: "Primary", Primary: true, Selected: true},
		},
		handler: func(q model.EventQuery) (model.EventPage, error) {
			return model.EventPage{NextSyncToken: "tok-after-flush"}, nil
		},
	}

	engine := New(cache, source).WithNow(func() time.Time { return now }).WithQueue(queue, writer)
	res, err := engine.Sync(context.Background())
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if res.Flushed != 3 {
		t.Fatalf("flushed = %d, want 3", res.Flushed)
	}
	if len(queue.ops) != 0 {
		t.Fatalf("expected empty queue, got %d", len(queue.ops))
	}
	if len(writer.patched) != 1 || writer.patched[0].ID != "srv-created-1" {
		t.Fatalf("expected update to use remapped server ID, got %+v", writer.patched)
	}
	if len(writer.deleted) != 1 || writer.deleted[0] != "primary/old-ev" {
		t.Fatalf("unexpected deletes: %+v", writer.deleted)
	}
	if _, ok := cache.events["primary/local-1"]; ok {
		t.Fatal("expected temp event removed from cache")
	}
	if got := cache.events["primary/srv-created-1"]; got.Summary != "Draft v2" {
		t.Fatalf("expected reconciled server event Draft v2, got %+v", got)
	}
}
