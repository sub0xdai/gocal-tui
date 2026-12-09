package store

import (
	"context"
	"encoding/json"
	"fmt"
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
	const query = `
		INSERT INTO pending_ops (kind, calendar_id, event_id, payload, created_at)
		VALUES (?, ?, ?, ?, ?)`
	res, err := s.db.ExecContext(
		ctx,
		query,
		string(op.Kind),
		op.CalendarID,
		op.EventID,
		string(payload),
		createdAt.Unix(),
	)
	if err != nil {
		return 0, fmt.Errorf("enqueue pending op: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("pending op id: %w", err)
	}
	return id, nil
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
