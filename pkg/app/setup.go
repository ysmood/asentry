package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/urfave/cli/v3"
	"github.com/ysmood/asentry/pkg/agent"
	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/server"
	"github.com/ysmood/asentry/pkg/service"
)

// agentArgs is how the commands that take agents show it.
const agentArgs = "[AGENT...]"

// The flags of setup.
const (
	claudeDirFlag = "claude-dir"
	emailFlag     = "email"
)

func (a *App) setupCommand() *cli.Command {
	return &cli.Command{
		Name:      "setup",
		Category:  categoryAgents,
		Usage:     "Have your agents report to asentry, and ask how to email you if it isn't known",
		ArgsUsage: agentArgs,
		Description: "Without an AGENT it sets up all that it finds. Run it again after you add a Claude Code account,\n" +
			"or change the events to report for Codex. An agent's own settings aren't touched.\n" +
			"The env var " + config.EnvHome + " moves the directory of asentry, ~/.config/asentry.",
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: emailFlag, Usage: "Ask anew how to email you, such as to use another service"},
			&cli.StringSliceFlag{
				Name: claudeDirFlag, TakesFile: true,
				Usage: "A config `DIR` of Claude Code other than ~/.claude and ~/.claude-*, it's remembered",
			},
		},
		Action: a.setup,
	}
}

func (a *App) removeCommand() *cli.Command {
	return &cli.Command{
		Name:        "remove",
		Category:    categoryAgents,
		Usage:       "Stop your agents from reporting to asentry",
		ArgsUsage:   agentArgs,
		Description: "Without an AGENT it removes asentry from all of them, and stops its server. Its settings stay.",
		Action:      a.remove,
	}
}

func (a *App) testCommand() *cli.Command {
	return &cli.Command{
		Name:     "test",
		Category: categoryEvents,
		Usage:    "Send a test email",
		Action:   a.test,
	}
}

// loadFor is the settings, with what the flags of cmd change in them.
func loadFor(cmd *cli.Command) (config.Paths, config.Config, error) {
	p, c, err := load()
	if err != nil {
		return p, c, err
	}

	for _, d := range cmd.StringSlice(claudeDirFlag) {
		if c.ClaudeDirs, err = addDir(c.ClaudeDirs, d); err != nil {
			return p, c, err
		}
	}

	if cmd.Bool(emailFlag) {
		c.Provider, c.ResendKey, c.SES, c.SMTP, c.From, c.To = "", "", nil, nil, "", nil
	}

	return p, c, nil
}

func (a *App) setup(ctx context.Context, cmd *cli.Command) error {
	p, c, err := loadFor(cmd)
	if err != nil {
		return err
	}

	env, err := agentEnv(p, c)
	if err != nil {
		return err
	}

	agents, err := pick(cmd, env)
	if err != nil {
		return err
	}

	if err := a.askEmail(ctx, &c); err != nil {
		return err
	}

	if err := c.Save(p); err != nil {
		return err
	}

	a.infof("The settings are in %s .", p.ConfigFile())

	if len(agents) == 0 {
		a.infof("Found no agent to report on. Run this again once you have one.")

		return nil
	}

	for _, ag := range agents {
		made, err := ag.Install()
		for _, m := range made {
			a.infof("Set up %s: %s", ag.Name(), m)
		}

		if err != nil {
			return fmt.Errorf("failed to set up %s: %w", ag.Name(), err)
		}

		if n := ag.Notes().Installed; n != "" && len(made) > 0 {
			a.infof("%s", n)
		}
	}

	// Also when one runs, as it may be of an older asentry.
	if err := restartServer(p); err != nil {
		return err
	}

	a.infof("Sessions that start from now on are reported. Try: asentry test")

	return a.suggestService()
}

// suggestService tells of the service if it isn't installed, and brings it up to
// date if it is.
func (a *App) suggestService() error {
	if direct() {
		return nil
	}

	s, err := newService()
	if err != nil {
		return err
	}

	st, err := s.Status()

	switch {
	case errors.Is(err, service.ErrUnsupported):
		return nil
	case err != nil:
		return err
	case !st.Installed:
		a.infof("To have the server start at login too, run: asentry service install")
	case !st.Current:
		return s.Install()
	}

	return nil
}

func (a *App) remove(_ context.Context, cmd *cli.Command) error {
	p, c, err := load()
	if err != nil {
		return err
	}

	env, err := agentEnv(p, c)
	if err != nil {
		return err
	}

	agents, err := pick(cmd, env)
	if err != nil {
		return err
	}

	found := false

	for _, ag := range agents {
		gone, err := ag.Remove()
		for _, g := range gone {
			found = true

			a.infof("Removed %s: %s", ag.Name(), g)
		}

		if err != nil {
			return fmt.Errorf("failed to remove %s: %w", ag.Name(), err)
		}

		if n := ag.Notes().Removed; n != "" && len(gone) > 0 {
			a.infof("%s", n)
		}
	}

	if !found {
		a.infof("There was nothing to remove.")
	}

	if cmd.Args().Present() {
		return nil
	}

	return removeServer(p)
}

// removeServer stops the server, for good.
func removeServer(p config.Paths) error {
	if _, err := server.Stop(p); err != nil || direct() {
		return err
	}

	s, err := newService()
	if err != nil {
		return err
	}

	if _, err := s.Uninstall(); err != nil && !errors.Is(err, service.ErrUnsupported) {
		return err
	}

	return s.DropJob()
}

// test sends an email and waits for Resend's answer.
func (a *App) test(ctx context.Context, cmd *cli.Command) error {
	if err := noArgs(cmd); err != nil {
		return err
	}

	p, c, err := load()
	if err != nil {
		return err
	}

	if !c.Ready() {
		return errNotReady
	}

	e := event.Event{
		Agent: name, Kind: event.Done, Time: time.Now(), SessionName: "Test email",
		Text: "This is a test email. Events of your agents will look like this.",
	}
	e.Host, _ = os.Hostname()
	e.Dir, _ = os.Getwd()

	if err := send(ctx, c, "test-"+rand.Text(), e); err != nil {
		return err
	}

	a.infof("Sent an email to %s .", strings.Join(recipients(c, e), ", "))

	return startServer(p)
}

func load() (config.Paths, config.Config, error) {
	p, err := config.New()
	if err != nil {
		return p, config.Config{}, err
	}

	c, err := config.Load(p)

	return p, c, err
}

// pick is the agents cmd names, or when it names none, all the user has.
func pick(cmd *cli.Command, env agent.Env) ([]agent.Agent, error) {
	var picked []agent.Agent

	if !cmd.Args().Present() {
		for _, a := range agent.All(env) {
			if a.Present() {
				picked = append(picked, a)
			}
		}

		return picked, nil
	}

	for _, n := range cmd.Args().Slice() {
		a, ok := agent.Find(env, n)
		if !ok {
			return nil, usage(cmd, fmt.Sprintf("unknown agent %q", n))
		}

		if !a.Present() {
			return nil, fmt.Errorf("there is no %s on this machine", n)
		}

		picked = append(picked, a)
	}

	return picked, nil
}

// addDir adds the directory dir to dirs, once.
func addDir(dirs []string, dir string) ([]string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}

	fi, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}

	if !fi.IsDir() {
		return nil, fmt.Errorf("%s isn't a directory", abs)
	}

	if slices.Contains(dirs, abs) {
		return dirs, nil
	}

	return append(dirs, abs), nil
}
