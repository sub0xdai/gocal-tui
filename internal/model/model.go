package model

import (
	"errors"
	"time"
)

var ErrSyncTokenExpired = errors.New("sync token expired")

type Kind string

const (
	Timed  Kind = "timed"
	AllDay Kind = "all-day"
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
		return "P1"
	case PriorityMed:
		return "P2"
	case PriorityLow:
		return "P3"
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
	HTMLLink    string
	MeetingLink string
	Organizer   string
	ETag        string
	RecurringID string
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

type Task struct {
	Line     int
	Raw      string
	Text     string
	Done     bool
	Priority string
	Due      string
	Projects []string
	Contexts []string
}
