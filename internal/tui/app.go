package tui

import (
	"context"
	"errors"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
	"github.com/sub0xdai/gocal-tui/internal/sync"
)

var ErrNotImplemented = errors.New("tui: not implemented")

type Cache interface {
	Calendars(ctx context.Context) ([]model.Calendar, error)
	Events(ctx context.Context, from, to time.Time) ([]model.Event, error)
}

type Syncer interface {
	Sync(ctx context.Context) (sync.Result, error)
	Full(ctx context.Context) (sync.Result, error)
}

func Run(ctx context.Context, cache Cache, syncer Syncer) error {
	return ErrNotImplemented
}
