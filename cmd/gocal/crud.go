package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/sub0xdai/gocal-tui/internal/auth"
	"github.com/sub0xdai/gocal-tui/internal/config"
	"github.com/sub0xdai/gocal-tui/internal/eventdoc"
	"github.com/sub0xdai/gocal-tui/internal/model"
	"github.com/sub0xdai/gocal-tui/internal/store"
	"github.com/sub0xdai/gocal-tui/internal/todotxt"
	"github.com/sub0xdai/gocal-tui/internal/tui"
)

func lookupEvent(
	ctx context.Context,
	cache *store.Store,
	calendarID, eventID string,
) (model.Event, error) {
	if strings.TrimSpace(calendarID) != "" {
		return cache.Event(ctx, calendarID, eventID)
	}
	return cache.EventByID(ctx, eventID)
}

func newShowCmd() *cobra.Command {
	var calendarID string
	var asJSON bool
	var asMarkdown bool
	cmd := &cobra.Command{
		Use:   "show <event-id>",
		Short: "print details for a single event",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, cache, err := openStore()
			if err != nil {
				return err
			}
			defer cache.Close()
			ev, err := lookupEvent(cmd.Context(), cache, calendarID, args[0])
			if err != nil {
				return err
			}
			if asJSON && asMarkdown {
				return errors.New("cannot combine --json and --markdown")
			}
			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(toAgendaJSONEvent(ev, time.Local))
			}
			if asMarkdown {
				_, err = fmt.Fprint(cmd.OutOrStdout(), eventdoc.Encode(ev, time.Local))
				return err
			}
			return writeEventDetail(cmd.OutOrStdout(), ev, time.Local)
		},
	}
	cmd.Flags().StringVar(&calendarID, "calendar", "", "calendar ID (optional if event ID is unique)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output event as JSON")
	cmd.Flags().BoolVar(&asMarkdown, "markdown", false, "output event as YAML+Markdown document")
	return cmd
}

func writeEventDetail(w io.Writer, ev model.Event, loc *time.Location) error {
	if _, err := fmt.Fprintf(w, "%s\n", ev.Summary); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(
		w,
		"  when:     %s %s\n",
		ev.Start.In(loc).Format("Mon 02 Jan 2006"),
		formatEventTime(ev, loc),
	); err != nil {
		return err
	}
	if ev.Location != "" {
		if _, err := fmt.Fprintf(w, "  location: %s\n", ev.Location); err != nil {
			return err
		}
	}
	if ev.MeetingLink != "" {
		if _, err := fmt.Fprintf(w, "  meeting:  %s\n", ev.MeetingLink); err != nil {
			return err
		}
	}
	if ev.Description != "" {
		if _, err := fmt.Fprintf(w, "\n%s\n", ev.Description); err != nil {
			return err
		}
	}
	return nil
}

func newEditCmd() *cobra.Command {
	var calendarID string
	cmd := &cobra.Command{
		Use:   "edit <event-id>",
		Short: "edit an event in $EDITOR as YAML+Markdown",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, cache, err := openStore()
			if err != nil {
				return err
			}
			defer cache.Close()
			prev, err := lookupEvent(cmd.Context(), cache, calendarID, args[0])
			if err != nil {
				return err
			}
			settings, _ := config.LoadSettings(paths.ConfigPath)
			raw, err := tui.EditTextInEditor(
				cmd.Context(),
				eventdoc.Encode(prev, time.Local),
				settings.Editor,
			)
			if err != nil {
				return err
			}
			updated, err := eventdoc.Decode(prev, raw, time.Local)
			if err != nil {
				return err
			}
			if eventdoc.EqualEditable(prev, updated) {
				_, err = fmt.Fprintln(cmd.OutOrStdout(), "unchanged")
				return err
			}
			return saveEventUpdate(cmd.Context(), cmd.OutOrStdout(), paths, cache, updated, time.Now())
		},
	}
	cmd.Flags().StringVar(&calendarID, "calendar", "", "calendar ID (optional if event ID is unique)")
	return cmd
}

func saveEventUpdate(
	ctx context.Context,
	w io.Writer,
	paths config.Paths,
	cache *store.Store,
	ev model.Event,
	now time.Time,
) error {
	if strings.HasPrefix(ev.ID, "local-") {
		return saveLocalEventUpdate(ctx, w, cache, ev, now)
	}
	client, err := newGCalClient(ctx, paths)
	if err == nil {
		saved, patchErr := client.Patch(ctx, ev)
		if patchErr != nil {
			return patchErr
		}
		if err := cache.UpsertEvents(ctx, []model.Event{saved}); err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "updated: %s (%s)\n", saved.Summary, formatEventTime(saved, time.Local))
		return err
	}
	if !errors.Is(err, auth.ErrTokenMissing) && !errors.Is(err, auth.ErrCredentialsMissing) {
		return err
	}
	return saveLocalEventUpdate(ctx, w, cache, ev, now)
}

func saveLocalEventUpdate(
	ctx context.Context,
	w io.Writer,
	cache *store.Store,
	ev model.Event,
	now time.Time,
) error {
	if err := cache.UpsertEvents(ctx, []model.Event{ev}); err != nil {
		return err
	}
	_, err := cache.EnqueueOp(ctx, model.PendingOp{
		Kind:       model.OpUpdate,
		CalendarID: ev.CalendarID,
		EventID:    ev.ID,
		Event:      ev,
		CreatedAt:  now.UTC(),
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "updated (local): %s (%s)\n", ev.Summary, formatEventTime(ev, time.Local))
	return err
}

func newDeleteCmd() *cobra.Command {
	var calendarID string
	cmd := &cobra.Command{
		Use:   "delete <event-id>",
		Short: "delete an event from local cache and Google Calendar",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, cache, err := openStore()
			if err != nil {
				return err
			}
			defer cache.Close()
			ev, err := lookupEvent(cmd.Context(), cache, calendarID, args[0])
			if err != nil {
				return err
			}
			return deleteEventCLI(cmd.Context(), cmd.OutOrStdout(), paths, cache, ev, time.Now())
		},
	}
	cmd.Flags().StringVar(&calendarID, "calendar", "", "calendar ID (optional if event ID is unique)")
	return cmd
}

func deleteEventCLI(
	ctx context.Context,
	w io.Writer,
	paths config.Paths,
	cache *store.Store,
	ev model.Event,
	now time.Time,
) error {
	if strings.HasPrefix(ev.ID, "local-") {
		return deleteLocalEventCLI(ctx, w, cache, ev, now)
	}
	client, err := newGCalClient(ctx, paths)
	if err == nil {
		if delErr := client.Delete(ctx, ev.CalendarID, ev.ID); delErr != nil {
			return delErr
		}
		if err := cache.DeleteEvent(ctx, ev.CalendarID, ev.ID); err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "deleted: %s\n", ev.Summary)
		return err
	}
	if !errors.Is(err, auth.ErrTokenMissing) && !errors.Is(err, auth.ErrCredentialsMissing) {
		return err
	}
	return deleteLocalEventCLI(ctx, w, cache, ev, now)
}

func deleteLocalEventCLI(
	ctx context.Context,
	w io.Writer,
	cache *store.Store,
	ev model.Event,
	now time.Time,
) error {
	if err := cache.DeleteEvent(ctx, ev.CalendarID, ev.ID); err != nil {
		return err
	}
	_, err := cache.EnqueueOp(ctx, model.PendingOp{
		Kind:       model.OpDelete,
		CalendarID: ev.CalendarID,
		EventID:    ev.ID,
		Event:      ev,
		CreatedAt:  now.UTC(),
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "deleted (local): %s\n", ev.Summary)
	return err
}

func newOpenCmd() *cobra.Command {
	var calendarID string
	var printOnly bool
	cmd := &cobra.Command{
		Use:   "open <event-id>",
		Short: "open an event's meeting or calendar link",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, cache, err := openStore()
			if err != nil {
				return err
			}
			defer cache.Close()
			ev, err := lookupEvent(cmd.Context(), cache, calendarID, args[0])
			if err != nil {
				return err
			}
			link := strings.TrimSpace(ev.MeetingLink)
			if link == "" {
				link = strings.TrimSpace(ev.HTMLLink)
			}
			if link == "" {
				return errors.New("event has no meeting or calendar link")
			}
			if printOnly {
				_, err = fmt.Fprintln(cmd.OutOrStdout(), link)
				return err
			}
			bin := "xdg-open"
			if runtime.GOOS == "darwin" {
				bin = "open"
			}
			return exec.Command(bin, link).Start()
		},
	}
	cmd.Flags().StringVar(&calendarID, "calendar", "", "calendar ID (optional if event ID is unique)")
	cmd.Flags().BoolVar(&printOnly, "print", false, "print the URL instead of opening it")
	return cmd
}

func openTodoStore() (*todotxt.Store, error) {
	paths, err := loadPaths()
	if err != nil {
		return nil, err
	}
	settings, _ := config.LoadSettings(paths.ConfigPath)
	return todotxt.New(todotxt.ResolvePath(settings.TodoFile, paths.DataDir)), nil
}

func newTodoCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "todo",
		Short: "manage todo.txt tasks",
	}
	cmd.AddCommand(
		newTodoListCmd(),
		newTodoAddCmd(),
		newTodoDoneCmd(),
		newTodoPathCmd(),
	)
	return cmd
}

func newTodoListCmd() *cobra.Command {
	var asJSON bool
	var all bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "list tasks from todo.txt",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ts, err := openTodoStore()
			if err != nil {
				return err
			}
			items, err := ts.List(cmd.Context())
			if errors.Is(err, todotxt.ErrNotFound) {
				items = nil
			} else if err != nil {
				return err
			}
			out := make([]model.Task, 0, len(items))
			for _, t := range items {
				if !all && t.Done {
					continue
				}
				out = append(out, t)
			}
			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(out)
			}
			for _, t := range out {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%d: %s\n", t.Line, t.Raw); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output tasks as JSON")
	cmd.Flags().BoolVar(&all, "all", false, "include completed tasks")
	return cmd
}

func newTodoAddCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "add <text>",
		Short: "append a task to todo.txt",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ts, err := openTodoStore()
			if err != nil {
				return err
			}
			task, err := ts.Add(cmd.Context(), strings.Join(args, " "))
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%d: %s\n", task.Line, task.Raw)
			return err
		},
	}
}

func newTodoDoneCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "done <line>",
		Short: "mark a todo.txt task line done",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			line, err := strconv.Atoi(args[0])
			if err != nil || line < 1 {
				return fmt.Errorf("invalid line number %q", args[0])
			}
			ts, err := openTodoStore()
			if err != nil {
				return err
			}
			if err := ts.Done(cmd.Context(), line); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "done: line %d\n", line)
			return err
		},
	}
}

func newTodoPathCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "path",
		Short: "print resolved todo.txt file path",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ts, err := openTodoStore()
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), ts.Path())
			return err
		},
	}
}
