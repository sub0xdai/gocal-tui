package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := executeRoot(ctx, newRootCmd(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "gocal:", err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	var launch tuiLaunchOpts
	root := &cobra.Command{
		Use:           "gocal",
		Short:         "local terminal calendar for linux",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runTUI(cmd.Context(), launch)
		},
	}
	root.Flags().StringVar(
		&launch.theme,
		"theme",
		"",
		"TUI theme ID (overrides config and GOCAL_THEME)",
	)
	root.Flags().Var(
		&validatedStringValue{dst: &launch.view, validate: validateViewFlag},
		"view",
		"initial TUI view: day, week, or month",
	)
	root.Flags().Var(
		&validatedStringValue{dst: &launch.date, validate: validateDateFlag},
		"date",
		"initial anchor date (today, tomorrow, +Nd, YYYY-MM-DD)",
	)
	root.Flags().BoolVar(
		&launch.backlog,
		"backlog",
		false,
		"open with unscheduled backlog pane visible",
	)
	root.SetUsageTemplate(
		root.UsageTemplate() +
			"\nPrefix any flag with / after the dashes (e.g. --/flag, -/h) to validate and ignore.\n",
	)
	root.AddCommand(
		newAuthCmd(),
		newAgendaCmd(),
		newBacklogCmd(),
		newNextCmd(),
		newQuickCmd(),
		newShowCmd(),
		newEditCmd(),
		newDoneCmd(),
		newDeleteCmd(),
		newOpenCmd(),
		newSyncCmd(),
		newListCmd(),
	)
	return root
}
