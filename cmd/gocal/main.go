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
	if err := newRootCmd().ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "gocal:", err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	var themeFlag string
	root := &cobra.Command{
		Use:           "gocal",
		Short:         "local-first terminal calendar for Google Calendar",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runTUI(cmd.Context(), themeFlag)
		},
	}
	root.Flags().StringVar(&themeFlag, "theme", "", "TUI theme ID (overrides config and GOCAL_THEME)")
	root.AddCommand(
		newAuthCmd(),
		newAgendaCmd(),
		newNextCmd(),
		newQuickCmd(),
		newSyncCmd(),
		newListCmd(),
	)
	return root
}
