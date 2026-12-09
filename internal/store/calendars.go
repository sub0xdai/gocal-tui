package store

import (
	"context"
	"fmt"

	"github.com/sub0xdai/gocal-tui/internal/model"
)

const selectCalendarsSQL = `
SELECT id, summary, description, time_zone, background_color, is_primary, is_selected
FROM calendars
ORDER BY is_primary DESC, summary ASC, id ASC
`

const upsertCalendarSQL = `
INSERT INTO calendars (
	id, summary, description, time_zone, background_color, is_primary, is_selected
) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	summary = excluded.summary,
	description = excluded.description,
	time_zone = excluded.time_zone,
	background_color = excluded.background_color,
	is_primary = excluded.is_primary,
	is_selected = excluded.is_selected
`

func (s *Store) Calendars(ctx context.Context) ([]model.Calendar, error) {
	rows, err := s.db.QueryContext(ctx, selectCalendarsSQL)
	if err != nil {
		return nil, fmt.Errorf("query calendars: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var calendars []model.Calendar
	for rows.Next() {
		var cal model.Calendar
		var isPrimary, isSelected int
		err := rows.Scan(
			&cal.ID,
			&cal.Summary,
			&cal.Description,
			&cal.TimeZone,
			&cal.BackgroundColor,
			&isPrimary,
			&isSelected,
		)
		if err != nil {
			return nil, fmt.Errorf("scan calendar: %w", err)
		}
		cal.Primary = isPrimary != 0
		cal.Selected = isSelected != 0
		calendars = append(calendars, cal)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate calendars: %w", err)
	}
	return calendars, nil
}

func (s *Store) UpsertCalendars(ctx context.Context, calendars []model.Calendar) error {
	if len(calendars) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin calendar upsert: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, upsertCalendarSQL)
	if err != nil {
		return fmt.Errorf("prepare calendar upsert: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	for _, cal := range calendars {
		_, err := stmt.ExecContext(
			ctx,
			cal.ID,
			cal.Summary,
			cal.Description,
			cal.TimeZone,
			cal.BackgroundColor,
			boolToInt(cal.Primary),
			boolToInt(cal.Selected),
		)
		if err != nil {
			return fmt.Errorf("upsert calendar %s: %w", cal.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit calendar upsert: %w", err)
	}
	return nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
