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
