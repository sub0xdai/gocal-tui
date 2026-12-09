package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
)

const selectSyncStateSQL = `
SELECT calendar_id, sync_token, window_from, window_to, synced_at
FROM sync_state
WHERE calendar_id = ?
`

const upsertSyncStateSQL = `
INSERT INTO sync_state (
	calendar_id, sync_token, window_from, window_to, synced_at
) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(calendar_id) DO UPDATE SET
	sync_token = excluded.sync_token,
	window_from = excluded.window_from,
	window_to = excluded.window_to,
	synced_at = excluded.synced_at
`

func (s *Store) SyncState(ctx context.Context, calendarID string) (*model.SyncState, error) {
	var state model.SyncState
	var windowFrom, windowTo, syncedAt int64
	row := s.db.QueryRowContext(ctx, selectSyncStateSQL, calendarID)
	err := row.Scan(&state.CalendarID, &state.Token, &windowFrom, &windowTo, &syncedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query sync state %s: %w", calendarID, err)
	}
	state.WindowFrom = time.Unix(windowFrom, 0).UTC()
	state.WindowTo = time.Unix(windowTo, 0).UTC()
	state.SyncedAt = time.Unix(syncedAt, 0).UTC()
	return &state, nil
}

func (s *Store) PutSyncState(ctx context.Context, state model.SyncState) error {
	_, err := s.db.ExecContext(
		ctx,
		upsertSyncStateSQL,
		state.CalendarID,
		state.Token,
		state.WindowFrom.Unix(),
		state.WindowTo.Unix(),
		state.SyncedAt.Unix(),
	)
	if err != nil {
		return fmt.Errorf("put sync state %s: %w", state.CalendarID, err)
	}
	return nil
}
