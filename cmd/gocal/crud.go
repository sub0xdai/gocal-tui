package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/sub0xdai/gocal-tui/internal/auth"
	"github.com/sub0xdai/gocal-tui/internal/config"
	"github.com/sub0xdai/gocal-tui/internal/eventdoc"
	"github.com/sub0xdai/gocal-tui/internal/model"
	"github.com/sub0xdai/gocal-tui/internal/nlp"
	"github.com/sub0xdai/gocal-tui/internal/store"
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

func newBacklogCmd() *cobra.Command {
	var asJSON bool
	var asMarkdown bool
	var all bool
	cmd := &cobra.Command{
		Use:   "backlog",
		Short: "list unscheduled items",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if asJSON && asMarkdown {
				return errors.New("cannot combine --json and --markdown")
			}
			_, cache, err := openStore()
			if err != nil {
				return err
			}
			defer cache.Close()
			items, err := cache.UnscheduledEvents(cmd.Context(), all)
			if err != nil {
				return err
			}
			if asJSON {
				return writeAgendaJSON(cmd.OutOrStdout(), items, time.Local)
			}
			if asMarkdown {
				return writeBacklogMarkdown(cmd.OutOrStdout(), items)
			}
			return writeBacklogText(cmd.OutOrStdout(), items)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output backlog as JSON")
	cmd.Flags().BoolVar(&asMarkdown, "markdown", false, "output backlog as Markdown checklist")
	cmd.Flags().BoolVar(&all, "all", false, "include completed items")
	return cmd
}

func writeBacklogText(w io.Writer, items []model.Event) error {
	if len(items) == 0 {
		_, err := fmt.Fprintln(w, "no backlog items")
		return err
	}
	for _, ev := range items {
		box := "[ ]"
		if ev.IsRecurring() {
		recLabel := nlp.FormatRecurrence(ev.Recurrence)
		if recLabel == "" {
			recLabel = "recurring series"
		}
		if _, err := fmt.Fprintf(w, "  repeat:   %s\n", recLabel); err != nil {
			return err
		}
	}
	if ev.CalendarID == model.CalendarZettelkasten {
		if _, err := fmt.Fprintln(w, "  source:   Zettelkasten (local)"); err != nil {
			return err
		}
	}
	if ev.Done {
			box = "[x]"
		}
		prio := ""
		if lbl := ev.Priority.Label(); lbl != "" {
			prio = " [" + lbl + "]"
		}
		if _, err := fmt.Fprintf(w, "%s%s %s (%s)\n", box, prio, ev.Summary, ev.ID); err != nil {
			return err
		}
	}
	return nil
}

func writeBacklogMarkdown(w io.Writer, items []model.Event) error {
	if len(items) == 0 {
		_, err := fmt.Fprintln(w, "_No backlog items_")
		return err
	}
	for _, ev := range items {
		box := "[ ]"
		if ev.IsRecurring() {
		recLabel := nlp.FormatRecurrence(ev.Recurrence)
		if recLabel == "" {
			recLabel = "recurring series"
		}
		if _, err := fmt.Fprintf(w, "  repeat:   %s\n", recLabel); err != nil {
			return err
		}
	}
	if ev.CalendarID == model.CalendarZettelkasten {
		if _, err := fmt.Fprintln(w, "  source:   Zettelkasten (local)"); err != nil {
			return err
		}
	}
	if ev.Done {
			box = "[x]"
		}
		if _, err := fmt.Fprintf(w, "- %s %s\n", box, ev.Summary); err != nil {
			return err
		}
	}
	return nil
}

func newShowCmd() *cobra.Command {
	var calendarID string
	var asJSON bool
	var asMarkdown bool
	cmd := &cobra.Command{
		Use:   "show <item-id>",
		Short: "print details for a single item",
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
	cmd.Flags().StringVar(&calendarID, "calendar", "", "calendar ID (optional if item ID is unique)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output item as JSON")
	cmd.Flags().BoolVar(&asMarkdown, "markdown", false, "output item as YAML+Markdown document")
	return cmd
}

func writeEventDetail(w io.Writer, ev model.Event, loc *time.Location) error {
	if _, err := fmt.Fprintf(w, "%s\n", ev.Summary); err != nil {
		return err
	}
	when := "Unscheduled (Backlog)"
	if ev.Kind != model.Unscheduled {
		when = fmt.Sprintf(
			"%s %s",
			ev.Start.In(loc).Format("Mon 02 Jan 2006"),
			formatEventTime(ev, loc),
		)
	}
	if _, err := fmt.Fprintf(w, "  when:     %s\n", when); err != nil {
		return err
	}
	if ev.IsRecurring() {
		recLabel := nlp.FormatRecurrence(ev.Recurrence)
		if recLabel == "" {
			recLabel = "recurring series"
		}
		if _, err := fmt.Fprintf(w, "  repeat:   %s\n", recLabel); err != nil {
			return err
		}
	}
	if ev.CalendarID == model.CalendarZettelkasten {
		if _, err := fmt.Fprintln(w, "  source:   Zettelkasten (local)"); err != nil {
			return err
		}
	}
	if ev.Done {
		if _, err := fmt.Fprintln(w, "  done:     true"); err != nil {
			return err
		}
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
		Use:   "edit <item-id>",
		Short: "edit an item in $EDITOR as YAML+Markdown",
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
			return saveEventUpdate(
				cmd.Context(),
				cmd.OutOrStdout(),
				paths,
				cache,
				prev,
				updated,
				time.Now(),
			)
		},
	}
	cmd.Flags().StringVar(&calendarID, "calendar", "", "calendar ID (optional if item ID is unique)")
	return cmd
}

func saveEventUpdate(
	ctx context.Context,
	w io.Writer,
	paths config.Paths,
	cache *store.Store,
	prev, ev model.Event,
	now time.Time,
) error {
	if ev.Kind == model.Unscheduled || model.IsLocalOnlyCalendar(ev.CalendarID) {
		if err := cache.UpsertEvents(ctx, []model.Event{ev}); err != nil {
			return err
		}
		if prev.Done != ev.Done {
			if err := cache.SetEventDone(ctx, ev.CalendarID, ev.ID, ev.Done); err != nil {
				return err
			}
		}
		label := "backlog"
		if model.IsLocalOnlyCalendar(ev.CalendarID) {
			label = "local"
		}
		_, err := fmt.Fprintf(w, "updated (%s): %s\n", label, ev.Summary)
		return err
	}
	if strings.HasPrefix(ev.ID, "local-") {
		return saveLocalEventUpdate(ctx, w, cache, prev, ev, now)
	}
	client, err := newGCalClient(ctx, paths)
	if err == nil {
		saved, patchErr := client.Patch(ctx, ev)
		if patchErr != nil {
			return patchErr
		}
		saved.Done = ev.Done
		if err := cache.UpsertEvents(ctx, []model.Event{saved}); err != nil {
			return err
		}
		if prev.Done != ev.Done {
			if err := cache.SetEventDone(ctx, saved.CalendarID, saved.ID, ev.Done); err != nil {
				return err
			}
		}
		_, err = fmt.Fprintf(w, "updated: %s (%s)\n", saved.Summary, formatEventTime(saved, time.Local))
		return err
	}
	if !errors.Is(err, auth.ErrTokenMissing) && !errors.Is(err, auth.ErrCredentialsMissing) {
		return err
	}
	return saveLocalEventUpdate(ctx, w, cache, prev, ev, now)
}

func saveLocalEventUpdate(
	ctx context.Context,
	w io.Writer,
	cache *store.Store,
	prev, ev model.Event,
	now time.Time,
) error {
	if err := cache.UpsertEvents(ctx, []model.Event{ev}); err != nil {
		return err
	}
	if prev.Done != ev.Done {
		if err := cache.SetEventDone(ctx, ev.CalendarID, ev.ID, ev.Done); err != nil {
			return err
		}
	}
	opKind := model.OpUpdate
	if prev.Kind == model.Unscheduled {
		opKind = model.OpCreate
	}
	_, err := cache.EnqueueOp(ctx, model.PendingOp{
		Kind:       opKind,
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

func newDoneCmd() *cobra.Command {
	var calendarID string
	var undo bool
	cmd := &cobra.Command{
		Use:   "done <item-id>",
		Short: "mark an item completed (or --undo to reopen)",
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
			if err := cache.SetEventDone(cmd.Context(), ev.CalendarID, ev.ID, !undo); err != nil {
				return err
			}
			verb := "done"
			if undo {
				verb = "reopened"
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", verb, ev.Summary)
			return err
		},
	}
	cmd.Flags().StringVar(&calendarID, "calendar", "", "calendar ID (optional if item ID is unique)")
	cmd.Flags().BoolVar(&undo, "undo", false, "reopen item instead of marking done")
	return cmd
}

func newDeleteCmd() *cobra.Command {
	var calendarID string
	var series bool
	cmd := &cobra.Command{
		Use:   "delete <item-id>",
		Short: "delete an item from local cache and Google Calendar",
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
			if series && ev.RecurringID != "" {
				ev.ID = ev.RecurringID
			}
			return deleteEventCLI(cmd.Context(), cmd.OutOrStdout(), paths, cache, ev, time.Now())
		},
	}
	cmd.Flags().StringVar(&calendarID, "calendar", "", "calendar ID (optional if item ID is unique)")
	cmd.Flags().BoolVar(&series, "series", false, "delete the entire recurring series")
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
	if ev.Kind == model.Unscheduled || model.IsLocalOnlyCalendar(ev.CalendarID) {
		if err := cache.DeleteEvent(ctx, ev.CalendarID, ev.ID); err != nil {
			return err
		}
		label := "backlog"
		if model.IsLocalOnlyCalendar(ev.CalendarID) {
			label = "local"
		}
		_, err := fmt.Fprintf(w, "deleted (%s): %s\n", label, ev.Summary)
		return err
	}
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
		Use:   "open <item-id>",
		Short: "open an item's meeting or calendar link",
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
				return errors.New("item has no meeting or calendar link")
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
	cmd.Flags().StringVar(&calendarID, "calendar", "", "calendar ID (optional if item ID is unique)")
	cmd.Flags().BoolVar(&printOnly, "print", false, "print the URL instead of opening it")
	return cmd
}
