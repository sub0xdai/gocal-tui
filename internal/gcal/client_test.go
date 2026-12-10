package gcal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
	"google.golang.org/api/option"
)

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	client, err := newWithOptions(
		context.Background(),
		option.WithEndpoint(srv.URL),
		option.WithHTTPClient(srv.Client()),
	)
	if err != nil {
		t.Fatalf("newWithOptions() error = %v", err)
	}
	return client
}

func TestCalendarsPagination(t *testing.T) {
	calls := 0
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/users/me/calendarList" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("pageToken") == "" {
			_, _ = w.Write([]byte(`{
				"nextPageToken": "page-2",
				"items": [{
					"id": "primary",
					"summary": "Personal",
					"description": "Main calendar",
					"timeZone": "America/New_York",
					"backgroundColor": "#123456",
					"primary": true,
					"selected": true
				}]
			}`))
			return
		}
		if r.URL.Query().Get("pageToken") != "page-2" {
			t.Fatalf("unexpected pageToken: %s", r.URL.Query().Get("pageToken"))
		}
		_, _ = w.Write([]byte(`{
			"items": [{
				"id": "work@example.com",
				"summary": "Work",
				"timeZone": "UTC",
				"selected": false
			}]
		}`))
	})

	cals, err := client.Calendars(context.Background())
	if err != nil {
		t.Fatalf("Calendars() error = %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
	if len(cals) != 2 {
		t.Fatalf("len(cals) = %d, want 2", len(cals))
	}
	if !cals[0].Primary || cals[0].ID != "primary" || cals[0].TimeZone != "America/New_York" {
		t.Fatalf("unexpected first calendar: %+v", cals[0])
	}
	if cals[1].ID != "work@example.com" || cals[1].Selected {
		t.Fatalf("unexpected second calendar: %+v", cals[1])
	}
}

func TestEventsFullSync(t *testing.T) {
	from := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)

	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("singleEvents") != "true" {
			t.Fatalf("singleEvents = %q, want true", q.Get("singleEvents"))
		}
		if q.Get("showDeleted") != "true" {
			t.Fatalf("showDeleted = %q, want true", q.Get("showDeleted"))
		}
		if q.Get("timeMin") != from.Format(time.RFC3339) {
			t.Fatalf("timeMin = %q, want %q", q.Get("timeMin"), from.Format(time.RFC3339))
		}
		if q.Get("timeMax") != to.Format(time.RFC3339) {
			t.Fatalf("timeMax = %q, want %q", q.Get("timeMax"), to.Format(time.RFC3339))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(fullSyncResponseJSON))
	})

	page, err := client.Events(context.Background(), model.EventQuery{
		CalendarID: "primary",
		From:       from,
		To:         to,
	})
	if err != nil {
		t.Fatalf("Events() error = %v", err)
	}
	if page.NextSyncToken != "sync-1" || len(page.Events) != 2 {
		t.Fatalf("unexpected page: token=%q count=%d", page.NextSyncToken, len(page.Events))
	}

	timed := page.Events[0]
	if timed.Kind != model.Timed || timed.MeetingLink != "https://meet.google.com/abc-def" {
		t.Fatalf("unexpected timed event: %+v", timed)
	}
	if timed.Organizer != "host@example.com" {
		t.Fatalf("Organizer = %q, want host@example.com", timed.Organizer)
	}

	allDay := page.Events[1]
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	wantStart := time.Date(2026, 6, 10, 0, 0, 0, 0, loc)
	if allDay.Kind != model.AllDay || !allDay.Start.Equal(wantStart) {
		t.Fatalf("unexpected all-day event: kind=%s start=%v", allDay.Kind, allDay.Start)
	}
	if allDay.MeetingLink != "https://zoom.us/j/12345" {
		t.Fatalf("MeetingLink = %q, want zoom link", allDay.MeetingLink)
	}
}

func TestEventsIncrementalSyncAndCancelled(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("syncToken") != "tok-123" {
			t.Fatalf("syncToken = %q, want tok-123", q.Get("syncToken"))
		}
		if q.Get("timeMin") != "" || q.Get("timeMax") != "" || q.Get("singleEvents") != "" {
			t.Fatalf("unexpected window params with syncToken: %v", q)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"nextSyncToken": "tok-124",
			"items": [{
				"id": "ev-cancelled",
				"status": "cancelled",
				"etag": "\"e1\"",
				"recurringEventId": "rec-1"
			}]
		}`))
	})

	page, err := client.Events(context.Background(), model.EventQuery{
		CalendarID: "primary",
		From:       time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
		To:         time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC),
		SyncToken:  "tok-123",
	})
	if err != nil {
		t.Fatalf("Events() error = %v", err)
	}
	if page.NextSyncToken != "tok-124" || len(page.Events) != 1 {
		t.Fatalf("unexpected page: %+v", page)
	}
	ev := page.Events[0]
	if ev.Status != model.Cancelled || ev.ID != "ev-cancelled" || ev.RecurringID != "rec-1" {
		t.Fatalf("unexpected cancelled event: %+v", ev)
	}
	if ev.CalendarID != "primary" || ev.ETag != `"e1"` {
		t.Fatalf("unexpected cancelled metadata: %+v", ev)
	}
}

func TestEvents410Gone(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusGone)
		_, _ = w.Write([]byte(`{"error":{"code":410,"message":"Sync token is no longer valid."}}`))
	})

	_, err := client.Events(context.Background(), model.EventQuery{
		CalendarID: "primary",
		SyncToken:  "expired-tok",
	})
	if !errors.Is(err, ErrSyncTokenExpired) {
		t.Fatalf("error = %v, want gcal.ErrSyncTokenExpired", err)
	}
	if !errors.Is(err, model.ErrSyncTokenExpired) {
		t.Fatalf("error = %v, want model.ErrSyncTokenExpired", err)
	}
}

func TestWriteOperations(t *testing.T) {
	var methods []string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/calendars/primary/events/quickAdd":
			if r.URL.Query().Get("text") != "Lunch tomorrow 12pm" {
				t.Fatalf("unexpected quickAdd text: %q", r.URL.Query().Get("text"))
			}
			_, _ = w.Write([]byte(singleEventJSON("ev-quick", "Lunch")))
		case r.Method == http.MethodPost && r.URL.Path == "/calendars/primary/events":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode insert body: %v", err)
			}
			if body["summary"] != "Standup" {
				t.Fatalf("insert summary = %v, want Standup", body["summary"])
			}
			_, _ = w.Write([]byte(singleEventJSON("ev-new", "Standup")))
		case r.Method == http.MethodPatch && r.URL.Path == "/calendars/primary/events/ev-new":
			_, _ = w.Write([]byte(singleEventJSON("ev-new", "Standup Updated")))
		case r.Method == http.MethodDelete && r.URL.Path == "/calendars/primary/events/ev-new":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	ctx := context.Background()
	quick, err := client.QuickAdd(ctx, "primary", "Lunch tomorrow 12pm")
	if err != nil || quick.ID != "ev-quick" {
		t.Fatalf("QuickAdd() = %+v, err = %v", quick, err)
	}

	ev := model.Event{
		CalendarID: "primary",
		Summary:    "Standup",
		Kind:       model.Timed,
		Start:      time.Date(2026, 6, 2, 9, 0, 0, 0, time.UTC),
		End:        time.Date(2026, 6, 2, 9, 30, 0, 0, time.UTC),
	}
	inserted, err := client.Insert(ctx, ev)
	if err != nil || inserted.ID != "ev-new" {
		t.Fatalf("Insert() = %+v, err = %v", inserted, err)
	}

	inserted.Summary = "Standup Updated"
	patched, err := client.Patch(ctx, inserted)
	if err != nil || patched.Summary != "Standup Updated" {
		t.Fatalf("Patch() = %+v, err = %v", patched, err)
	}

	if err := client.Delete(ctx, "primary", "ev-new"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if len(methods) != 4 {
		t.Fatalf("calls = %v, want 4", methods)
	}
}

func TestExtendedPropertiesPriorityAndTags(t *testing.T) {
	ev := model.Event{
		CalendarID: "primary",
		Summary:    "Ship",
		Kind:       model.Timed,
		Start:      time.Date(2026, 6, 2, 9, 0, 0, 0, time.UTC),
		End:        time.Date(2026, 6, 2, 10, 0, 0, 0, time.UTC),
		Priority:   model.PriorityHigh,
		Tags:       []string{"Work", "launch"},
	}
	wire, err := toCalendarEvent(ev)
	if err != nil {
		t.Fatalf("toCalendarEvent: %v", err)
	}
	if wire.ExtendedProperties == nil ||
		wire.ExtendedProperties.Private["gocal_priority"] != "1" ||
		wire.ExtendedProperties.Private["gocal_tags"] != "work,launch" {
		t.Fatalf("unexpected extended props: %+v", wire.ExtendedProperties)
	}
	wire.Id = "ev-ext"
	wire.Status = "confirmed"
	back, err := toModelEvent("primary", wire, time.UTC)
	if err != nil {
		t.Fatalf("toModelEvent: %v", err)
	}
	if back.Priority != model.PriorityHigh || len(back.Tags) != 2 || back.Tags[1] != "launch" {
		t.Fatalf("unexpected round-trip model event: %+v", back)
	}
}

func TestDeleteTreats404And410AsSuccess(t *testing.T) {
	for _, code := range []int{http.StatusNotFound, http.StatusGone} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_, _ = w.Write([]byte(`{"error":{"code":410,"message":"Resource has been deleted"}}`))
		}))
		client, err := newWithOptions(
			context.Background(),
			option.WithHTTPClient(srv.Client()),
			option.WithEndpoint(srv.URL),
		)
		if err != nil {
			srv.Close()
			t.Fatalf("new client: %v", err)
		}
		if err := client.Delete(context.Background(), "primary", "ev-gone"); err != nil {
			srv.Close()
			t.Fatalf("Delete() with status %d returned err = %v, want nil", code, err)
		}
		srv.Close()
	}
}

const fullSyncResponseJSON = `{
	"timeZone": "America/New_York",
	"nextSyncToken": "sync-1",
	"items": [
		{
			"id": "ev-timed",
			"summary": "Design Review",
			"status": "confirmed",
			"hangoutLink": "https://meet.google.com/abc-def",
			"organizer": {"email": "host@example.com"},
			"start": {"dateTime": "2026-06-05T14:00:00Z"},
			"end": {"dateTime": "2026-06-05T15:00:00Z"}
		},
		{
			"id": "ev-allday",
			"summary": "Offsite",
			"status": "tentative",
			"conferenceData": {
				"entryPoints": [
					{"entryPointType": "phone", "uri": "tel:+1234"},
					{"entryPointType": "video", "uri": "https://zoom.us/j/12345"}
				]
			},
			"start": {"date": "2026-06-10"},
			"end": {"date": "2026-06-11"}
		}
	]
}`

func singleEventJSON(id, summary string) string {
	return `{
		"id": "` + id + `",
		"summary": "` + summary + `",
		"status": "confirmed",
		"start": {"dateTime": "2026-06-02T09:00:00Z"},
		"end": {"dateTime": "2026-06-02T09:30:00Z"}
	}`
}
