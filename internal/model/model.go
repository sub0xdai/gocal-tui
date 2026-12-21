package model

import (
	"errors"
	"time"
)

var ErrSyncTokenExpired = errors.New("sync token expired")

const CalendarZettelkasten = "zettelkasten"

func IsLocalOnlyCalendar(calendarID string) bool {
	return calendarID == CalendarZettelkasten
}

type Kind string

const (
	Timed       Kind = "timed"
	AllDay      Kind = "all-day"
	Unscheduled Kind = "unscheduled"
)

type Status string

const (
	Confirmed Status = "confirmed"
	Tentative Status = "tentative"
	Cancelled Status = "cancelled"
)

type Priority int

const (
	PriorityNone Priority = 0
	PriorityHigh Priority = 1
	PriorityMed  Priority = 2
	PriorityLow  Priority = 3
)

func (p Priority) Label() string {
	switch p {
	case PriorityHigh:
		return "A"
	case PriorityMed:
		return "B"
	case PriorityLow:
		return "C"
	default:
		return ""
	}
}

type Calendar struct {
	ID              string
	Summary         string
	Description     string
	TimeZone        string
	BackgroundColor string
	Primary         bool
	Selected        bool
}

type Event struct {
	CalendarID  string
	ID          string
	Summary     string
	Description string
	Location    string
	Kind        Kind
	Start       time.Time
	End         time.Time
	Status      Status
	Priority    Priority
	Tags        []string
	Done        bool
	HTMLLink    string
	MeetingLink string
	Organizer   string
	ETag        string
	RecurringID string
	Recurrence  []string
}

func (e Event) IsRecurring() bool {
	return e.RecurringID != "" || len(e.Recurrence) > 0
}

func (e Event) SeriesID() string {
	if e.RecurringID != "" {
		return e.RecurringID
	}
	if len(e.Recurrence) > 0 {
		return e.ID
	}
	return ""
}

type EventPage struct {
	Events        []Event
	NextPageToken string
	NextSyncToken string
}

type EventQuery struct {
	CalendarID string
	From       time.Time
	To         time.Time
	SyncToken  string
	PageToken  string
}

type SyncState struct {
	CalendarID string
	Token      string
	WindowFrom time.Time
	WindowTo   time.Time
	SyncedAt   time.Time
}

type OpKind string

const (
	OpCreate OpKind = "create"
	OpUpdate OpKind = "update"
	OpDelete OpKind = "delete"
)

type PendingOp struct {
	ID         int64
	Kind       OpKind
	CalendarID string
	EventID    string
	Event      Event
	CreatedAt  time.Time
}
