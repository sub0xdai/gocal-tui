package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
)

func (s *Store) EnqueueOp(ctx context.Context, op model.PendingOp) (int64, error) {
	payload, err := json.Marshal(op.Event)
	if err != nil {
		return 0, fmt.Errorf("encode pending op: %w", err)
	}
	createdAt := op.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin pending op tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	id, handled, err := coalescePendingOp(ctx, tx, op, string(payload))
	if err != nil {
		return 0, err
	}
	if !handled {
		const insertQ = `
			INSERT INTO pending_ops (kind, calendar_id, event_id, payload, created_at)
			VALUES (?, ?, ?, ?, ?)`
		res, err := tx.ExecContext(
			ctx,
			insertQ,
			string(op.Kind),
			op.CalendarID,
			op.EventID,
			string(payload),
			createdAt.Unix(),
		)
		if err != nil {
			return 0, fmt.Errorf("enqueue pending op: %w", err)
		}
		id, err = res.LastInsertId()
		if err != nil {
			return 0, fmt.Errorf("pending op id: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit pending op: %w", err)
	}
	return id, nil
}

func coalescePendingOp(
	ctx context.Context,
	tx *sql.Tx,
	op model.PendingOp,
	payload string,
) (int64, bool, error) {
	if op.Kind == model.OpDelete {
		hasCreate, err := hasPendingKind(ctx, tx, op.CalendarID, op.EventID, model.OpCreate)
		if err != nil {
			return 0, false, err
		}
		if hasCreate || strings.HasPrefix(op.EventID, "local-") {
			const delQ = `DELETE FROM pending_ops WHERE calendar_id = ? AND event_id = ?`
			if _, err := tx.ExecContext(ctx, delQ, op.CalendarID, op.EventID); err != nil {
				return 0, false, fmt.Errorf("cancel local pending ops: %w", err)
			}
			return 0, true, nil
		}
		return 0, false, nil
	}
	if op.Kind == model.OpUpdate {
		existingID, ok, err := findPendingOp(ctx, tx, op.CalendarID, op.EventID)
		if err != nil || !ok {
			return 0, false, err
		}
		const updQ = `UPDATE pending_ops SET payload = ? WHERE id = ?`
		if _, err := tx.ExecContext(ctx, updQ, payload, existingID); err != nil {
			return 0, false, fmt.Errorf("coalesce pending update: %w", err)
		}
		return existingID, true, nil
	}
	return 0, false, nil
}

func hasPendingKind(
	ctx context.Context,
	tx *sql.Tx,
	calendarID, eventID string,
	kind model.OpKind,
) (bool, error) {
	var id int64
	const q = `
		SELECT id FROM pending_ops
		WHERE calendar_id = ? AND event_id = ? AND kind = ?
		LIMIT 1`
	err := tx.QueryRowContext(ctx, q, calendarID, eventID, string(kind)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check pending kind: %w", err)
	}
	return true, nil
}

func findPendingOp(
	ctx context.Context,
	tx *sql.Tx,
	calendarID, eventID string,
) (int64, bool, error) {
	var id int64
	const q = `
		SELECT id FROM pending_ops
		WHERE calendar_id = ? AND event_id = ? AND kind IN ('create', 'update')
		ORDER BY id DESC LIMIT 1`
	err := tx.QueryRowContext(ctx, q, calendarID, eventID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("find pending op: %w", err)
	}
	return id, true, nil
}

func (s *Store) RemapPendingEventID(
	ctx context.Context,
	calendarID, oldID, newID string,
) error {
	const q = `
		UPDATE pending_ops
		SET event_id = ?
		WHERE calendar_id = ? AND event_id = ?`
	if _, err := s.db.ExecContext(ctx, q, newID, calendarID, oldID); err != nil {
		return fmt.Errorf("remap pending event id: %w", err)
	}
	return nil
}

func (s *Store) PendingOps(ctx context.Context) ([]model.PendingOp, error) {
	const query = `
		SELECT id, kind, calendar_id, event_id, payload, created_at
		FROM pending_ops
		ORDER BY id ASC`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query pending ops: %w", err)
	}
	defer rows.Close()

	var out []model.PendingOp
	for rows.Next() {
		var (
			op        model.PendingOp
			kind      string
			payload   string
			createdAt int64
		)
		if err := rows.Scan(
			&op.ID,
			&kind,
			&op.CalendarID,
			&op.EventID,
			&payload,
			&createdAt,
		); err != nil {
			return nil, fmt.Errorf("scan pending op: %w", err)
		}
		op.Kind = model.OpKind(kind)
		op.CreatedAt = time.Unix(createdAt, 0).UTC()
		if payload != "" {
			if err := json.Unmarshal([]byte(payload), &op.Event); err != nil {
				return nil, fmt.Errorf("decode pending op %d: %w", op.ID, err)
			}
		}
		out = append(out, op)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate pending ops: %w", err)
	}
	return out, nil
}

func (s *Store) DeletePendingOp(ctx context.Context, id int64) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM pending_ops WHERE id = ?", id); err != nil {
		return fmt.Errorf("delete pending op %d: %w", id, err)
	}
	return nil
}

func (s *Store) PendingOpCount(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pending_ops").Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count pending ops: %w", err)
	}
	return count, nil
}
