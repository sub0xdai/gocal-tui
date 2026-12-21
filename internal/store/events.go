package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
)

const selectEventsRangeSQL = `
SELECT
	e.calendar_id, e.id, e.summary, e.description, e.location,
	e.kind, e.start_at, e.end_at, e.status,
	e.priority, e.tags, e.done,
	e.html_link, e.meeting_link, e.organizer, e.etag, e.recurring_id, e.recurrence
FROM events e
JOIN calendars c ON c.id = e.calendar_id
WHERE c.is_selected = 1
  AND e.status != 'cancelled'
  AND e.kind != 'unscheduled'
  AND e.end_at > ?
  AND e.start_at < ?
ORDER BY e.start_at ASC, e.end_at ASC, e.id ASC
`

const selectUnscheduledSQL = `
SELECT
	e.calendar_id, e.id, e.summary, e.description, e.location,
	e.kind, e.start_at, e.end_at, e.status,
	e.priority, e.tags, e.done,
	e.html_link, e.meeting_link, e.organizer, e.etag, e.recurring_id, e.recurrence
FROM events e
JOIN calendars c ON c.id = e.calendar_id
WHERE c.is_selected = 1
  AND e.status != 'cancelled'
  AND e.kind = 'unscheduled'
  AND (? = 1 OR e.done = 0)
ORDER BY
	e.done ASC,
	CASE WHEN e.priority = 0 THEN 9 ELSE e.priority END ASC,
	e.id ASC
`

const selectEventSQL = `
SELECT
	calendar_id, id, summary, description, location,
	kind, start_at, end_at, status,
	priority, tags, done,
	html_link, meeting_link, organizer, etag, recurring_id, recurrence
FROM events
WHERE calendar_id = ? AND id = ?
`

const selectEventByIDSQL = `
SELECT
	calendar_id, id, summary, description, location,
	kind, start_at, end_at, status,
	priority, tags, done,
	html_link, meeting_link, organizer, etag, recurring_id, recurrence
FROM events
WHERE id = ?
LIMIT 2
`

const upsertEventSQL = `
INSERT INTO events (
	calendar_id, id, summary, description, location,
	kind, start_at, end_at, status,
	priority, tags, done,
	html_link, meeting_link, organizer, etag, recurring_id, recurrence
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(calendar_id, id) DO UPDATE SET
	summary = excluded.summary,
	description = excluded.description,
	location = excluded.location,
	kind = excluded.kind,
	start_at = excluded.start_at,
	end_at = excluded.end_at,
	status = excluded.status,
	priority = excluded.priority,
	tags = excluded.tags,
	html_link = excluded.html_link,
	meeting_link = excluded.meeting_link,
	organizer = excluded.organizer,
	etag = excluded.etag,
	recurring_id = excluded.recurring_id,
	recurrence = excluded.recurrence
`

const setEventDoneSQL = `UPDATE events SET done = ? WHERE calendar_id = ? AND id = ?`

const deleteEventSQL = `DELETE FROM events WHERE calendar_id = ? AND (id = ? OR recurring_id = ?)`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanEvent(scanner rowScanner) (model.Event, error) {
	var ev model.Event
	var kind, status, rawTags, rawRecurrence string
	var startAt, endAt int64
	var priority, done int
	err := scanner.Scan(
		&ev.CalendarID,
		&ev.ID,
		&ev.Summary,
		&ev.Description,
		&ev.Location,
		&kind,
		&startAt,
		&endAt,
		&status,
		&priority,
		&rawTags,
		&done,
		&ev.HTMLLink,
		&ev.MeetingLink,
		&ev.Organizer,
		&ev.ETag,
		&ev.RecurringID,
		&rawRecurrence,
	)
	if err != nil {
		return model.Event{}, err
	}
	ev.Kind = model.Kind(kind)
	ev.Status = model.Status(status)
	ev.Priority = model.Priority(priority)
	ev.Tags = splitTags(rawTags)
	ev.Recurrence = splitRecurrence(rawRecurrence)
	ev.Done = done != 0
	if ev.Kind != model.Unscheduled {
		ev.Start = time.Unix(startAt, 0).UTC()
		ev.End = time.Unix(endAt, 0).UTC()
	}
	return ev, nil
}

func splitRecurrence(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, "\n")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func joinRecurrence(rules []string) string {
	if len(rules) == 0 {
		return ""
	}
	clean := make([]string, 0, len(rules))
	for _, r := range rules {
		if s := strings.TrimSpace(r); s != "" {
			clean = append(clean, s)
		}
	}
	return strings.Join(clean, "\n")
}

func splitTags(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func joinTags(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	clean := make([]string, 0, len(tags))
	for _, t := range tags {
		if s := strings.TrimSpace(strings.ToLower(t)); s != "" {
			clean = append(clean, s)
		}
	}
	return strings.Join(clean, ",")
}

func (s *Store) Events(ctx context.Context, from, to time.Time) ([]model.Event, error) {
	rows, err := s.db.QueryContext(ctx, selectEventsRangeSQL, from.Unix(), to.Unix())
	if err != nil {
		return nil, fmt.Errorf("query events: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var events []model.Event
	for rows.Next() {
		ev, err := scanEvent(rows)
		if err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		events = append(events, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate events: %w", err)
	}
	return events, nil
}

func (s *Store) UnscheduledEvents(ctx context.Context, includeDone bool) ([]model.Event, error) {
	inc := 0
	if includeDone {
		inc = 1
	}
	rows, err := s.db.QueryContext(ctx, selectUnscheduledSQL, inc)
	if err != nil {
		return nil, fmt.Errorf("query unscheduled events: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var events []model.Event
	for rows.Next() {
		ev, err := scanEvent(rows)
		if err != nil {
			return nil, fmt.Errorf("scan unscheduled event: %w", err)
		}
		events = append(events, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate unscheduled events: %w", err)
	}
	return events, nil
}

func (s *Store) Event(ctx context.Context, calendarID, eventID string) (model.Event, error) {
	row := s.db.QueryRowContext(ctx, selectEventSQL, calendarID, eventID)
	ev, err := scanEvent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Event{}, ErrNotFound
	}
	if err != nil {
		return model.Event{}, fmt.Errorf("query event %s/%s: %w", calendarID, eventID, err)
	}
	return ev, nil
}

func (s *Store) EventByID(ctx context.Context, eventID string) (model.Event, error) {
	rows, err := s.db.QueryContext(ctx, selectEventByIDSQL, eventID)
	if err != nil {
		return model.Event{}, fmt.Errorf("query event %s: %w", eventID, err)
	}
	defer func() { _ = rows.Close() }()

	var found []model.Event
	for rows.Next() {
		ev, scanErr := scanEvent(rows)
		if scanErr != nil {
			return model.Event{}, fmt.Errorf("scan event %s: %w", eventID, scanErr)
		}
		found = append(found, ev)
	}
	if err := rows.Err(); err != nil {
		return model.Event{}, fmt.Errorf("iterate event %s: %w", eventID, err)
	}
	if len(found) == 0 {
		return model.Event{}, ErrNotFound
	}
	if len(found) > 1 {
		return model.Event{}, ErrAmbiguousEvent
	}
	return found[0], nil
}

func (s *Store) UpsertEvents(ctx context.Context, events []model.Event) error {
	if len(events) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin event upsert: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, upsertEventSQL)
	if err != nil {
		return fmt.Errorf("prepare event upsert: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	for _, ev := range events {
		var startUnix, endUnix int64
		if ev.Kind != model.Unscheduled {
			startUnix = ev.Start.Unix()
			endUnix = ev.End.Unix()
		}
		doneInt := 0
		if ev.Done {
			doneInt = 1
		}
		_, err := stmt.ExecContext(
			ctx,
			ev.CalendarID,
			ev.ID,
			ev.Summary,
			ev.Description,
			ev.Location,
			string(ev.Kind),
			startUnix,
			endUnix,
			string(ev.Status),
			int(ev.Priority),
			joinTags(ev.Tags),
			doneInt,
			ev.HTMLLink,
			ev.MeetingLink,
			ev.Organizer,
			ev.ETag,
			ev.RecurringID,
			joinRecurrence(ev.Recurrence),
		)
		if err != nil {
			return fmt.Errorf("upsert event %s/%s: %w", ev.CalendarID, ev.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit event upsert: %w", err)
	}
	return nil
}

func (s *Store) SetEventDone(ctx context.Context, calendarID, eventID string, done bool) error {
	v := 0
	if done {
		v = 1
	}
	res, err := s.db.ExecContext(ctx, setEventDoneSQL, v, calendarID, eventID)
	if err != nil {
		return fmt.Errorf("set event done %s/%s: %w", calendarID, eventID, err)
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteEvent(ctx context.Context, calendarID, eventID string) error {
	if _, err := s.db.ExecContext(ctx, deleteEventSQL, calendarID, eventID, eventID); err != nil {
		return fmt.Errorf("delete event %s/%s: %w", calendarID, eventID, err)
	}
	return nil
}
