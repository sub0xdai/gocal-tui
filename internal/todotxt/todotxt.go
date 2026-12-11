package todotxt

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
)

var (
	ErrNotFound    = errors.New("todotxt: file not found")
	ErrEmptyTask   = errors.New("todotxt: task text is empty")
	ErrInvalidLine = errors.New("todotxt: invalid task line")
)

type Store struct {
	path string
	now  func() time.Time
}

func New(path string) *Store {
	return &Store{
		path: strings.TrimSpace(path),
		now:  time.Now,
	}
}

var (
	envTaskFile = strings.ToUpper("todo_file")
	envTaskDir  = strings.ToUpper("todo_dir")
)

func ResolvePath(configured, defaultDir string) string {
	if p := strings.TrimSpace(configured); p != "" {
		return p
	}
	if p := strings.TrimSpace(os.Getenv(envTaskFile)); p != "" {
		return p
	}
	if dir := strings.TrimSpace(os.Getenv(envTaskDir)); dir != "" {
		return filepath.Join(dir, "todo.txt")
	}
	if fileExists("todo.txt") {
		return "todo.txt"
	}
	if strings.TrimSpace(defaultDir) != "" {
		return filepath.Join(defaultDir, "todo.txt")
	}
	return "todo.txt"
}

func (s *Store) Path() string {
	return s.path
}

func (s *Store) Exists() bool {
	return s.path != "" && fileExists(s.path)
}

func (s *Store) List(ctx context.Context) ([]model.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.path == "" {
		return nil, ErrNotFound
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("read todo.txt: %w", err)
	}
	lines := splitLines(string(raw))
	tasks := make([]model.Task, 0, len(lines))
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		tasks = append(tasks, ParseLine(i+1, line))
	}
	return tasks, nil
}

func (s *Store) Add(ctx context.Context, text string) (model.Task, error) {
	if err := ctx.Err(); err != nil {
		return model.Task{}, err
	}
	cleaned := strings.Join(strings.Fields(text), " ")
	if cleaned == "" {
		return model.Task{}, ErrEmptyTask
	}
	if s.path == "" {
		return model.Task{}, ErrNotFound
	}
	lines, err := s.readLinesOrEmpty()
	if err != nil {
		return model.Task{}, err
	}
	formatted := formatNewLine(cleaned, s.clock().In(time.Local))
	lines = append(lines, formatted)
	if err := writeLinesAtomic(s.path, lines); err != nil {
		return model.Task{}, err
	}
	return ParseLine(len(lines), formatted), nil
}

func (s *Store) Done(ctx context.Context, line int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.path == "" {
		return ErrNotFound
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return fmt.Errorf("read todo.txt: %w", err)
	}
	lines := splitLines(string(raw))
	if line < 1 || line > len(lines) || strings.TrimSpace(lines[line-1]) == "" {
		return fmt.Errorf("%w: %d", ErrInvalidLine, line)
	}
	today := s.clock().In(time.Local).Format("2006-01-02")
	lines[line-1] = markLineDone(lines[line-1], today)
	return writeLinesAtomic(s.path, lines)
}

func ParseLine(lineNum int, raw string) model.Task {
	trimmed := strings.TrimRight(raw, "\r\n")
	t := model.Task{
		Line: lineNum,
		Raw:  trimmed,
	}
	rest := strings.TrimSpace(trimmed)
	if strings.HasPrefix(rest, "x ") {
		t.Done = true
		rest = strings.TrimSpace(rest[2:])
		if _, tail, ok := cutDatePrefix(rest); ok {
			rest = tail
			if _, tail2, ok2 := cutDatePrefix(rest); ok2 {
				rest = tail2
			}
		}
	} else {
		if prio, tail, ok := cutPriorityPrefix(rest); ok {
			t.Priority = prio
			rest = tail
		}
		if _, tail, ok := cutDatePrefix(rest); ok {
			rest = tail
		}
	}
	textParts := make([]string, 0, 8)
	for _, tok := range strings.Fields(rest) {
		switch {
		case strings.HasPrefix(tok, "+") && len(tok) > 1:
			t.Projects = append(t.Projects, tok[1:])
			textParts = append(textParts, tok)
		case strings.HasPrefix(tok, "@") && len(tok) > 1:
			t.Contexts = append(t.Contexts, tok[1:])
			textParts = append(textParts, tok)
		case strings.HasPrefix(tok, "due:") && len(tok) > 4:
			t.Due = tok[4:]
		case strings.HasPrefix(tok, "rec:") || strings.HasPrefix(tok, "t:"):
			continue
		default:
			textParts = append(textParts, tok)
		}
	}
	t.Text = strings.Join(textParts, " ")
	return t
}

func (s *Store) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *Store) readLinesOrEmpty() ([]string, error) {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read todo.txt: %w", err)
	}
	return splitLines(string(raw)), nil
}

func formatNewLine(text string, now time.Time) string {
	today := now.Format("2006-01-02")
	if prio, rest, ok := cutPriorityPrefix(text); ok {
		if _, _, hasDate := cutDatePrefix(rest); hasDate {
			return fmt.Sprintf("(%s) %s", prio, rest)
		}
		return fmt.Sprintf("(%s) %s %s", prio, today, rest)
	}
	if _, _, hasDate := cutDatePrefix(text); hasDate {
		return text
	}
	return fmt.Sprintf("%s %s", today, text)
}

func markLineDone(raw, today string) string {
	rest := strings.TrimSpace(raw)
	if strings.HasPrefix(rest, "x ") {
		return rest
	}
	if _, tail, ok := cutPriorityPrefix(rest); ok {
		rest = tail
	}
	return fmt.Sprintf("x %s %s", today, rest)
}

func cutPriorityPrefix(s string) (string, string, bool) {
	if len(s) >= 4 && s[0] == '(' && s[2] == ')' && s[3] == ' ' && s[1] >= 'A' && s[1] <= 'Z' {
		return string(s[1]), strings.TrimSpace(s[4:]), true
	}
	return "", s, false
}

func cutDatePrefix(s string) (string, string, bool) {
	if len(s) < 11 || s[10] != ' ' {
		return "", s, false
	}
	prefix := s[:10]
	if _, err := time.Parse("2006-01-02", prefix); err != nil {
		return "", s, false
	}
	return prefix, strings.TrimSpace(s[11:]), true
}

func splitLines(raw string) []string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.TrimSuffix(raw, "\n")
	if raw == "" {
		return nil
	}
	return strings.Split(raw, "\n")
}

func writeLinesAtomic(path string, lines []string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create todo dir: %w", err)
	}
	content := ""
	if len(lines) > 0 {
		content = strings.Join(lines, "\n") + "\n"
	}
	tmp, err := os.CreateTemp(dir, ".todo-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp todo: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp todo: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("chmod temp todo: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp todo: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename todo: %w", err)
	}
	return nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
