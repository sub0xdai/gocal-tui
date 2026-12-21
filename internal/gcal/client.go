package gcal

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
	"google.golang.org/api/calendar/v3"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
)

const dateLayout = "2006-01-02"

var (
	ErrSyncTokenExpired = model.ErrSyncTokenExpired
	ErrInvalidEvent     = errors.New("gcal: invalid event")
	ErrAPI              = errors.New("gcal: api error")
)

type Client struct {
	svc *calendar.Service
}

func New(ctx context.Context, httpClient *http.Client) (*Client, error) {
	if httpClient == nil {
		return nil, fmt.Errorf("%w: nil http client", ErrAPI)
	}
	return newWithOptions(ctx, option.WithHTTPClient(httpClient))
}

func newWithOptions(ctx context.Context, opts ...option.ClientOption) (*Client, error) {
	svc, err := calendar.NewService(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrAPI, err)
	}
	return &Client{svc: svc}, nil
}

func (c *Client) Calendars(ctx context.Context) ([]model.Calendar, error) {
	var out []model.Calendar
	pageToken := ""
	for {
		call := c.svc.CalendarList.List().Context(ctx)
		if pageToken != "" {
			call = call.PageToken(pageToken)
		}
		resp, err := call.Do()
		if err != nil {
			return nil, wrapAPIError("calendar list", err)
		}
		for _, item := range resp.Items {
			out = append(out, toModelCalendar(item))
		}
		if resp.NextPageToken == "" {
			break
		}
		pageToken = resp.NextPageToken
	}
	return out, nil
}

func (c *Client) Events(ctx context.Context, query model.EventQuery) (model.EventPage, error) {
	if query.CalendarID == "" {
		return model.EventPage{}, fmt.Errorf("%w: missing calendar id", ErrInvalidEvent)
	}
	call := c.svc.Events.List(query.CalendarID).Context(ctx)
	if query.PageToken != "" {
		call = call.PageToken(query.PageToken)
	}
	if query.SyncToken != "" {
		call = call.SyncToken(query.SyncToken)
	} else {
		call = call.SingleEvents(true).ShowDeleted(true)
		if !query.From.IsZero() {
			call = call.TimeMin(query.From.Format(time.RFC3339))
		}
		if !query.To.IsZero() {
			call = call.TimeMax(query.To.Format(time.RFC3339))
		}
	}

	resp, err := call.Do()
	if err != nil {
		var apiErr *googleapi.Error
		if errors.As(err, &apiErr) && apiErr.Code == http.StatusGone {
			return model.EventPage{}, fmt.Errorf("events list: %w", ErrSyncTokenExpired)
		}
		return model.EventPage{}, wrapAPIError("events list", err)
	}

	loc := loadLocation(resp.TimeZone)
	events := make([]model.Event, 0, len(resp.Items))
	for _, item := range resp.Items {
		ev, err := toModelEvent(query.CalendarID, item, loc)
		if err != nil {
			return model.EventPage{}, err
		}
		events = append(events, ev)
	}
	return model.EventPage{
		Events:        events,
		NextPageToken: resp.NextPageToken,
		NextSyncToken: resp.NextSyncToken,
	}, nil
}

func (c *Client) QuickAdd(ctx context.Context, calendarID, text string) (model.Event, error) {
	if calendarID == "" || text == "" {
		return model.Event{}, fmt.Errorf("%w: calendar id and text required", ErrInvalidEvent)
	}
	item, err := c.svc.Events.QuickAdd(calendarID, text).Context(ctx).Do()
	if err != nil {
		return model.Event{}, wrapAPIError("events quickAdd", err)
	}
	return toModelEvent(calendarID, item, time.UTC)
}

func (c *Client) Insert(ctx context.Context, event model.Event) (model.Event, error) {
	if event.CalendarID == "" {
		return model.Event{}, fmt.Errorf("%w: missing calendar id", ErrInvalidEvent)
	}
	payload, err := toCalendarEvent(event)
	if err != nil {
		return model.Event{}, err
	}
	item, err := c.svc.Events.Insert(event.CalendarID, payload).Context(ctx).Do()
	if err != nil {
		return model.Event{}, wrapAPIError("events insert", err)
	}
	return toModelEvent(event.CalendarID, item, time.UTC)
}

func (c *Client) Patch(ctx context.Context, event model.Event) (model.Event, error) {
	if event.CalendarID == "" || event.ID == "" {
		return model.Event{}, fmt.Errorf("%w: calendar id and event id required", ErrInvalidEvent)
	}
	payload, err := toCalendarEvent(event)
	if err != nil {
		return model.Event{}, err
	}
	item, err := c.svc.Events.Patch(event.CalendarID, event.ID, payload).Context(ctx).Do()
	if err != nil {
		return model.Event{}, wrapAPIError("events patch", err)
	}
	return toModelEvent(event.CalendarID, item, time.UTC)
}

func (c *Client) Delete(ctx context.Context, calendarID, eventID string) error {
	if calendarID == "" || eventID == "" {
		return fmt.Errorf("%w: calendar id and event id required", ErrInvalidEvent)
	}
	if err := c.svc.Events.Delete(calendarID, eventID).Context(ctx).Do(); err != nil {
		var apiErr *googleapi.Error
		if errors.As(err, &apiErr) &&
			(apiErr.Code == http.StatusGone || apiErr.Code == http.StatusNotFound) {
			return nil
		}
		return wrapAPIError("events delete", err)
	}
	return nil
}

func toModelCalendar(item *calendar.CalendarListEntry) model.Calendar {
	if item == nil {
		return model.Calendar{}
	}
	return model.Calendar{
		ID:              item.Id,
		Summary:         item.Summary,
		Description:     item.Description,
		TimeZone:        item.TimeZone,
		BackgroundColor: item.BackgroundColor,
		Primary:         item.Primary,
		Selected:        item.Selected,
	}
}

func toModelEvent(
	calendarID string,
	item *calendar.Event,
	loc *time.Location,
) (model.Event, error) {
	if item == nil {
		return model.Event{}, fmt.Errorf("%w: nil event", ErrInvalidEvent)
	}
	ev := model.Event{
		CalendarID:  calendarID,
		ID:          item.Id,
		Summary:     item.Summary,
		Description: item.Description,
		Location:    item.Location,
		Status:      parseStatus(item.Status),
		HTMLLink:    item.HtmlLink,
		MeetingLink: extractMeetingLink(item),
		ETag:        item.Etag,
		RecurringID: item.RecurringEventId,
		Recurrence:  append([]string(nil), item.Recurrence...),
	}
	if item.Organizer != nil {
		ev.Organizer = item.Organizer.Email
	}
	applyExtendedProps(&ev, item.ExtendedProperties)
	if ev.Status == model.Cancelled {
		return ev, nil
	}
	kind, start, end, err := parseEventBounds(item.Start, item.End, loc)
	if err != nil {
		return model.Event{}, err
	}
	ev.Kind = kind
	ev.Start = start
	ev.End = end
	return ev, nil
}

func parseEventBounds(
	startDT, endDT *calendar.EventDateTime,
	loc *time.Location,
) (model.Kind, time.Time, time.Time, error) {
	if startDT == nil || endDT == nil {
		return "", time.Time{}, time.Time{}, fmt.Errorf("%w: missing start or end", ErrInvalidEvent)
	}
	if startDT.Date != "" {
		start, err := time.ParseInLocation(dateLayout, startDT.Date, loc)
		if err != nil {
			return "", time.Time{}, time.Time{}, fmt.Errorf("%w: %w", ErrInvalidEvent, err)
		}
		end, err := time.ParseInLocation(dateLayout, endDT.Date, loc)
		if err != nil {
			return "", time.Time{}, time.Time{}, fmt.Errorf("%w: %w", ErrInvalidEvent, err)
		}
		return model.AllDay, start, end, nil
	}
	if startDT.DateTime != "" {
		start, err := time.Parse(time.RFC3339, startDT.DateTime)
		if err != nil {
			return "", time.Time{}, time.Time{}, fmt.Errorf("%w: %w", ErrInvalidEvent, err)
		}
		end, err := time.Parse(time.RFC3339, endDT.DateTime)
		if err != nil {
			return "", time.Time{}, time.Time{}, fmt.Errorf("%w: %w", ErrInvalidEvent, err)
		}
		return model.Timed, start, end, nil
	}
	return "", time.Time{}, time.Time{}, fmt.Errorf("%w: empty start time", ErrInvalidEvent)
}

func toCalendarEvent(event model.Event) (*calendar.Event, error) {
	if event.Start.IsZero() || event.End.IsZero() {
		return nil, fmt.Errorf("%w: start and end required", ErrInvalidEvent)
	}
	out := &calendar.Event{
		Summary:     event.Summary,
		Description: event.Description,
		Location:    event.Location,
	}
	if len(event.Recurrence) > 0 {
		out.Recurrence = append([]string(nil), event.Recurrence...)
	}
	if props := buildExtendedProps(event); props != nil {
		out.ExtendedProperties = props
	}
	if event.Kind == model.AllDay {
		out.Start = &calendar.EventDateTime{Date: event.Start.Format(dateLayout)}
		out.End = &calendar.EventDateTime{Date: event.End.Format(dateLayout)}
		return out, nil
	}
	out.Start = &calendar.EventDateTime{DateTime: event.Start.Format(time.RFC3339)}
	out.End = &calendar.EventDateTime{DateTime: event.End.Format(time.RFC3339)}
	return out, nil
}

func parseStatus(raw string) model.Status {
	switch raw {
	case "cancelled":
		return model.Cancelled
	case "tentative":
		return model.Tentative
	default:
		return model.Confirmed
	}
}

func extractMeetingLink(item *calendar.Event) string {
	if item.HangoutLink != "" {
		return item.HangoutLink
	}
	if item.ConferenceData == nil {
		return ""
	}
	for _, ep := range item.ConferenceData.EntryPoints {
		if ep != nil && ep.EntryPointType == "video" && ep.Uri != "" {
			return ep.Uri
		}
	}
	return ""
}

func loadLocation(tz string) *time.Location {
	if tz == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.UTC
	}
	return loc
}

func wrapAPIError(op string, err error) error {
	return fmt.Errorf("%s: %w: %w", op, ErrAPI, err)
}

func applyExtendedProps(ev *model.Event, props *calendar.EventExtendedProperties) {
	if props == nil || len(props.Private) == 0 {
		return
	}
	if raw := strings.TrimSpace(props.Private["gocal_priority"]); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 1 && n <= 3 {
			ev.Priority = model.Priority(n)
		}
	}
	if raw := strings.TrimSpace(props.Private["gocal_tags"]); raw != "" {
		parts := strings.Split(raw, ",")
		tags := make([]string, 0, len(parts))
		for _, p := range parts {
			if t := strings.TrimSpace(strings.ToLower(p)); t != "" {
				tags = append(tags, t)
			}
		}
		ev.Tags = tags
	}
}

func buildExtendedProps(ev model.Event) *calendar.EventExtendedProperties {
	if ev.Priority == model.PriorityNone && len(ev.Tags) == 0 {
		return nil
	}
	priv := make(map[string]string, 2)
	if ev.Priority >= model.PriorityHigh && ev.Priority <= model.PriorityLow {
		priv["gocal_priority"] = strconv.Itoa(int(ev.Priority))
	}
	if len(ev.Tags) > 0 {
		clean := make([]string, 0, len(ev.Tags))
		for _, t := range ev.Tags {
			if s := strings.TrimSpace(strings.ToLower(t)); s != "" {
				clean = append(clean, s)
			}
		}
		if len(clean) > 0 {
			priv["gocal_tags"] = strings.Join(clean, ",")
		}
	}
	if len(priv) == 0 {
		return nil
	}
	return &calendar.EventExtendedProperties{Private: priv}
}
