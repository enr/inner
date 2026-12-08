package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/enr/inner/internal/config"
	"github.com/enr/inner/internal/version"
	"github.com/spf13/cobra"
)

// buildRootCmd assembles the full cobra command tree for the given App.
// Keeping this as a constructor (not a package-level var) means tests can
// instantiate independent command trees without shared state.
func buildRootCmd(app *App) *cobra.Command {
	root := &cobra.Command{
		Use:           "inner",
		Short:         "Run agentic tools in isolated, reproducible environments",
		Long:          `inner launches agentic tools (Claude Code, Gemini CLI, Cursor Agent, OpenCode, interactive shells) in isolated sandboxes backed by bubblewrap on Linux.`,
		Version:       version.Version,
		SilenceUsage:  true, // don't dump usage on every operational error
		SilenceErrors: true, // we print the error ourselves in execute()
	}
	root.SetVersionTemplate(fmt.Sprintf("inner %s (git: %s, built: %s)\n",
		version.Version, version.GitCommit, version.BuildTime))
	root.AddCommand(newVersionCmd())
	root.AddCommand(app.newInitCmd())
	root.AddCommand(app.newResetCmd())
	root.AddCommand(app.newRunCmd())
	root.AddCommand(app.newProfileCmd())
	root.AddCommand(app.newConfigCmd())
	root.AddCommand(app.newTrustCmd())
	root.AddCommand(app.newDoctorCmd())
	root.AddCommand(app.newLogCmd())
	root.AddCommand(app.newVerifyCmd())
	root.AddCommand(app.newNetRelayCmd())
	root.AddCommand(app.newScopeCmd())
	return root
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Fprintf(cmd.OutOrStdout(), "inner %s (git: %s, built: %s)\n",
				version.Version, version.GitCommit, version.BuildTime)
		},
	}
}

func execute() {
	app, err := newApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	root := buildRootCmd(app)
	expandAliases(root, app)
	if err := root.Execute(); err != nil {
		if code, ok := exitCodeFromError(err); ok {
			os.Exit(code)
		}
		fmt.Fprintln(os.Stderr, colorizeW(os.Stderr, ansiBoldRed, "[error]"), err)
		os.Exit(1)
	}
}

type exitCoder interface {
	ExitCode() int
}

type exitCodeError struct {
	code int
}

func (e exitCodeError) Error() string {
	return fmt.Sprintf("exit code %d", e.code)
}

func (e exitCodeError) ExitCode() int {
	return e.code
}

func exitCodeFromError(err error) (int, bool) {
	var exitErr exitCoder
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), true
	}
	return 0, false
}

// expandAliases checks whether os.Args[1] matches a configured alias and, if
// so, rewrites the cobra arg list by prepending the alias expansion.
func expandAliases(root *cobra.Command, app *App) {
	if len(os.Args) < 2 {
		return
	}
	aliases, err := app.loader.Aliases()
	if err != nil {
		return
	}
	if expanded, ok := aliasArgs(root, aliases, os.Args[1:]); ok {
		root.SetArgs(expanded)
	}
}

// aliasArgs returns the command line args with a leading alias expanded, and
// whether an alias applied. Built-in commands are never shadowed: if the alias
// name collides with an existing subcommand the alias is silently skipped.
// Flags are never treated as alias names.
func aliasArgs(root *cobra.Command, aliases map[string]string, args []string) ([]string, bool) {
	if len(args) == 0 || len(aliases) == 0 {
		return nil, false
	}
	name := args[0]
	if strings.HasPrefix(name, "-") {
		return nil, false
	}
	if cmd, _, err := root.Find([]string{name}); err == nil && cmd != root {
		return nil, false // built-in takes precedence
	}
	expansion, ok := aliases[name]
	if !ok || strings.TrimSpace(expansion) == "" {
		return nil, false
	}
	return append(splitArgs(expansion), args[1:]...), true
}

// splitArgs splits an alias expansion into arguments (see config.SplitArgs).
func splitArgs(s string) []string {
	return config.SplitArgs(s)
}
