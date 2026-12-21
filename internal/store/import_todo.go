package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
)

const metaKeyTodoSig = "todotxt_sig"

func (s *Store) Meta(ctx context.Context, key string) (string, bool, error) {
	var val string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = ?", key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read meta %s: %w", key, err)
	}
	return val, true, nil
}

func (s *Store) SetMeta(ctx context.Context, key, value string) error {
	q := `INSERT INTO meta (key, value) VALUES (?, ?)
	      ON CONFLICT(key) DO UPDATE SET value = excluded.value`
	if _, err := s.db.ExecContext(ctx, q, key, value); err != nil {
		return fmt.Errorf("write meta %s: %w", key, err)
	}
	return nil
}

var (
	envLegacyTaskFile = strings.ToUpper("todo_file")
	envLegacyTaskDir  = strings.ToUpper("todo_dir")
)

func ResolveLegacyTodoPath(configured, defaultDir string) string {
	for _, p := range []string{
		strings.TrimSpace(configured),
		strings.TrimSpace(os.Getenv("GOCAL_TASKS_FILE")),
		strings.TrimSpace(os.Getenv(envLegacyTaskFile)),
	} {
		if p != "" {
			return p
		}
	}
	if dir := strings.TrimSpace(os.Getenv(envLegacyTaskDir)); dir != "" {
		return filepath.Join(dir, "todo.txt")
	}
	if info, err := os.Stat("todo.txt"); err == nil && !info.IsDir() {
		return "todo.txt"
	}
	if strings.TrimSpace(defaultDir) != "" {
		return filepath.Join(defaultDir, "todo.txt")
	}
	return ""
}

func (s *Store) ImportTodoFileOnce(
	ctx context.Context,
	path, calendarID string,
	_ time.Time,
) (int, error) {
	return s.SyncTodoFile(ctx, path, calendarID, time.Local)
}

func (s *Store) SyncTodoFile(
	ctx context.Context,
	path, calendarID string,
	loc *time.Location,
) (int, error) {
	if strings.TrimSpace(path) == "" {
		return 0, nil
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("stat todo.txt: %w", err)
	}
	sig := fmt.Sprintf("%s:%d:%d", path, info.ModTime().UnixNano(), info.Size())
	if prev, ok, err := s.Meta(ctx, metaKeyTodoSig); err != nil {
		return 0, err
	} else if ok && prev == sig {
		return 0, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, fmt.Errorf("read todo.txt: %w", err)
	}
	if loc == nil {
		loc = time.Local
	}
	events := parseTodoContent(string(raw), calendarID, loc)
	if err := s.replaceTodoEvents(ctx, calendarID, events, sig); err != nil {
		return 0, err
	}
	return len(events), nil
}

func parseTodoContent(content, calendarID string, loc *time.Location) []model.Event {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	events := make([]model.Event, 0, len(lines))
	counts := make(map[string]int, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		id := todoLineID(trimmed, counts)
		ev := parseTodoLine(trimmed, calendarID, id, loc)
		if ev.Summary == "" {
			continue
		}
		events = append(events, ev)
	}
	return events
}

func todoLineID(line string, counts map[string]int) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(line))
	base := fmt.Sprintf("tuxedo-%016x", h.Sum64())
	n := counts[base]
	counts[base] = n + 1
	if n == 0 {
		return base
	}
	return fmt.Sprintf("%s-%d", base, n)
}

func (s *Store) replaceTodoEvents(
	ctx context.Context,
	calendarID string,
	events []model.Event,
	sig string,
) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin todo sync: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	const delSQL = `DELETE FROM events
		WHERE calendar_id = ? AND (id LIKE 'tuxedo-%' OR id LIKE 'local-todo-%')`
	if _, err := tx.ExecContext(ctx, delSQL, calendarID); err != nil {
		return fmt.Errorf("clear todo events: %w", err)
	}
	if err := insertTodoEventsTx(ctx, tx, events); err != nil {
		return err
	}
	const metaSQL = `INSERT INTO meta (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`
	if _, err := tx.ExecContext(ctx, metaSQL, metaKeyTodoSig, sig); err != nil {
		return fmt.Errorf("write todo sig: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit todo sync: %w", err)
	}
	return nil
}

func insertTodoEventsTx(ctx context.Context, tx *sql.Tx, events []model.Event) error {
	if len(events) == 0 {
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, upsertEventSQL)
	if err != nil {
		return fmt.Errorf("prepare todo insert: %w", err)
	}
	defer func() { _ = stmt.Close() }()
	for _, ev := range events {
		var startUnix, endUnix int64
		if ev.Kind != model.Unscheduled {
			startUnix = ev.Start.Unix()
			endUnix = ev.End.Unix()
		}
		doneInt := 0
		if ev.Done {
			doneInt = 1
		}
		_, err := stmt.ExecContext(
			ctx, ev.CalendarID, ev.ID, ev.Summary, ev.Description, ev.Location,
			string(ev.Kind), startUnix, endUnix, string(ev.Status),
			int(ev.Priority), joinTags(ev.Tags), doneInt,
			ev.HTMLLink, ev.MeetingLink, ev.Organizer, ev.ETag, ev.RecurringID,
			joinRecurrence(ev.Recurrence),
		)
		if err != nil {
			return fmt.Errorf("insert todo %s: %w", ev.ID, err)
		}
	}
	return nil
}

func parseTodoLine(raw, calendarID, id string, loc *time.Location) model.Event {
	rest := strings.TrimSpace(raw)
	done := false
	prio := model.PriorityNone
	if strings.HasPrefix(rest, "x ") {
		done = true
		rest = strings.TrimSpace(rest[2:])
		rest = stripTodoDate(stripTodoDate(rest))
	} else {
		if len(rest) >= 4 && rest[0] == '(' && rest[2] == ')' && rest[3] == ' ' {
			prio = mapTodoPriority(rest[1])
			rest = strings.TrimSpace(rest[4:])
		}
		rest = stripTodoDate(rest)
	}
	ev := model.Event{
		CalendarID: calendarID,
		ID:         id,
		Kind:       model.Unscheduled,
		Status:     model.Confirmed,
		Priority:   prio,
		Done:       done,
	}
	var titleParts, tags []string
	seen := make(map[string]bool)
	for _, tok := range strings.Fields(rest) {
		if len(tok) == 3 && tok[0] == '(' && tok[2] == ')' {
			if p := mapTodoPriority(tok[1]); p != model.PriorityNone {
				if ev.Priority == model.PriorityNone {
					ev.Priority = p
				}
				continue
			}
		}
		switch {
		case strings.HasPrefix(tok, "+") && len(tok) > 1:
			t := strings.ToLower(tok[1:])
			if !seen[t] {
				seen[t] = true
				tags = append(tags, t)
			}
		case strings.HasPrefix(tok, "@") && len(tok) > 1:
			if ev.Location == "" {
				ev.Location = tok[1:]
			} else {
				t := strings.ToLower(tok[1:])
				if !seen[t] {
					seen[t] = true
					tags = append(tags, t)
				}
			}
		case strings.HasPrefix(tok, "due:") && len(tok) > 4:
			if d, err := time.ParseInLocation("2006-01-02", tok[4:], loc); err == nil {
				ev.Kind = model.AllDay
				ev.Start = d
				ev.End = d.AddDate(0, 0, 1)
			}
		case strings.HasPrefix(tok, "rec:") || strings.HasPrefix(tok, "t:"):
			continue
		default:
			titleParts = append(titleParts, tok)
		}
	}
	ev.Summary = strings.Join(titleParts, " ")
	ev.Tags = tags
	return ev
}

func stripTodoDate(s string) string {
	if len(s) < 11 || s[10] != ' ' {
		return s
	}
	if _, err := time.Parse("2006-01-02", s[:10]); err != nil {
		return s
	}
	return strings.TrimSpace(s[11:])
}

func mapTodoPriority(ch byte) model.Priority {
	switch ch {
	case 'A', 'a':
		return model.PriorityHigh
	case 'B', 'b':
		return model.PriorityMed
	case 'C', 'c':
		return model.PriorityLow
	default:
		return model.PriorityNone
	}
}
