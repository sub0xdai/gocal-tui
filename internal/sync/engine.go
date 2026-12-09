package sync

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
)

const (
	windowBefore = 30 * 24 * time.Hour
	windowAfter  = 180 * 24 * time.Hour
)

type Cache interface {
	Calendars(ctx context.Context) ([]model.Calendar, error)
	UpsertCalendars(ctx context.Context, calendars []model.Calendar) error
	UpsertEvents(ctx context.Context, events []model.Event) error
	DeleteEvent(ctx context.Context, calendarID, eventID string) error
	SyncState(ctx context.Context, calendarID string) (*model.SyncState, error)
	PutSyncState(ctx context.Context, state model.SyncState) error
}

type Source interface {
	Calendars(ctx context.Context) ([]model.Calendar, error)
	Events(ctx context.Context, query model.EventQuery) (model.EventPage, error)
}

type OpQueue interface {
	PendingOps(ctx context.Context) ([]model.PendingOp, error)
	DeletePendingOp(ctx context.Context, id int64) error
	RemapPendingEventID(ctx context.Context, calendarID, oldID, newID string) error
}

type Writer interface {
	Insert(ctx context.Context, event model.Event) (model.Event, error)
	Patch(ctx context.Context, event model.Event) (model.Event, error)
	Delete(ctx context.Context, calendarID, eventID string) error
}

type Result struct {
	Calendars  int
	Events     int
	Deleted    int
	Flushed    int
	Full       bool
	FinishedAt time.Time
}

type Engine struct {
	cache  Cache
	source Source
	queue  OpQueue
	writer Writer
	now    func() time.Time
}

func New(cache Cache, source Source) *Engine {
	return &Engine{cache: cache, source: source, now: time.Now}
}

func (e *Engine) WithNow(fn func() time.Time) *Engine {
	if fn != nil {
		e.now = fn
	}
	return e
}

func (e *Engine) WithQueue(queue OpQueue, writer Writer) *Engine {
	e.queue = queue
	e.writer = writer
	return e
}

func (e *Engine) Sync(ctx context.Context) (Result, error) {
	return e.run(ctx, false)
}

func (e *Engine) Full(ctx context.Context) (Result, error) {
	return e.run(ctx, true)
}

func (e *Engine) run(ctx context.Context, forceFull bool) (Result, error) {
	result := Result{}
	if err := e.flushPending(ctx, &result); err != nil {
		return result, err
	}

	calendars, err := e.source.Calendars(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("fetch calendars: %w", err)
	}
	if err := e.cache.UpsertCalendars(ctx, calendars); err != nil {
		return Result{}, fmt.Errorf("upsert calendars: %w", err)
	}

	result.Calendars = len(calendars)
	for _, cal := range calendars {
		if !cal.Selected {
			continue
		}
		if err := e.syncCalendar(ctx, cal.ID, forceFull, &result); err != nil {
			return Result{}, err
		}
	}
	result.FinishedAt = e.now()
	return result, nil
}

func (e *Engine) flushPending(ctx context.Context, result *Result) error {
	if e.queue == nil || e.writer == nil {
		return nil
	}
	ops, err := e.queue.PendingOps(ctx)
	if err != nil {
		return fmt.Errorf("read pending ops: %w", err)
	}
	remapped := make(map[string]string)
	for _, op := range ops {
		if err := e.applyPendingOp(ctx, op, remapped); err != nil {
			return err
		}
		if err := e.queue.DeletePendingOp(ctx, op.ID); err != nil {
			return fmt.Errorf("delete pending op %d: %w", op.ID, err)
		}
		result.Flushed++
	}
	return nil
}

func (e *Engine) applyPendingOp(
	ctx context.Context,
	op model.PendingOp,
	remapped map[string]string,
) error {
	evID := op.EventID
	if mapped, ok := remapped[op.CalendarID+"/"+evID]; ok {
		evID = mapped
	}
	ev := op.Event
	ev.ID = evID

	switch op.Kind {
	case model.OpCreate:
		created, err := e.writer.Insert(ctx, ev)
		if err != nil {
			return fmt.Errorf("flush create %s: %w", op.EventID, err)
		}
		_ = e.cache.DeleteEvent(ctx, op.CalendarID, op.EventID)
		if err := e.cache.UpsertEvents(ctx, []model.Event{created}); err != nil {
			return fmt.Errorf("reconcile created event: %w", err)
		}
		_ = e.queue.RemapPendingEventID(ctx, op.CalendarID, op.EventID, created.ID)
		remapped[op.CalendarID+"/"+op.EventID] = created.ID
	case model.OpUpdate:
		saved, err := e.writer.Patch(ctx, ev)
		if err != nil {
			return fmt.Errorf("flush update %s: %w", evID, err)
		}
		if err := e.cache.UpsertEvents(ctx, []model.Event{saved}); err != nil {
			return fmt.Errorf("reconcile updated event: %w", err)
		}
	case model.OpDelete:
		if err := e.writer.Delete(ctx, op.CalendarID, evID); err != nil {
			return fmt.Errorf("flush delete %s: %w", evID, err)
		}
	}
	return nil
}

func (e *Engine) syncCalendar(
	ctx context.Context,
	calendarID string,
	forceFull bool,
	result *Result,
) error {
	now := e.now()
	windowFrom := now.Add(-windowBefore)
	windowTo := now.Add(windowAfter)

	if !forceFull {
		state, err := e.cache.SyncState(ctx, calendarID)
		if err != nil {
			return fmt.Errorf("read sync state %s: %w", calendarID, err)
		}
		if state != nil && state.Token != "" {
			query := model.EventQuery{
				CalendarID: calendarID,
				SyncToken:  state.Token,
			}
			err := e.fetchPages(ctx, query, windowFrom, windowTo, now, result)
			if err == nil {
				return nil
			}
			if !errors.Is(err, model.ErrSyncTokenExpired) {
				return err
			}
			cleared := model.SyncState{
				CalendarID: calendarID,
				Token:      "",
				WindowFrom: windowFrom,
				WindowTo:   windowTo,
				SyncedAt:   now,
			}
			if err := e.cache.PutSyncState(ctx, cleared); err != nil {
				return fmt.Errorf("clear sync state %s: %w", calendarID, err)
			}
		}
	}

	result.Full = true
	query := model.EventQuery{
		CalendarID: calendarID,
		From:       windowFrom,
		To:         windowTo,
	}
	return e.fetchPages(ctx, query, windowFrom, windowTo, now, result)
}

func (e *Engine) fetchPages(
	ctx context.Context,
	query model.EventQuery,
	windowFrom, windowTo, now time.Time,
	result *Result,
) error {
	for {
		page, err := e.source.Events(ctx, query)
		if err != nil {
			return fmt.Errorf("fetch events %s: %w", query.CalendarID, err)
		}
		if err := e.applyPage(ctx, query.CalendarID, page, result); err != nil {
			return err
		}
		if page.NextSyncToken != "" {
			state := model.SyncState{
				CalendarID: query.CalendarID,
				Token:      page.NextSyncToken,
				WindowFrom: windowFrom,
				WindowTo:   windowTo,
				SyncedAt:   now,
			}
			if err := e.cache.PutSyncState(ctx, state); err != nil {
				return fmt.Errorf("put sync state %s: %w", query.CalendarID, err)
			}
		}
		if page.NextPageToken == "" {
			return nil
		}
		query.PageToken = page.NextPageToken
	}
}

func (e *Engine) applyPage(
	ctx context.Context,
	calendarID string,
	page model.EventPage,
	result *Result,
) error {
	active := make([]model.Event, 0, len(page.Events))
	for _, ev := range page.Events {
		if ev.Status == model.Cancelled {
			if err := e.cache.DeleteEvent(ctx, calendarID, ev.ID); err != nil {
				return fmt.Errorf("delete event %s/%s: %w", calendarID, ev.ID, err)
			}
			result.Deleted++
			continue
		}
		active = append(active, ev)
	}
	if len(active) > 0 {
		if err := e.cache.UpsertEvents(ctx, active); err != nil {
			return fmt.Errorf("upsert events %s: %w", calendarID, err)
		}
		result.Events += len(active)
	}
	return nil
}
