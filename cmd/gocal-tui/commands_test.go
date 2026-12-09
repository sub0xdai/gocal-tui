package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/model"
	"github.com/sub0xdai/gocal-tui/internal/store"
)

func TestParseRange(t *testing.T) {
	now := time.Date(2026, 12, 9, 14, 30, 0, 0, time.UTC)

	from, to, err := parseRange(nil, now)
	if err != nil {
		t.Fatalf("default range: %v", err)
	}
	wantFrom := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	wantTo := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	if !from.Equal(wantFrom) || !to.Equal(wantTo) {
		t.Fatalf("got [%v, %v), want [%v, %v)", from, to, wantFrom, wantTo)
	}

	from, to, err = parseRange([]string{"2026-12-10", "2026-12-12"}, now)
	if err != nil {
		t.Fatalf("explicit dates: %v", err)
	}
	if !from.Equal(time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("from = %v", from)
	}
	if !to.Equal(time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("to = %v", to)
	}

	from, to, err = parseRange([]string{"today", "+2d"}, now)
	if err != nil {
		t.Fatalf("relative dates: %v", err)
	}
	if !from.Equal(wantFrom) || !to.Equal(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("relative got [%v, %v)", from, to)
	}

	if _, _, err := parseRange([]string{"2026-12-15", "2026-12-10"}, now); err == nil {
		t.Fatal("expected error when end <= start")
	}
}

func TestWriteAgendaAndCalendars(t *testing.T) {
	var calBuf bytes.Buffer
	err := writeCalendars(&calBuf, []model.Calendar{
		{ID: "primary", Summary: "Personal", Primary: true},
		{ID: "work", Summary: "Work"},
	})
	if err != nil {
		t.Fatalf("writeCalendars: %v", err)
	}
	if !strings.Contains(calBuf.String(), "* Personal (primary)") {
		t.Fatalf("unexpected calendar output:\n%s", calBuf.String())
	}

	var agendaBuf bytes.Buffer
	err = writeAgenda(&agendaBuf, []model.Event{
		{
			ID:      "e1",
			Summary: "Holiday",
			Kind:    model.AllDay,
			Start:   time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC),
			End:     time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC),
		},
		{
			ID:       "e2",
			Summary:  "Standup",
			Location: "Room A",
			Kind:     model.Timed,
			Start:    time.Date(2026, 12, 9, 9, 30, 0, 0, time.UTC),
			End:      time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC),
		},
	}, time.UTC)
	if err != nil {
		t.Fatalf("writeAgenda: %v", err)
	}
	out := agendaBuf.String()
	wants := []string{
		"Wed 09 Dec 2026",
		"All day",
		"Holiday",
		"09:30-10:00",
		"Standup [Room A]",
	}
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in agenda output:\n%s", want, out)
		}
	}
}

func TestIsCacheStale(t *testing.T) {
	cache, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = cache.Close() })

	ctx := context.Background()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	if !isCacheStale(ctx, cache, now) {
		t.Fatal("empty cache should be stale")
	}

	err = cache.UpsertCalendars(ctx, []model.Calendar{
		{ID: "primary", Summary: "Primary", Primary: true, Selected: true},
	})
	if err != nil {
		t.Fatalf("upsert calendar: %v", err)
	}
	if !isCacheStale(ctx, cache, now) {
		t.Fatal("missing sync state should be stale")
	}

	err = cache.PutSyncState(ctx, model.SyncState{
		CalendarID: "primary",
		Token:      "tok",
		WindowFrom: now.AddDate(0, 0, -30),
		WindowTo:   now.AddDate(0, 0, 180),
		SyncedAt:   now.Add(-5 * time.Minute),
	})
	if err != nil {
		t.Fatalf("put sync state: %v", err)
	}
	if isCacheStale(ctx, cache, now) {
		t.Fatal("fresh sync state should not be stale")
	}
	if !isCacheStale(ctx, cache, now.Add(30*time.Minute)) {
		t.Fatal("expired sync state should be stale")
	}
}
