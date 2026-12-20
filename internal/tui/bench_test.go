package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sub0xdai/gocal-tui/internal/model"
	"github.com/sub0xdai/gocal-tui/internal/store"
)

func setupBenchApp(b *testing.B, initialView string) (*App, func()) {
	b.Helper()
	dir := b.TempDir()
	dbPath := filepath.Join(dir, "cache.db")
	st, err := store.Open(dbPath)
	if err != nil {
		b.Fatalf("open store: %v", err)
	}
	ctx := context.Background()
	if err := st.UpsertCalendars(ctx, []model.Calendar{{
		ID:       "primary",
		Summary:  "Primary",
		Primary:  true,
		Selected: true,
	}}); err != nil {
		b.Fatalf("upsert calendar: %v", err)
	}
	base := time.Date(2026, 12, 20, 9, 0, 0, 0, time.Local)
	evs := make([]model.Event, 0, 230)
	for i := 0; i < 200; i++ {
		start := base.AddDate(0, 0, (i%60)-10).Add(time.Duration(i%8) * time.Hour)
		evs = append(evs, model.Event{
			CalendarID: "primary",
			ID:         fmt.Sprintf("ev-%d", i),
			Summary:    fmt.Sprintf("Meeting %d", i),
			Kind:       model.Timed,
			Start:      start,
			End:        start.Add(time.Hour),
			Status:     model.Confirmed,
			Priority:   model.Priority(i % 4),
			Tags:       []string{"work"},
		})
	}
	for i := 0; i < 30; i++ {
		evs = append(evs, model.Event{
			CalendarID: "primary",
			ID:         fmt.Sprintf("todo-%d", i),
			Summary:    fmt.Sprintf("Backlog task %d", i),
			Kind:       model.Unscheduled,
			Status:     model.Confirmed,
			Priority:   model.Priority((i % 3) + 1),
			Tags:       []string{"tuxedo"},
		})
	}
	if err := st.UpsertEvents(ctx, evs); err != nil {
		b.Fatalf("upsert events: %v", err)
	}
	nowFn := func() time.Time { return base }
	app := newApp(ctx, st, nil, nil, nowFn, Options{
		InitialView: initialView,
		InitialDate: base,
		ShowBacklog: true,
		WatchPaths:  []string{dbPath, dbPath + "-wal"},
	})
	app.width = 120
	app.height = 40
	return app, func() { _ = st.Close() }
}

func BenchmarkNavigateMonth(b *testing.B) {
	app, cleanup := setupBenchApp(b, "month")
	defer cleanup()
	right := tea.KeyPressMsg{Code: 'l', Text: "l"}
	left := tea.KeyPressMsg{Code: 'h', Text: "h"}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%2 == 0 {
			app.Update(right)
		} else {
			app.Update(left)
		}
		_ = app.View()
	}
}

func BenchmarkNavigateDay(b *testing.B) {
	app, cleanup := setupBenchApp(b, "day")
	defer cleanup()
	right := tea.KeyPressMsg{Code: 'l', Text: "l"}
	left := tea.KeyPressMsg{Code: 'h', Text: "h"}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%2 == 0 {
			app.Update(right)
		} else {
			app.Update(left)
		}
		_ = app.View()
	}
}

func BenchmarkModalTyping(b *testing.B) {
	app, cleanup := setupBenchApp(b, "month")
	defer cleanup()
	app.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
	chars := []rune("Roadmap tomorrow 10am @HQ (A) +work")
	bs := tea.KeyPressMsg{Code: tea.KeyBackspace}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := chars[i%len(chars)]
		if i%len(chars) == 0 && i > 0 {
			for range chars {
				app.Update(bs)
			}
		}
		app.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		_ = app.View()
	}
}
