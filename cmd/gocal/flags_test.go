package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

type testFlagState struct {
	port    int
	verbose bool
	called  bool
}

func newTestFlagCmd(state *testFlagState) *cobra.Command {
	cmd := &cobra.Command{
		Use:           "app",
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			state.called = true
			return nil
		},
	}
	cmd.Flags().IntVarP(&state.port, "port", "p", 3000, "listen port")
	cmd.Flags().BoolVarP(&state.verbose, "verbose", "v", false, "verbose logging")
	return cmd
}

func TestDisabledBooleanFlagHasNoEffect(t *testing.T) {
	for _, flagArg := range []string{"--/help", "-/h", "-/help", "--/verbose", "-/v"} {
		t.Run(flagArg, func(t *testing.T) {
			var state testFlagState
			var out bytes.Buffer
			cmd := newTestFlagCmd(&state)
			cmd.SetOut(&out)
			cmd.SetErr(&out)

			if err := executeRoot(context.Background(), cmd, []string{flagArg}); err != nil {
				t.Fatalf("executeRoot(%q): %v", flagArg, err)
			}
			if !state.called {
				t.Fatalf("expected RunE to run for %q, got output %q", flagArg, out.String())
			}
			if state.verbose {
				t.Fatalf("expected verbose=false for %q", flagArg)
			}
			if strings.Contains(out.String(), "Usage:") {
				t.Fatalf("expected help not to print for %q, got:\n%s", flagArg, out.String())
			}
		})
	}
}

func TestDisabledValueFlagKeepsDefault(t *testing.T) {
	cases := [][]string{
		{"--/port", "8080"},
		{"--/port=8080"},
		{"-/p", "8080"},
		{"-/p=8080"},
		{"-/port", "8080"},
		{"-/port=8080"},
	}
	for _, args := range cases {
		var state testFlagState
		cmd := newTestFlagCmd(&state)
		if err := executeRoot(context.Background(), cmd, args); err != nil {
			t.Fatalf("executeRoot(%v): %v", args, err)
		}
		if !state.called {
			t.Fatalf("expected RunE to run for %v", args)
		}
		if state.port != 3000 {
			t.Fatalf("args %v: port = %d, want default 3000", args, state.port)
		}
	}
}

func TestDisabledFlagInvalidValueStillFails(t *testing.T) {
	cases := [][]string{
		{"--/port", "notanumber"},
		{"--/port=notanumber"},
		{"-/p", "notanumber"},
		{"-/p=notanumber"},
		{"--/port"},
		{"-/p"},
		{"--/verbose=notabool"},
		{"--/help=notabool"},
	}
	for _, args := range cases {
		var state testFlagState
		cmd := newTestFlagCmd(&state)
		if err := executeRoot(context.Background(), cmd, args); err == nil {
			t.Fatalf("expected error for %v, got nil", args)
		}
		if state.called {
			t.Fatalf("RunE should not execute on invalid disabled flag %v", args)
		}
	}
}

func TestDisabledUnknownFlagStillFails(t *testing.T) {
	cases := [][]string{
		{"--/nope"},
		{"--/nope=1"},
		{"-/z"},
		{"-/nope"},
		{"--/"},
		{"-/"},
	}
	for _, args := range cases {
		var state testFlagState
		cmd := newTestFlagCmd(&state)
		if err := executeRoot(context.Background(), cmd, args); err == nil {
			t.Fatalf("expected error for unknown disabled flag %v, got nil", args)
		}
		if state.called {
			t.Fatalf("RunE should not execute on unknown disabled flag %v", args)
		}
	}
}

func TestEnabledFlagAfterDisabledWorks(t *testing.T) {
	var state testFlagState
	cmd := newTestFlagCmd(&state)
	args := []string{"--/port", "9090", "-/v", "--port", "8081", "--verbose"}
	if err := executeRoot(context.Background(), cmd, args); err != nil {
		t.Fatalf("executeRoot(%v): %v", args, err)
	}
	if !state.called {
		t.Fatal("expected RunE to run")
	}
	if state.port != 8081 || !state.verbose {
		t.Fatalf("got port=%d verbose=%v, want port=8081 verbose=true", state.port, state.verbose)
	}
}

func TestDisabledFlagsStopAfterDoubleDash(t *testing.T) {
	var gotArgs []string
	cmd := &cobra.Command{
		Use:           "app",
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(_ *cobra.Command, args []string) error {
			gotArgs = append([]string(nil), args...)
			return nil
		},
	}
	cmd.Flags().Bool("verbose", false, "verbose")
	args := []string{"--/verbose", "--", "--/nope", "-/z"}
	if err := executeRoot(context.Background(), cmd, args); err != nil {
		t.Fatalf("executeRoot(%v): %v", args, err)
	}
	if len(gotArgs) != 2 || gotArgs[0] != "--/nope" || gotArgs[1] != "-/z" {
		t.Fatalf("got positional args %v, want [--/nope -/z]", gotArgs)
	}
}

func TestGocalCLIWithDisabledFlags(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))
	t.Setenv("GOCAL_CREDENTIALS_PATH", filepath.Join(tmp, "missing-creds.json"))

	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		cmd := newRootCmd()
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		err := executeRoot(context.Background(), cmd, args)
		return out.String(), err
	}

	if _, err := run("quick", "Standup today 10:00 for 30m"); err != nil {
		t.Fatalf("quick: %v", err)
	}

	out, err := run("agenda", "--/format", "json", "--/json", "--offline")
	if err != nil {
		t.Fatalf("agenda disabled format/json: %v", err)
	}
	if strings.HasPrefix(strings.TrimSpace(out), "[") {
		t.Fatalf("expected default text output when --/format json is disabled, got:\n%s", out)
	}
	if !strings.Contains(out, "Standup") {
		t.Fatalf("expected Standup in agenda output:\n%s", out)
	}

	mdOut, err := run("agenda", "--/format=json", "--offline", "--markdown")
	if err != nil {
		t.Fatalf("agenda disabled format then enabled markdown: %v", err)
	}
	if !strings.Contains(mdOut, "- 10:00-10:30 Standup") {
		t.Fatalf("expected markdown output:\n%s", mdOut)
	}

	invalidCases := [][]string{
		{"--/view", "bogus"},
		{"--/date", "notadate"},
		{"--/nope"},
		{"agenda", "--/format", "bogus"},
		{"agenda", "--/format=bogus"},
		{"agenda", "--/view", "week"},
	}
	for _, args := range invalidCases {
		if _, err := run(args...); err == nil {
			t.Fatalf("expected error for gocal %v, got nil", args)
		}
	}

	helpOut, err := run("--help")
	if err != nil {
		t.Fatalf("--help: %v", err)
	}
	if !strings.Contains(helpOut, "--/flag") {
		t.Fatalf("expected --help to explain disabled flag syntax, got:\n%s", helpOut)
	}
}
