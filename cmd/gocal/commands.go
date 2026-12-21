package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/sub0xdai/gocal-tui/internal/auth"
	"github.com/sub0xdai/gocal-tui/internal/config"
	"github.com/sub0xdai/gocal-tui/internal/gcal"
	"github.com/sub0xdai/gocal-tui/internal/model"
	"github.com/sub0xdai/gocal-tui/internal/nlp"
	"github.com/sub0xdai/gocal-tui/internal/store"
	"github.com/sub0xdai/gocal-tui/internal/sync"
	"github.com/sub0xdai/gocal-tui/internal/tui"
)

const staleThreshold = 15 * time.Minute

type tuiLaunchOpts struct {
	theme   string
	view    string
	date    string
	backlog bool
}

func validateViewFlag(raw string) error {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "day", "d", "1", "week", "w", "2", "month", "m", "3":
		return nil
	default:
		return fmt.Errorf("invalid --view %q (want day, week, or month)", raw)
	}
}

func validateDateFlag(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	now := time.Now()
	startOfToday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	if _, err := parseTimeArg(raw, startOfToday, false); err != nil {
		return fmt.Errorf("invalid --date %q: %w", raw, err)
	}
	return nil
}

func validateAgendaFormatFlag(raw string) error {
	_, err := resolveAgendaFormat(raw, false, false)
	return err
}

func runTUI(ctx context.Context, launch tuiLaunchOpts) error {
	if err := validateViewFlag(launch.view); err != nil {
		return err
	}
	paths, cache, err := openStore()
	if err != nil {
		return err
	}
	defer cache.Close()
	if err := ensureDefaultCalendar(ctx, cache); err != nil {
		return err
	}
	var initialDate time.Time
	if strings.TrimSpace(launch.date) != "" {
		now := time.Now()
		startOfToday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
		parsed, parseErr := parseTimeArg(launch.date, startOfToday, false)
		if parseErr != nil {
			return fmt.Errorf("invalid --date %q: %w", launch.date, parseErr)
		}
		initialDate = parsed
	}
	var syncer tui.Syncer
	var writer tui.Writer
	if client, err := newGCalClient(ctx, paths); err == nil {
		syncer = sync.New(cache, client).WithQueue(cache, client)
		writer = client
	}
	settings, _ := config.LoadSettings(paths.ConfigPath)
	themeID := resolveTheme(paths.ConfigPath, launch.theme)
	todoPath := store.ResolveLegacyTodoPath(settings.TodoFile, paths.DataDir)
	watchPaths := []string{paths.CachePath, paths.CachePath + "-wal"}
	if todoPath != "" {
		watchPaths = append(watchPaths, todoPath)
	}
	opts := tui.Options{
		Theme: themeID,
		SaveTheme: func(id string) error {
			cur, err := config.LoadSettings(paths.ConfigPath)
			if err != nil {
				cur = settings
			}
			cur.Theme = id
			return config.SaveSettings(paths.ConfigPath, cur)
		},
		ShowBacklog: launch.backlog,
		Editor:      settings.Editor,
		InitialView: launch.view,
		InitialDate: initialDate,
		WatchPaths:  watchPaths,
		OnWatchChange: func() {
			if todoPath != "" {
				_, _ = cache.SyncTodoFile(ctx, todoPath, "primary", time.Local)
			}
		},
	}
	return tui.Run(ctx, cache, syncer, writer, opts)
}

func resolveTheme(configPath, flagVal string) string {
	if s := strings.TrimSpace(flagVal); s != "" {
		return s
	}
	settings, err := config.LoadSettings(configPath)
	if err != nil {
		return ""
	}
	return settings.Theme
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
	format := "text"
	var asJSON bool
	var asMarkdown bool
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
			outFmt, err := resolveAgendaFormat(format, asJSON, asMarkdown)
			if err != nil {
				return err
			}
			switch outFmt {
			case "json":
				return writeAgendaJSON(cmd.OutOrStdout(), events, time.Local)
			case "markdown":
				return writeAgendaMarkdown(cmd.OutOrStdout(), events, time.Local)
			default:
				return writeAgenda(cmd.OutOrStdout(), events, time.Local)
			}
		},
	}
	cmd.Flags().BoolVar(&offline, "offline", false, "read only from local cache")
	cmd.Flags().Var(
		&validatedStringValue{dst: &format, validate: validateAgendaFormatFlag},
		"format",
		"output format: text, json, or markdown",
	)
	cmd.Flags().BoolVar(&asJSON, "json", false, "output events as JSON")
	cmd.Flags().BoolVar(&asMarkdown, "markdown", false, "output events as Markdown")
	return cmd
}

func newNextCmd() *cobra.Command {
	var short bool
	var asJSON bool
	var offline bool
	cmd := &cobra.Command{
		Use:   "next",
		Short: "print the current or next upcoming event",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			paths, cache, err := openStore()
			if err != nil {
				return err
			}
			defer cache.Close()
			now := time.Now()
			if !offline {
				maybeSyncIfStale(cmd.Context(), paths, cache, now)
			}
			events, err := cache.Events(cmd.Context(), now.Add(-12*time.Hour), now.Add(24*time.Hour))
			if err != nil {
				return err
			}
			ev, active := findNextOrActiveEvent(events, now)
			return writeNextEvent(cmd.OutOrStdout(), ev, active, now, time.Local, short, asJSON)
		},
	}
	cmd.Flags().BoolVar(&short, "short", false, "compact one-line format for statuslines")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output as JSON")
	cmd.Flags().BoolVar(&offline, "offline", true, "read only from local cache")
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
	var localOnly bool
	var session bool
	var done bool
	var extraTags []string
	var note string
	cmd := &cobra.Command{
		Use:   "quick <text>",
		Short: "create a scheduled or backlog item from plain English",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			now := time.Now()
			parsed, err := nlp.ParseItem(args[0], now, now, time.Local)
			if err != nil {
				return err
			}
			paths, cache, err := openStore()
			if err != nil {
				return err
			}
			defer cache.Close()
			if err := ensureCalendarRow(cmd.Context(), cache, calendarID); err != nil {
				return err
			}
			ev := applyQuickOptions(
				parsed.Event, calendarID, session, done, extraTags, note, now, time.Local,
			)
			if ev.Kind == model.Unscheduled {
				ev.ID = fmt.Sprintf("local-%d", now.UnixNano())
				if err := cache.UpsertEvents(cmd.Context(), []model.Event{ev}); err != nil {
					return err
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "added (backlog): %s\n", ev.Summary)
				return err
			}
			if localOnly || model.IsLocalOnlyCalendar(ev.CalendarID) {
				return saveLocalOnlyQuickEvent(cmd.Context(), cmd.OutOrStdout(), cache, ev, now)
			}
			return saveQuickEvent(cmd.Context(), cmd.OutOrStdout(), paths, cache, ev, now)
		},
	}
	cmd.Flags().StringVar(&calendarID, "calendar", "primary", "target calendar ID")
	cmd.Flags().BoolVar(&localOnly, "local", false, "keep item local-only without Google sync")
	cmd.Flags().BoolVar(&session, "session", false, "default unscheduled item to today's session")
	cmd.Flags().BoolVar(&done, "done", false, "mark item completed on creation")
	cmd.Flags().StringArrayVar(&extraTags, "tag", nil, "attach tag (repeatable)")
	cmd.Flags().StringVar(&note, "note", "", "attach provenance or description note")
	return cmd
}

func applyQuickOptions(
	ev model.Event,
	calendarID string,
	session, done bool,
	extraTags []string,
	note string,
	now time.Time,
	loc *time.Location,
) model.Event {
	ev.CalendarID = calendarID
	ev.Done = done
	if session && ev.Kind == model.Unscheduled {
		localNow := now.In(loc)
		day := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)
		ev.Kind = model.AllDay
		ev.Start = day
		ev.End = day.AddDate(0, 0, 1)
	}
	ev.Tags = mergeTags(ev.Tags, extraTags)
	if trimmed := strings.TrimSpace(note); trimmed != "" {
		if strings.TrimSpace(ev.Description) == "" {
			ev.Description = trimmed
		} else {
			ev.Description = ev.Description + "\n" + trimmed
		}
	}
	return ev
}

func mergeTags(existing, extra []string) []string {
	if len(extra) == 0 {
		return existing
	}
	seen := make(map[string]struct{}, len(existing)+len(extra))
	out := make([]string, 0, len(existing)+len(extra))
	for _, raw := range append(append([]string(nil), existing...), extra...) {
		tag := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "#"))
		if tag == "" {
			continue
		}
		if _, dup := seen[tag]; dup {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
	}
	return out
}

func saveLocalOnlyQuickEvent(
	ctx context.Context,
	w io.Writer,
	cache *store.Store,
	ev model.Event,
	now time.Time,
) error {
	prefix := "local"
	if ev.CalendarID == model.CalendarZettelkasten {
		prefix = "zk"
	}
	ev.ID = fmt.Sprintf("%s-%d", prefix, now.UnixNano())
	if err := cache.UpsertEvents(ctx, []model.Event{ev}); err != nil {
		return err
	}
	_, err := fmt.Fprintf(
		w,
		"added (session): %s (%s)\n",
		ev.Summary,
		formatEventTime(ev, time.Local),
	)
	return err
}

func saveQuickEvent(
	ctx context.Context,
	w io.Writer,
	paths config.Paths,
	cache *store.Store,
	ev model.Event,
	now time.Time,
) error {
	client, err := newGCalClient(ctx, paths)
	if err == nil {
		created, insertErr := client.Insert(ctx, ev)
		if insertErr != nil {
			return insertErr
		}
		if err := cache.UpsertEvents(ctx, []model.Event{created}); err != nil {
			return err
		}
		_, err = fmt.Fprintf(
			w,
			"created: %s (%s)\n",
			created.Summary,
			formatEventTime(created, time.Local),
		)
		return err
	}
	if !errors.Is(err, auth.ErrTokenMissing) && !errors.Is(err, auth.ErrCredentialsMissing) {
		return err
	}
	ev.ID = fmt.Sprintf("local-%d", now.UnixNano())
	if err := cache.UpsertEvents(ctx, []model.Event{ev}); err != nil {
		return err
	}
	_, err = cache.EnqueueOp(ctx, model.PendingOp{
		Kind:       model.OpCreate,
		CalendarID: ev.CalendarID,
		EventID:    ev.ID,
		Event:      ev,
		CreatedAt:  now.UTC(),
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(
		w,
		"created (local): %s (%s)\n",
		ev.Summary,
		formatEventTime(ev, time.Local),
	)
	return err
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
	ctx := context.Background()
	if err := ensureDefaultCalendar(ctx, cache); err == nil {
		settings, _ := config.LoadSettings(paths.ConfigPath)
		todoPath := store.ResolveLegacyTodoPath(settings.TodoFile, paths.DataDir)
		_, _ = cache.SyncTodoFile(ctx, todoPath, "primary", time.Local)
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
		if !cal.Selected || model.IsLocalOnlyCalendar(cal.ID) {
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
	summary := calendarID
	if calendarID == model.CalendarZettelkasten {
		summary = "Zettelkasten"
	}
	return cache.UpsertCalendars(ctx, []model.Calendar{{
		ID:       calendarID,
		Summary:  summary,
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
		_, err := fmt.Fprintln(w, "no calendars cached; run 'gocal sync'")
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
		if ev.CalendarID == model.CalendarZettelkasten {
			return "Session"
		}
		return "All day"
	}
	return fmt.Sprintf("%s-%s", ev.Start.In(loc).Format("15:04"), ev.End.In(loc).Format("15:04"))
}

func resolveAgendaFormat(format string, asJSON, asMarkdown bool) (string, error) {
	if asJSON && asMarkdown {
		return "", errors.New("cannot combine --json and --markdown")
	}
	if asJSON {
		return "json", nil
	}
	if asMarkdown {
		return "markdown", nil
	}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "text":
		return "text", nil
	case "json":
		return "json", nil
	case "markdown", "md":
		return "markdown", nil
	default:
		return "", fmt.Errorf("unknown format %q (want text, json, or markdown)", format)
	}
}

type agendaJSONEvent struct {
	ID          string   `json:"id"`
	CalendarID  string   `json:"calendar_id"`
	Summary     string   `json:"summary"`
	Kind        string   `json:"kind,omitempty"`
	Start       string   `json:"start,omitempty"`
	End         string   `json:"end,omitempty"`
	AllDay      bool     `json:"all_day"`
	Done        bool     `json:"done,omitempty"`
	Location    string   `json:"location,omitempty"`
	MeetingLink string   `json:"meeting_link,omitempty"`
	HTMLLink    string   `json:"html_link,omitempty"`
	Priority    string   `json:"priority,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	RecurringID string   `json:"recurring_id,omitempty"`
	Recurrence  []string `json:"recurrence,omitempty"`
	Description string   `json:"description,omitempty"`
}

func toAgendaJSONEvent(ev model.Event, loc *time.Location) agendaJSONEvent {
	var startStr, endStr string
	if ev.Kind != model.Unscheduled && !ev.Start.IsZero() {
		startStr = ev.Start.In(loc).Format(time.RFC3339)
		endStr = ev.End.In(loc).Format(time.RFC3339)
	}
	return agendaJSONEvent{
		ID:          ev.ID,
		CalendarID:  ev.CalendarID,
		Summary:     ev.Summary,
		Kind:        string(ev.Kind),
		Start:       startStr,
		End:         endStr,
		AllDay:      ev.Kind == model.AllDay,
		Done:        ev.Done,
		Location:    ev.Location,
		MeetingLink: ev.MeetingLink,
		HTMLLink:    ev.HTMLLink,
		Priority:    ev.Priority.Label(),
		Tags:        ev.Tags,
		RecurringID: ev.RecurringID,
		Recurrence:  ev.Recurrence,
		Description: ev.Description,
	}
}

func writeAgendaJSON(w io.Writer, events []model.Event, loc *time.Location) error {
	out := make([]agendaJSONEvent, 0, len(events))
	for _, ev := range events {
		out = append(out, toAgendaJSONEvent(ev, loc))
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func writeAgendaMarkdown(w io.Writer, events []model.Event, loc *time.Location) error {
	if len(events) == 0 {
		_, err := fmt.Fprintln(w, "_No events_")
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
			if _, err := fmt.Fprintf(w, "## %s\n", day); err != nil {
				return err
			}
			lastDay = day
		}
		line := fmt.Sprintf("- %s %s", formatEventTime(ev, loc), ev.Summary)
		if ev.Location != "" {
			line += fmt.Sprintf(" (%s)", ev.Location)
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return nil
}

func findNextOrActiveEvent(events []model.Event, now time.Time) (*model.Event, bool) {
	sorted := append([]model.Event(nil), events...)
	sort.Slice(sorted, func(i, j int) bool {
		if !sorted[i].Start.Equal(sorted[j].Start) {
			return sorted[i].Start.Before(sorted[j].Start)
		}
		return sorted[i].ID < sorted[j].ID
	})
	var upcoming *model.Event
	cutoff := now.Add(24 * time.Hour)
	for i := range sorted {
		ev := sorted[i]
		if ev.Status == model.Cancelled || ev.Kind == model.AllDay {
			continue
		}
		if !ev.Start.After(now) && ev.End.After(now) {
			return &ev, true
		}
		if ev.Start.After(now) && !ev.Start.After(cutoff) && upcoming == nil {
			evCopy := ev
			upcoming = &evCopy
		}
	}
	return upcoming, false
}

type nextJSONOutput struct {
	Active  bool             `json:"active"`
	Minutes int              `json:"minutes"`
	Event   *agendaJSONEvent `json:"event,omitempty"`
}

func writeNextEvent(
	w io.Writer,
	ev *model.Event,
	active bool,
	now time.Time,
	loc *time.Location,
	short, asJSON bool,
) error {
	if asJSON {
		out := nextJSONOutput{}
		if ev != nil {
			je := toAgendaJSONEvent(*ev, loc)
			out.Active = active
			out.Minutes = nextMinutes(*ev, active, now)
			out.Event = &je
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}
	if ev == nil {
		if short {
			return nil
		}
		_, err := fmt.Fprintln(w, "no upcoming events")
		return err
	}
	rel := formatRelMinutes(nextMinutes(*ev, active, now), active)
	if short {
		prefix := ev.Start.In(loc).Format("15:04")
		if active {
			prefix = "NOW"
		}
		_, err := fmt.Fprintf(w, "%s %s (%s)\n", prefix, ev.Summary, rel)
		return err
	}
	label := "next"
	if active {
		label = "now"
	}
	_, err := fmt.Fprintf(
		w,
		"%s: %s (%s, %s)\n",
		label,
		ev.Summary,
		formatEventTime(*ev, loc),
		rel,
	)
	return err
}

func nextMinutes(ev model.Event, active bool, now time.Time) int {
	var d time.Duration
	if active {
		d = ev.End.Sub(now)
	} else {
		d = ev.Start.Sub(now)
	}
	mins := int(d.Round(time.Minute) / time.Minute)
	if mins < 1 {
		return 1
	}
	return mins
}

func formatRelMinutes(mins int, active bool) string {
	var span string
	if mins >= 60 {
		h := mins / 60
		m := mins % 60
		if m == 0 {
			span = fmt.Sprintf("%dh", h)
		} else {
			span = fmt.Sprintf("%dh%dm", h, m)
		}
	} else {
		span = fmt.Sprintf("%dm", mins)
	}
	if active {
		return span + " left"
	}
	return "in " + span
}
