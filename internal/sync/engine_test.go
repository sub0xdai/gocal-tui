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
