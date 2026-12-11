package todotxt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseLine(t *testing.T) {
	got := ParseLine(1, "(A) 2026-12-11 Ship feature +gocal @work due:2026-12-12 rec:+1w")
	if got.Line != 1 || got.Done || got.Priority != "A" || got.Due != "2026-12-12" {
		t.Fatalf("unexpected task: %+v", got)
	}
	if got.Text != "Ship feature +gocal @work" {
		t.Fatalf("Text = %q", got.Text)
	}
	if len(got.Projects) != 1 || got.Projects[0] != "gocal" {
		t.Fatalf("Projects = %v", got.Projects)
	}
	if len(got.Contexts) != 1 || got.Contexts[0] != "work" {
		t.Fatalf("Contexts = %v", got.Contexts)
	}

	done := ParseLine(3, "x 2026-12-11 2026-12-10 Done item +gocal")
	if !done.Done || done.Priority != "" || done.Text != "Done item +gocal" {
		t.Fatalf("unexpected done task: %+v", done)
	}
}

func TestStoreListAddAndDone(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "todo.txt")
	s := New(path)
	s.now = func() time.Time { return time.Date(2026, 12, 11, 9, 0, 0, 0, time.Local) }

	ctx := context.Background()
	if s.Exists() {
		t.Fatal("expected Exists() == false before creation")
	}
	if _, err := s.List(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if _, err := s.Add(ctx, "   "); !errors.Is(err, ErrEmptyTask) {
		t.Fatalf("expected ErrEmptyTask, got %v", err)
	}

	t1, err := s.Add(ctx, "(A) Ship integration +gocal due:2026-12-11")
	if err != nil {
		t.Fatalf("Add 1: %v", err)
	}
	if t1.Line != 1 || t1.Priority != "A" || t1.Due != "2026-12-11" {
		t.Fatalf("unexpected t1: %+v", t1)
	}
	if t1.Raw != "(A) 2026-12-11 Ship integration +gocal due:2026-12-11" {
		t.Fatalf("t1.Raw = %q", t1.Raw)
	}

	t2, err := s.Add(ctx, "Buy coffee @errands")
	if err != nil {
		t.Fatalf("Add 2: %v", err)
	}
	if t2.Line != 2 || t2.Raw != "2026-12-11 Buy coffee @errands" {
		t.Fatalf("unexpected t2: %+v", t2)
	}

	if err := s.Done(ctx, 1); err != nil {
		t.Fatalf("Done 1: %v", err)
	}
	if err := s.Done(ctx, 99); !errors.Is(err, ErrInvalidLine) {
		t.Fatalf("expected ErrInvalidLine, got %v", err)
	}

	tasks, err := s.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("len(tasks) = %d, want 2", len(tasks))
	}
	if !tasks[0].Done || tasks[0].Priority != "" {
		t.Fatalf("expected task 1 done without priority, got %+v", tasks[0])
	}
	if tasks[1].Done || tasks[1].Text != "Buy coffee @errands" {
		t.Fatalf("unexpected task 2: %+v", tasks[1])
	}
}

func TestResolvePathPrecedence(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv(envTaskFile, "")
	t.Setenv(envTaskDir, "")

	if got := ResolvePath("/custom/todo.txt", tmp); got != "/custom/todo.txt" {
		t.Fatalf("configured = %q", got)
	}

	t.Setenv(envTaskFile, "/env/file.txt")
	if got := ResolvePath("", tmp); got != "/env/file.txt" {
		t.Fatalf("envTaskFile = %q", got)
	}

	t.Setenv(envTaskFile, "")
	t.Setenv(envTaskDir, "/env/dir")
	if got := ResolvePath("", tmp); got != filepath.Join("/env/dir", "todo.txt") {
		t.Fatalf("envTaskDir = %q", got)
	}

	t.Setenv(envTaskDir, "")
	origWD, _ := os.Getwd()
	if err := os.Chdir(tmp); err == nil {
		t.Cleanup(func() { _ = os.Chdir(origWD) })
		fallback := filepath.Join(tmp, "fallback")
		if got := ResolvePath("", fallback); got != filepath.Join(fallback, "todo.txt") {
			t.Fatalf("defaultDir = %q", got)
		}
		if err := os.WriteFile(filepath.Join(tmp, "todo.txt"), []byte("x\n"), 0o600); err != nil {
			t.Fatalf("write cwd todo.txt: %v", err)
		}
		if got := ResolvePath("", filepath.Join(tmp, "fallback")); got != "todo.txt" {
			t.Fatalf("cwd todo.txt = %q", got)
		}
	}
}
