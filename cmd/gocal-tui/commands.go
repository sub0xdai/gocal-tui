package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/sub0xdai/gocal-tui/internal/auth"
	"github.com/sub0xdai/gocal-tui/internal/config"
	"github.com/sub0xdai/gocal-tui/internal/gcal"
	"github.com/sub0xdai/gocal-tui/internal/model"
	"github.com/sub0xdai/gocal-tui/internal/store"
	"github.com/sub0xdai/gocal-tui/internal/sync"
	"github.com/sub0xdai/gocal-tui/internal/tui"
)

const staleThreshold = 15 * time.Minute

func runTUI(ctx context.Context) error {
	paths, cache, err := openStore()
	if err != nil {
		return err
	}
	defer cache.Close()
	if err := ensureDefaultCalendar(ctx, cache); err != nil {
		return err
	}
	var syncer tui.Syncer
	var writer tui.Writer
	if client, err := newGCalClient(ctx, paths); err == nil {
		syncer = sync.New(cache, client).WithQueue(cache, client)
		writer = client
	}
	return tui.Run(ctx, cache, syncer, writer)
}

func newAuthCmd() *cobra.Command {
	var email string
	var credsFile string
	var noBrowser bool
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "run the Google OAuth2 login flow",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			paths, err := loadPaths()
			if err != nil {
				return err
			}
			if credsFile != "" {
				if err := auth.InstallCredentials(credsFile, paths); err != nil {
					return err
				}
			}
			opts := auth.LoginOptions{
				Email:     email,
				NoBrowser: noBrowser,
			}
			return auth.Login(cmd.Context(), paths, opts)
		},
	}
	cmd.Flags().StringVar(&email, "email", "", "Google account email hint for sign-in")
	cmd.Flags().StringVar(&credsFile, "credentials", "", "import Google OAuth Desktop JSON file")
	cmd.Flags().BoolVar(
		&noBrowser,
		"no-browser",
		false,
		"print sign-in URL instead of opening browser",
	)
	return cmd
}

func newAgendaCmd() *cobra.Command {
	var offline bool
	cmd := &cobra.Command{
		Use:   "agenda [start] [end]",
		Short: "print events from the local cache",
		Args:  cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, cache, err := openStore()
			if err != nil {
				return err
			}
			defer cache.Close()
			from, to, err := parseRange(args, time.Now())
			if err != nil {
				return err
			}
			if !offline {
				maybeSyncIfStale(cmd.Context(), paths, cache, time.Now())
			}
			events, err := cache.Events(cmd.Context(), from, to)
			if err != nil {
				return err
			}
			return writeAgenda(cmd.OutOrStdout(), events, time.Local)
		},
	}
	cmd.Flags().BoolVar(&offline, "offline", false, "read only from local cache")
	return cmd
}

func newListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "list calendars",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, cache, err := openStore()
			if err != nil {
				return err
			}
			defer cache.Close()
			if err := ensureDefaultCalendar(cmd.Context(), cache); err != nil {
				return err
			}
			calendars, err := cache.Calendars(cmd.Context())
			if err != nil {
				return err
			}
			return writeCalendars(cmd.OutOrStdout(), calendars)
		},
	}
}

func newQuickCmd() *cobra.Command {
	var calendarID string
	cmd := &cobra.Command{
		Use:   "quick <text>",
		Short: "create an event from natural language",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, cache, err := openStore()
			if err != nil {
				return err
			}
			defer cache.Close()
			client, err := newGCalClient(cmd.Context(), paths)
			if errors.Is(err, auth.ErrTokenMissing) {
				if loginErr := auth.Login(cmd.Context(), paths, auth.LoginOptions{}); loginErr != nil {
					return loginErr
				}
				client, err = newGCalClient(cmd.Context(), paths)
			}
			if err != nil {
				return err
			}
			ev, err := client.QuickAdd(cmd.Context(), calendarID, args[0])
			if err != nil {
				return err
			}
			if err := ensureCalendarRow(cmd.Context(), cache, ev.CalendarID); err != nil {
				return err
			}
			if err := cache.UpsertEvents(cmd.Context(), []model.Event{ev}); err != nil {
				return err
			}
			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"created: %s (%s)\n",
				ev.Summary,
				formatEventTime(ev, time.Local),
			)
			return err
		},
	}
	cmd.Flags().StringVar(&calendarID, "calendar", "primary", "target calendar ID")
	return cmd
}

func newSyncCmd() *cobra.Command {
	var full bool
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "sync Google Calendar into the local cache",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			paths, cache, err := openStore()
			if err != nil {
				return err
			}
			defer cache.Close()
			client, err := newGCalClient(cmd.Context(), paths)
			if errors.Is(err, auth.ErrTokenMissing) {
				if loginErr := auth.Login(cmd.Context(), paths, auth.LoginOptions{}); loginErr != nil {
					return loginErr
				}
				client, err = newGCalClient(cmd.Context(), paths)
			}
			if err != nil {
				return err
			}
			engine := sync.New(cache, client).WithQueue(cache, client)
			var res sync.Result
			if full {
				res, err = engine.Full(cmd.Context())
			} else {
				res, err = engine.Sync(cmd.Context())
			}
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"synced %d calendars, %d events (%d deleted, %d flushed)\n",
				res.Calendars,
				res.Events,
				res.Deleted,
				res.Flushed,
			)
			return err
		},
	}
	cmd.Flags().BoolVar(&full, "full", false, "force a full window sync")
	return cmd
}

func loadPaths() (config.Paths, error) {
	paths, err := config.Load()
	if err != nil {
		return config.Paths{}, err
	}
	if err := paths.EnsureDirs(); err != nil {
		return config.Paths{}, err
	}
	return paths, nil
}

func openStore() (config.Paths, *store.Store, error) {
	paths, err := loadPaths()
	if err != nil {
		return config.Paths{}, nil, err
	}
	cache, err := store.Open(paths.CachePath)
	if err != nil {
		return config.Paths{}, nil, err
	}
	return paths, cache, nil
}

func newGCalClient(ctx context.Context, paths config.Paths) (*gcal.Client, error) {
	httpClient, err := auth.HTTPClient(ctx, paths)
	if err != nil {
		return nil, err
	}
	return gcal.New(ctx, httpClient)
}

func maybeSyncIfStale(
	ctx context.Context,
	paths config.Paths,
	cache *store.Store,
	now time.Time,
) {
	if !isCacheStale(ctx, cache, now) {
		return
	}
	client, err := newGCalClient(ctx, paths)
	if err != nil {
		return
	}
	_, _ = sync.New(cache, client).WithQueue(cache, client).Sync(ctx)
}

func isCacheStale(ctx context.Context, cache *store.Store, now time.Time) bool {
	calendars, err := cache.Calendars(ctx)
	if err != nil || len(calendars) == 0 {
		return true
	}
	for _, cal := range calendars {
		if !cal.Selected {
			continue
		}
		state, err := cache.SyncState(ctx, cal.ID)
		if err != nil || state == nil {
			return true
		}
		if now.Sub(state.SyncedAt) > staleThreshold {
			return true
		}
	}
	return false
}

func ensureDefaultCalendar(ctx context.Context, cache *store.Store) error {
	calendars, err := cache.Calendars(ctx)
	if err != nil || len(calendars) > 0 {
		return err
	}
	return cache.UpsertCalendars(ctx, []model.Calendar{{
		ID:       "primary",
		Summary:  "Personal",
		Primary:  true,
		Selected: true,
	}})
}

func ensureCalendarRow(ctx context.Context, cache *store.Store, calendarID string) error {
	calendars, err := cache.Calendars(ctx)
	if err != nil {
		return err
	}
	for _, cal := range calendars {
		if cal.ID == calendarID {
			return nil
		}
	}
	return cache.UpsertCalendars(ctx, []model.Calendar{{
		ID:       calendarID,
		Summary:  calendarID,
		Selected: true,
	}})
}

func parseRange(args []string, now time.Time) (time.Time, time.Time, error) {
	loc := now.Location()
	startOfToday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	from := startOfToday
	to := startOfToday.AddDate(0, 0, 7)
	if len(args) >= 1 {
		parsed, err := parseTimeArg(args[0], startOfToday, false)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("parse start %q: %w", args[0], err)
		}
		from = parsed
		to = from.AddDate(0, 0, 7)
	}
	if len(args) == 2 {
		parsed, err := parseTimeArg(args[1], startOfToday, true)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("parse end %q: %w", args[1], err)
		}
		to = parsed
	}
	if !to.After(from) {
		return time.Time{}, time.Time{}, errors.New("end time must be after start time")
	}
	return from, to, nil
}

func parseTimeArg(raw string, startOfToday time.Time, endOfDay bool) (time.Time, error) {
	s := strings.TrimSpace(strings.ToLower(raw))
	loc := startOfToday.Location()
	switch s {
	case "today":
		if endOfDay {
			return startOfToday.AddDate(0, 0, 1), nil
		}
		return startOfToday, nil
	case "tomorrow":
		base := startOfToday.AddDate(0, 0, 1)
		if endOfDay {
			return base.AddDate(0, 0, 1), nil
		}
		return base, nil
	}
	if strings.HasPrefix(s, "+") && strings.HasSuffix(s, "d") {
		days, err := strconv.Atoi(s[1 : len(s)-1])
		if err != nil {
			return time.Time{}, err
		}
		base := startOfToday.AddDate(0, 0, days)
		if endOfDay {
			return base.AddDate(0, 0, 1), nil
		}
		return base, nil
	}
	if t, err := time.ParseInLocation("2006-01-02", raw, loc); err == nil {
		if endOfDay {
			return t.AddDate(0, 0, 1), nil
		}
		return t, nil
	}
	return time.Parse(time.RFC3339, raw)
}

func writeCalendars(w io.Writer, calendars []model.Calendar) error {
	if len(calendars) == 0 {
		_, err := fmt.Fprintln(w, "no calendars cached; run 'gocal-tui sync'")
		return err
	}
	for _, cal := range calendars {
		marker := " "
		if cal.Primary {
			marker = "*"
		}
		if _, err := fmt.Fprintf(w, "%s %s (%s)\n", marker, cal.Summary, cal.ID); err != nil {
			return err
		}
	}
	return nil
}

func writeAgenda(w io.Writer, events []model.Event, loc *time.Location) error {
	if len(events) == 0 {
		_, err := fmt.Fprintln(w, "no events")
		return err
	}
	lastDay := ""
	for _, ev := range events {
		day := ev.Start.In(loc).Format("Mon 02 Jan 2006")
		if day != lastDay {
			if lastDay != "" {
				if _, err := fmt.Fprintln(w); err != nil {
					return err
				}
			}
			if _, err := fmt.Fprintln(w, day); err != nil {
				return err
			}
			lastDay = day
		}
		line := fmt.Sprintf("  %-13s %s", formatEventTime(ev, loc), ev.Summary)
		if ev.Location != "" {
			line += fmt.Sprintf(" [%s]", ev.Location)
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return nil
}

func formatEventTime(ev model.Event, loc *time.Location) string {
	if ev.Kind == model.AllDay {
		return "All day"
	}
	return fmt.Sprintf("%s-%s", ev.Start.In(loc).Format("15:04"), ev.End.In(loc).Format("15:04"))
}
