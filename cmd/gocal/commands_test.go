package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/config"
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

func TestResolveThemePrecedence(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	if err := config.SaveSettings(cfgPath, config.Settings{Theme: "nord"}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	t.Setenv("GOCAL_THEME", "")
	if got := resolveTheme(cfgPath, ""); got != "nord" {
		t.Fatalf("from config = %q, want nord", got)
	}

	t.Setenv("GOCAL_THEME", "gruvbox")
	if got := resolveTheme(cfgPath, ""); got != "gruvbox" {
		t.Fatalf("from env = %q, want gruvbox", got)
	}

	if got := resolveTheme(cfgPath, "catppuccin"); got != "catppuccin" {
		t.Fatalf("from flag = %q, want catppuccin", got)
	}
}

func TestQuickListAndAgendaOfflineCLI(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))
	t.Setenv("GOCAL_CREDENTIALS_PATH", filepath.Join(tmp, "missing-creds.json"))

	var out bytes.Buffer
	cmd := newRootCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"quick", "Team sync today 14:00 for 30m @Room 2"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("quick offline: %v (%s)", err, out.String())
	}
	if !strings.Contains(out.String(), "created (local): Team sync (14:00-14:30)") {
		t.Fatalf("unexpected quick output: %q", out.String())
	}

	out.Reset()
	cmd = newRootCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"agenda", "--offline"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("agenda offline: %v", err)
	}
	if !strings.Contains(out.String(), "Team sync [Room 2]") {
		t.Fatalf("expected event in agenda output:\n%s", out.String())
	}

	out.Reset()
	cmd = newRootCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"list"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out.String(), "primary") {
		t.Fatalf("expected primary calendar in list output:\n%s", out.String())
	}
}

func TestAgendaJSONMarkdownAndNextEvent(t *testing.T) {
	now := time.Date(2026, 12, 11, 13, 45, 0, 0, time.UTC)
	evs := []model.Event{
		{
			ID:         "allday",
			CalendarID: "primary",
			Summary:    "Offsite",
			Kind:       model.AllDay,
			Start:      time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC),
			End:        time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC),
		},
		{
			ID:          "e1",
			CalendarID:  "primary",
			Summary:     "Design Review",
			Location:    "Room B",
			MeetingLink: "https://meet.google.com/xyz",
			Kind:        model.Timed,
			Priority:    model.PriorityHigh,
			Tags:        []string{"work"},
			Start:       time.Date(2026, 12, 11, 14, 0, 0, 0, time.UTC),
			End:         time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC),
		},
	}

	var jsonBuf bytes.Buffer
	if err := writeAgendaJSON(&jsonBuf, evs, time.UTC); err != nil {
		t.Fatalf("writeAgendaJSON: %v", err)
	}
	if !strings.Contains(jsonBuf.String(), `"summary": "Design Review"`) ||
		!strings.Contains(jsonBuf.String(), `"priority": "A"`) {
		t.Fatalf("unexpected JSON:\n%s", jsonBuf.String())
	}

	var mdBuf bytes.Buffer
	if err := writeAgendaMarkdown(&mdBuf, evs, time.UTC); err != nil {
		t.Fatalf("writeAgendaMarkdown: %v", err)
	}
	if !strings.Contains(mdBuf.String(), "## Fri 11 Dec 2026") ||
		!strings.Contains(mdBuf.String(), "- 14:00-15:00 Design Review (Room B)") {
		t.Fatalf("unexpected Markdown:\n%s", mdBuf.String())
	}

	ev, active := findNextOrActiveEvent(evs, now)
	if ev == nil || active || ev.ID != "e1" {
		t.Fatalf("expected upcoming e1, got ev=%+v active=%v", ev, active)
	}
	var shortBuf bytes.Buffer
	if err := writeNextEvent(&shortBuf, ev, active, now, time.UTC, true, false); err != nil {
		t.Fatalf("writeNextEvent short: %v", err)
	}
	if got := strings.TrimSpace(shortBuf.String()); got != "14:00 Design Review (in 15m)" {
		t.Fatalf("short upcoming = %q", got)
	}

	during := time.Date(2026, 12, 11, 14, 42, 0, 0, time.UTC)
	ev, active = findNextOrActiveEvent(evs, during)
	if ev == nil || !active || ev.ID != "e1" {
		t.Fatalf("expected active e1, got ev=%+v active=%v", ev, active)
	}
	shortBuf.Reset()
	if err := writeNextEvent(&shortBuf, ev, active, during, time.UTC, true, false); err != nil {
		t.Fatalf("writeNextEvent active: %v", err)
	}
	if got := strings.TrimSpace(shortBuf.String()); got != "NOW Design Review (18m left)" {
		t.Fatalf("short active = %q", got)
	}
}

func TestShowDeleteOpenAndTodoCLI(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))
	t.Setenv("GOCAL_CREDENTIALS_PATH", filepath.Join(tmp, "missing-creds.json"))
	todoPath := filepath.Join(tmp, "todo.txt")
	t.Setenv("GOCAL_TASKS_FILE", todoPath)

	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		cmd := newRootCmd()
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("gocal %v: %v (%s)", args, err, out.String())
		}
		return out.String()
	}

	run("quick", "Sync call today 15:00 for 30m @Zoom p1 #work")
	rawJSON := run("agenda", "--offline", "--json")
	var evs []agendaJSONEvent
	if err := json.Unmarshal([]byte(rawJSON), &evs); err != nil || len(evs) != 1 {
		t.Fatalf("agenda json len=%d err=%v raw=%s", len(evs), err, rawJSON)
	}
	id := evs[0].ID

	md := run("show", id, "--markdown")
	if !strings.Contains(md, "summary: Sync call") || !strings.Contains(md, "priority: A") {
		t.Fatalf("unexpected show --markdown:\n%s", md)
	}

	delOut := run("delete", id)
	if !strings.Contains(delOut, "deleted (local): Sync call") {
		t.Fatalf("unexpected delete output: %q", delOut)
	}

	addBacklog := run("quick", "Ship nvim plugin p1 #gocal")
	if !strings.Contains(addBacklog, "added (backlog): Ship nvim plugin") {
		t.Fatalf("unexpected backlog add output: %q", addBacklog)
	}
	backlogJSON := run("backlog", "--json")
	var items []agendaJSONEvent
	if err := json.Unmarshal([]byte(backlogJSON), &items); err != nil || len(items) != 1 {
		t.Fatalf("backlog json len=%d err=%v raw=%s", len(items), err, backlogJSON)
	}
	run("done", items[0].ID)
	afterDone := run("backlog")
	if !strings.Contains(afterDone, "no backlog items") {
		t.Fatalf("expected no open backlog items after done, got %q", afterDone)
	}

	if err := validateViewFlag("week"); err != nil {
		t.Fatalf("validateViewFlag(week): %v", err)
	}
	if err := validateViewFlag("bogus"); err == nil {
		t.Fatal("expected error for invalid --view bogus")
	}
}

func TestZettelkastenSessionLocalOnlyCLI(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))
	t.Setenv("GOCAL_CREDENTIALS_PATH", filepath.Join(tmp, "missing-creds.json"))
	t.Setenv("GOCAL_TASKS_FILE", filepath.Join(tmp, "todo.txt"))

	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		cmd := newRootCmd()
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("gocal %v: %v (%s)", args, err, out.String())
		}
		return out.String()
	}

	taskOut := run(
		"quick",
		"--calendar", model.CalendarZettelkasten,
		"--local",
		"--session",
		"--tag", "zk",
		"--tag", "zkt",
		"--tag", "session",
		"--note", "Source: Obsidian [[2026-12-21]] (zkt)",
		"repopulate json #api",
	)
	if !strings.Contains(taskOut, "added (session): repopulate json (Session)") {
		t.Fatalf("unexpected task output: %q", taskOut)
	}

	logOut := run(
		"quick",
		"--calendar", model.CalendarZettelkasten,
		"--local",
		"--session",
		"--done",
		"--tag", "zk",
		"--tag", "zkl",
		"--tag", "session",
		"--note", "Source: Obsidian [[2026-12-21]] (zkl)",
		"shipped batch parser",
	)
	if !strings.Contains(logOut, "added (session): shipped batch parser (Session)") {
		t.Fatalf("unexpected log output: %q", logOut)
	}

	rawJSON := run("agenda", "today", "--offline", "--json")
	var evs []agendaJSONEvent
	if err := json.Unmarshal([]byte(rawJSON), &evs); err != nil || len(evs) != 2 {
		t.Fatalf("agenda json len=%d err=%v raw=%s", len(evs), err, rawJSON)
	}
	for _, ev := range evs {
		if ev.CalendarID != model.CalendarZettelkasten {
			t.Fatalf("expected calendar %q, got %q", model.CalendarZettelkasten, ev.CalendarID)
		}
		if !strings.HasPrefix(ev.ID, "zk-") {
			t.Fatalf("expected zk- prefix ID, got %q", ev.ID)
		}
	}

	textAgenda := run("agenda", "today", "--offline")
	if !strings.Contains(textAgenda, "Session") {
		t.Fatalf("expected Session label in agenda:\n%s", textAgenda)
	}

	_, cache, err := openStore()
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	defer cache.Close()
	ops, err := cache.PendingOps(context.Background())
	if err != nil {
		t.Fatalf("PendingOps: %v", err)
	}
	if len(ops) != 0 {
		t.Fatalf("expected 0 pending ops for local-only zk items, got %d", len(ops))
	}

	delOut := run("delete", evs[0].ID)
	if !strings.Contains(delOut, "deleted (local):") {
		t.Fatalf("unexpected delete output: %q", delOut)
	}
	ops, err = cache.PendingOps(context.Background())
	if err != nil || len(ops) != 0 {
		t.Fatalf("expected 0 pending ops after local-only delete, got %d err=%v", len(ops), err)
	}
}

func TestRecurringQuickAndDeleteSeriesCLI(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))
	t.Setenv("GOCAL_CREDENTIALS_PATH", filepath.Join(tmp, "missing-creds.json"))
	t.Setenv("GOCAL_TASKS_FILE", filepath.Join(tmp, "todo.txt"))

	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		cmd := newRootCmd()
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("gocal %v: %v (%s)", args, err, out.String())
		}
		return out.String()
	}

	run("quick", "Standup every monday 9am @Zoom")
	rawJSON := run("agenda", "today", "+14d", "--offline", "--json")
	var evs []agendaJSONEvent
	if err := json.Unmarshal([]byte(rawJSON), &evs); err != nil || len(evs) != 1 {
		t.Fatalf("agenda json len=%d err=%v raw=%s", len(evs), err, rawJSON)
	}
	if len(evs[0].Recurrence) != 1 || evs[0].Recurrence[0] != "RRULE:FREQ=WEEKLY;BYDAY=MO" {
		t.Fatalf("unexpected recurrence: %v", evs[0].Recurrence)
	}

	_, cache, err := openStore()
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	base := time.Now().Add(time.Hour)
	err = cache.UpsertEvents(context.Background(), []model.Event{
		{
			CalendarID:  "primary",
			ID:          "cara_1",
			RecurringID: "cara",
			Summary:     "Zoom with Cara",
			Kind:        model.Timed,
			Start:       base,
			End:         base.Add(time.Hour),
			Status:      model.Confirmed,
		},
		{
			CalendarID:  "primary",
			ID:          "cara_2",
			RecurringID: "cara",
			Summary:     "Zoom with Cara",
			Kind:        model.Timed,
			Start:       base.AddDate(0, 0, 7),
			End:         base.AddDate(0, 0, 7).Add(time.Hour),
			Status:      model.Confirmed,
		},
	})
	_ = cache.Close()
	if err != nil {
		t.Fatalf("seed recurring events: %v", err)
	}

	delOut := run("delete", "cara_1", "--series")
	if !strings.Contains(delOut, "deleted (local): Zoom with Cara") {
		t.Fatalf("unexpected delete --series output: %q", delOut)
	}
	afterJSON := run("agenda", "today", "+14d", "--offline", "--json")
	if strings.Contains(afterJSON, "Zoom with Cara") {
		t.Fatalf("expected all Cara instances purged, got:\n%s", afterJSON)
	}
}
