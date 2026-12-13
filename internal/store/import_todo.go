package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
)

const metaKeyTodoImported = "todotxt_imported"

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
	now time.Time,
) (int, error) {
	if val, ok, err := s.Meta(ctx, metaKeyTodoImported); err != nil || (ok && val == "1") {
		return 0, err
	}
	if strings.TrimSpace(path) == "" {
		return 0, nil
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, s.SetMeta(ctx, metaKeyTodoImported, "1")
	}
	if err != nil {
		return 0, fmt.Errorf("read legacy todo.txt: %w", err)
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	events := make([]model.Event, 0, len(lines))
	base := now.UnixNano()
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		ev := parseLegacyTodoLine(line, calendarID, fmt.Sprintf("local-todo-%d-%d", base, i+1))
		if ev.Summary == "" {
			continue
		}
		events = append(events, ev)
	}
	if err := s.UpsertEvents(ctx, events); err != nil {
		return 0, err
	}
	if err := s.SetMeta(ctx, metaKeyTodoImported, "1"); err != nil {
		return len(events), err
	}
	return len(events), nil
}

func parseLegacyTodoLine(raw, calendarID, id string) model.Event {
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
	var titleParts, tags []string
	var descParts []string
	seen := make(map[string]bool)
	for _, tok := range strings.Fields(rest) {
		switch {
		case strings.HasPrefix(tok, "+") && len(tok) > 1:
			t := strings.ToLower(tok[1:])
			if !seen[t] {
				seen[t] = true
				tags = append(tags, t)
			}
		case strings.HasPrefix(tok, "@") && len(tok) > 1:
			t := strings.ToLower(tok[1:])
			if !seen[t] {
				seen[t] = true
				tags = append(tags, t)
			}
		case strings.HasPrefix(tok, "due:") && len(tok) > 4:
			descParts = append(descParts, tok)
		case strings.HasPrefix(tok, "rec:") || strings.HasPrefix(tok, "t:"):
			continue
		default:
			titleParts = append(titleParts, tok)
		}
	}
	return model.Event{
		CalendarID:  calendarID,
		ID:          id,
		Summary:     strings.Join(titleParts, " "),
		Description: strings.Join(descParts, " "),
		Kind:        model.Unscheduled,
		Status:      model.Confirmed,
		Priority:    prio,
		Tags:        tags,
		Done:        done,
	}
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
	case 'A':
		return model.PriorityHigh
	case 'B':
		return model.PriorityMed
	case 'C':
		return model.PriorityLow
	default:
		return model.PriorityNone
	}
}
