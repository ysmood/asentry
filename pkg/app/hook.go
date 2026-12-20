package app

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/urfave/cli/v3"
	"github.com/ysmood/asentry/pkg/agent"
	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/journal"
	"github.com/ysmood/asentry/pkg/launch"
	"github.com/ysmood/asentry/pkg/names"
	"github.com/ysmood/asentry/pkg/queue"
	"github.com/ysmood/asentry/pkg/server"
	"github.com/ysmood/asentry/pkg/settle"
)

// maxPayload bounds what a hook reads: a transcript's worth, not a runaway.
const maxPayload = 64 << 20

// hook is `asentry hook [--home DIR] AGENT`, which an agent runs with an
// event on its standard input. An agent takes a hook's output as instructions
// and its failure as an objection to what it was about to do, so whatever
// happens, this only says what leaves the agent be, and returns no error: what
// goes wrong is in the log.
func (a *App) hook(args []string) {
	p, err := config.New()
	if err != nil {
		return
	}

	// A panic would end the process with 2, which is how a hook forbids something.
	defer func() {
		if r := recover(); r != nil {
			journal.Journal{Paths: p}.Print(fmt.Sprint("hook: panic: ", r))
		}
	}()

	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&p.Home, "home", p.Home, "asentry's home directory")

	err = fs.Parse(args)
	if err == nil {
		defer func() { _, _ = io.WriteString(a.Stdout, agent.Reply(fs.Arg(0))) }()

		err = hook(p, fs.Arg(0), a.Stdin)
	}

	if err != nil {
		journal.Journal{Paths: p}.Print("hook: " + err.Error())
	}
}

func hook(p config.Paths, name string, in io.Reader) error {
	// Always read what the agent writes: it may take a closed pipe as a failure.
	payload, err := io.ReadAll(io.LimitReader(in, maxPayload))
	if err != nil {
		return err
	}

	c, err := config.Load(p)
	if err != nil {
		return err
	}

	env, err := agentEnv(p, c)
	if err != nil {
		return err
	}

	a, ok := agent.Find(env, name)
	if !ok {
		return fmt.Errorf("unknown agent %q", name)
	}

	e, ok, err := a.Parse(payload)
	if err != nil {
		return err
	}

	e.Time = time.Now()
	e.Host, _ = os.Hostname()

	if r, isRunner := a.(agent.Runner); isRunner {
		e.Program = r.Program()
	}

	if r, isRetrier := a.(agent.Retrier); isRetrier {
		if at, isAttempt := r.Attempt(payload); isAttempt {
			return attempt(p, c, env.Exe, at, e)
		}
	}

	if r, isRenamer := a.(agent.Renamer); isRenamer && r.Renamed(payload) {
		if !c.IncludeText {
			return nil // a name tells what was written
		}

		return names.Names{Paths: p}.Set(e)
	}

	if !ok {
		return nil
	}

	return report(p, c, env.Exe, e)
}

// attempt takes note of one try of an agent that may try again: if it failed,
// whether the turn did is waited for in the background.
func attempt(p config.Paths, c config.Config, exe string, at agent.Attempt, e event.Event) error {
	if !at.Failed {
		settle.Recovered(p, e.Agent, at)

		return nil
	}

	if !c.Selects(e.Agent, event.Failed) {
		return nil
	}

	file, started, err := settle.Begin(p, at, e)
	if err != nil || !started {
		return err
	}

	return launch.Settle(exe, p, file)
}

// report queues e, if the user wants to hear of it, and has the server started if none runs.
func report(p config.Paths, c config.Config, exe string, e event.Event) error {
	if !c.IncludeText {
		e.Redact()
	}

	log, q := journal.Journal{Paths: p}, queue.Queue{Paths: p}

	switch {
	case !c.Selects(e.Agent, e.Kind):
		log.Event(e, "not selected")

		return nil
	case !c.Ready():
		log.Event(e, "dropped, asentry isn't set up to send emails")

		return nil
	case q.Repeats(e):
		log.Event(e, "dropped, the same wait was just reported")

		return nil
	}

	if err := q.Add(e); err != nil {
		return err
	}

	log.Event(e, "queued")

	if server.Running(p) {
		return nil
	}

	return launch.Ensure(exe, p)
}

// settleAction is the hidden `asentry __settle FILE`, which waits for a turn to
// end and reports it if it failed.
func settleAction(ctx context.Context, cmd *cli.Command) error {
	p, err := config.New()
	if err != nil {
		return err
	}

	if err := settleTurn(ctx, p, cmd.Args().First()); err != nil {
		journal.Journal{Paths: p}.Print("settle: " + err.Error())

		return err
	}

	return nil
}

func settleTurn(ctx context.Context, p config.Paths, file string) error {
	c, err := config.Load(p)
	if err != nil {
		return err
	}

	env, err := agentEnv(p, c)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, settle.GiveUp)
	defer cancel()

	e, failed, err := settle.Wait(ctx, file, func(at agent.Attempt, e *event.Event) (bool, bool, error) {
		a, _ := agent.Find(env, e.Agent)

		r, ok := a.(agent.Retrier)
		if !ok {
			return true, false, fmt.Errorf("%q doesn't tell of attempts", e.Agent)
		}

		return r.Ended(at, e)
	})
	if err != nil || !failed {
		return err
	}

	e.Time = time.Now() // it has been going on since the first attempt failed

	return report(p, c, env.Exe, e)
}
