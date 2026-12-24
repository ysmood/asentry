// Package app is the asentry command.
package app

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/urfave/cli/v3"
	"github.com/ysmood/asentry/pkg/launch"
	"github.com/ysmood/asentry/pkg/version"
)

// name is what the command is called.
const name = "asentry"

// The groups the commands are listed in.
const (
	categoryAgents = "Agents"
	categoryEvents = "Events"
	categoryServer = "Server"
)

// description is what the help says after the usage.
const description = "An AGENT is one of claude, codex, agy, and opencode.\n\n" +
	"Examples:\n" +
	"  asentry setup          # ask how to email you, and set up every agent you have\n" +
	"  asentry setup claude   # only set up Claude Code\n" +
	"  asentry test           # send a test email\n" +
	"  asentry route list     # show which projects report to other addresses\n" +
	"  asentry status         # show which agents report\n" +
	"  asentry log --follow   # watch the events as they come\n" +
	"  asentry skill install  # teach Claude Code to use asentry\n" +
	"  asentry remove         # stop reporting\n\n" +
	"Source and docs: " + version.Repo

// App is the asentry command.
type App struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
}

// Main runs the command of this process, and returns the exit code.
func Main() int {
	a := &App{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}

	return a.Run(context.Background(), os.Args[1:])
}

// Run runs the command with the arguments, and returns the exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	err := a.command().Run(ctx, append([]string{name}, args...))
	if err == nil {
		return exitOK
	}

	a.infof("Error: %v", err)

	if hint := hintOf(err); hint != "" {
		a.infof("%s", hint)
	}

	return exitCodeOf(err)
}

func (a *App) command() *cli.Command {
	cli.VersionPrinter = func(cmd *cli.Command) {
		_, _ = fmt.Fprintln(cmd.Root().Writer, cmd.Root().Version)
	}

	root := &cli.Command{
		Name:                  name,
		Usage:                 "Email you what your AI coding agents do",
		Version:               version.Describe(),
		Reader:                a.Stdin,
		Writer:                a.Stdout,
		ErrWriter:             a.Stderr,
		EnableShellCompletion: true,
		ConfigureShellCompletionCommand: func(cmd *cli.Command) {
			cmd.Hidden = false
			cmd.Usage = "Print the completion script for bash, zsh, fish, or pwsh"
		},
		// The errors are printed by App.Run.
		ExitErrHandler: func(context.Context, *cli.Command, error) {},
		Description:    description,
		Commands: []*cli.Command{
			a.setupCommand(),
			a.removeCommand(),
			a.statusCommand(),
			a.skillCommand(),
			a.testCommand(),
			a.routeCommand(),
			a.logCommand(),
			a.serverCommand(),
			a.serviceCommand(),
			{
				Name:  "version",
				Usage: "Print the version",
				Action: func(_ context.Context, cmd *cli.Command) error {
					cli.ShowVersion(cmd)

					return nil
				},
			},
			// What follows is run by the agents and by asentry itself.
			{
				Name:   "hook",
				Hidden: true,
				// An agent must never get to see a usage error (see App.hook).
				SkipFlagParsing: true,
				HideHelp:        true,
				Action: func(_ context.Context, cmd *cli.Command) error {
					a.hook(cmd.Args().Slice())

					return nil
				},
			},
			{Name: launch.SettleCommand, Hidden: true, ArgsUsage: "FILE", Action: settleAction},
		},
	}

	configure(root)

	return root
}

// configure makes the settings that subcommands don't inherit.
func configure(cmd *cli.Command) {
	// The default prints the whole help before the error.
	cmd.OnUsageError = func(_ context.Context, cmd *cli.Command, err error, _ bool) error {
		return usage(cmd, err.Error())
	}

	// Without an action a mistyped command isn't an error.
	if cmd.Action == nil {
		cmd.Action = showHelp
	}

	for _, sub := range cmd.Commands {
		configure(sub)
	}
}

func showHelp(_ context.Context, cmd *cli.Command) error {
	if !cmd.Args().Present() {
		return cli.ShowRootCommandHelp(cmd)
	}

	typed := cmd.Args().First()
	err := usage(cmd, fmt.Sprintf("unknown command %q", typed))

	if similar := cli.SuggestCommand(cmd.VisibleCommands(), typed); similar != "" {
		err.hint = fmt.Sprintf("Did you mean: %s %s", cmd.FullName(), similar)
	}

	return err
}

// noArgs fails if the command was given arguments.
func noArgs(cmd *cli.Command) error {
	if cmd.Args().Present() {
		return usage(cmd, fmt.Sprintf("unexpected argument %q", cmd.Args().First()))
	}

	return nil
}

// infof prints a message for people. The stdout is only for data.
func (a *App) infof(format string, args ...any) {
	_, _ = fmt.Fprintf(a.Stderr, format+"\n", args...)
}
