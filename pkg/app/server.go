package app

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/urfave/cli/v3"
	"github.com/ysmood/asentry/pkg/agent"
	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/email"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/journal"
	"github.com/ysmood/asentry/pkg/launch"
	"github.com/ysmood/asentry/pkg/mailer"
	"github.com/ysmood/asentry/pkg/names"
	"github.com/ysmood/asentry/pkg/queue"
	"github.com/ysmood/asentry/pkg/resend"
	"github.com/ysmood/asentry/pkg/server"
	"github.com/ysmood/asentry/pkg/service"
	"github.com/ysmood/asentry/pkg/ses"
	"github.com/ysmood/asentry/pkg/smtp"
)

// The flags of server.
const (
	stopFlag    = "stop"
	restartFlag = "restart"
	detachFlag  = "detach"
)

func (a *App) serverCommand() *cli.Command {
	return &cli.Command{
		Name:     "server",
		Category: categoryServer,
		Usage:    "Run the server that sends the emails, or stop or restart it",
		Description: "You don't need to run it: an event starts the server if there is none. It tries to send an email\n" +
			"until that works. What is queued when it stops is sent by the next one.",
		MutuallyExclusiveFlags: []cli.MutuallyExclusiveFlags{{Flags: [][]cli.Flag{
			{&cli.BoolFlag{Name: stopFlag, Usage: "Stop the server"}},
			{&cli.BoolFlag{Name: restartFlag, Usage: "Restart the server"}},
			{&cli.BoolFlag{Name: detachFlag, Usage: "Start the server in the background, unless it runs"}},
		}}},
		Action: a.server,
	}
}

func (a *App) serviceCommand() *cli.Command {
	action := func(name service.Action) cli.ActionFunc {
		return func(_ context.Context, cmd *cli.Command) error {
			if err := noArgs(cmd); err != nil {
				return err
			}

			s, err := newService()
			if err != nil {
				return err
			}

			lines, err := s.Run(name)
			for _, l := range lines {
				a.printf("%s", l)
			}

			return err
		}
	}

	return &cli.Command{
		Name:     "service",
		Category: categoryServer,
		Usage:    "Have the server start at login",
		Description: "Without it the server starts with the next event of an agent, so after a reboot what was queued\n" +
			"waits for that.",
		Commands: []*cli.Command{
			{Name: "install", Usage: "Start the server now and at login", Action: action(service.ActionInstall)},
			{Name: "uninstall", Usage: "Stop starting the server at login", Action: action(service.ActionUninstall)},
			{Name: "status", Usage: "Show whether the server starts at login, and runs", Action: action(service.ActionStatus)},
		},
	}
}

func (a *App) server(ctx context.Context, cmd *cli.Command) error {
	if err := noArgs(cmd); err != nil {
		return err
	}

	p, err := config.New()
	if err != nil {
		return err
	}

	switch {
	case cmd.Bool(stopFlag):
		stopped, err := server.Stop(p)
		if err == nil && !stopped {
			a.infof("The server isn't running.")
		}

		return err
	case cmd.Bool(restartFlag):
		return restartServer(p)
	case cmd.Bool(detachFlag):
		return startServer(p)
	}

	return runServer(ctx, p)
}

// restartServer has the server run anew, as this asentry.
func restartServer(p config.Paths) error {
	if _, err := server.Stop(p); err != nil {
		return err
	}

	return startServer(p)
}

// startServer starts the server in the background, unless it runs, and waits
// until it does. The system's service manager starts it if there is one, so that
// it doesn't belong to the app this was started in.
func startServer(p config.Paths) error {
	if server.Running(p) {
		return nil
	}

	if !direct() {
		s, err := newService()
		if err == nil {
			err = s.Start()
		}

		if err == nil {
			err = server.AwaitStart(p)
		}

		if err == nil {
			return nil
		}

		if !errors.Is(err, service.ErrUnsupported) {
			journal.Journal{Paths: p}.Print("server: started without the service manager: " + err.Error())
		}
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}

	if err := launch.Server(exe, p); err != nil {
		return err
	}

	return server.AwaitStart(p)
}

// direct reports whether to leave the system's service manager alone.
func direct() bool { return os.Getenv(config.EnvDirectServer) != "" }

func newService() (*service.Service, error) {
	p, err := config.New()
	if err != nil {
		return nil, err
	}

	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}

	return service.New(exe, p, os.Environ())
}

// runServer is the server, until it is stopped.
func runServer(ctx context.Context, p config.Paths) error {
	ctx, cancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer cancel()

	exe, err := os.Executable()
	if err != nil {
		return err
	}

	log := journal.Journal{Paths: p}

	s := &server.Server{
		Queue: queue.Queue{Paths: p}, Log: log.Event, Exe: exe,
		Prepare: func(ctx context.Context, e *event.Event) bool { return prepare(ctx, p, log, e) },
		Send: func(ctx context.Context, id string, e event.Event) error {
			// Read for every email, so a change of the settings applies to the next.
			c, err := config.Load(p)
			if err != nil {
				return err
			}

			return send(ctx, c, id, e)
		},
	}

	err = s.Run(ctx)
	if errors.Is(err, server.ErrReplaced) {
		return takeOver(p, exe)
	}

	return err
}

// send sends e as an email, as c says.
func send(ctx context.Context, c config.Config, id string, e event.Event) error {
	if !c.Ready() {
		return errNotReady
	}

	m, err := email.Render(e)
	if err != nil {
		return &mailer.RejectedError{Err: err} // it won't render the next time either
	}

	return mailerOf(c).Send(ctx, id, mailer.Email{
		From: c.From, To: recipients(c, e), Subject: m.Subject, Text: m.Text, HTML: m.HTML,
	})
}

// mailerOf is the service that sends the emails, for settings that have a key for
// one.
func mailerOf(c config.Config) mailer.Mailer {
	switch c.Provider {
	case config.SES:
		return &ses.Client{
			KeyID: c.SES.AccessKeyID, Secret: c.SES.SecretAccessKey, Region: c.SES.Region,
			URL: os.Getenv(config.EnvSESURL),
		}
	case config.SMTP:
		return &smtp.Client{
			Host: c.SMTP.Host, Port: c.SMTP.Port, Username: c.SMTP.Username, Password: c.SMTP.Password,
			Security: c.SMTP.Security,
		}
	}

	return &resend.Client{Key: c.ResendKey, URL: os.Getenv(config.EnvResendURL)}
}

// prepare completes e with what isn't for the hook to find out, as it can take a
// moment, and reports whether that changed e.
func prepare(ctx context.Context, p config.Paths, log journal.Journal, e *event.Event) bool {
	a, _ := agent.Find(agent.Env{Paths: p}, e.Agent)

	measured := e.Transcript != ""
	if measured {
		measure(a, log, e)
	}

	named := nameSession(ctx, a, p, log, e)

	if ctx.Err() != nil {
		return false // the server is being stopped, and the next one does it anew
	}

	e.Transcript = "" // done, however it went

	return measured || named
}

// measure completes the stats of e, and names its session, from its transcript,
// which can be long.
func measure(a agent.Agent, log journal.Journal, e *event.Event) {
	m, ok := a.(agent.Meter)
	if !ok || e.Stats == nil {
		return
	}

	awaitQuiet(e.Transcript)

	// The event is worth an email without them too.
	if err := m.Measure(e); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Print("stats: " + err.Error())
	}
}

// titleTimeout bounds asking an agent for the name of a session.
const titleTimeout = 10 * time.Second

// nameSession gives e's session the name it had in its first email, or if this is
// that, the best there is. It reports whether that changed the name.
func nameSession(ctx context.Context, a agent.Agent, p config.Paths, log journal.Journal, e *event.Event) bool {
	was := e.SessionName

	if e.Redacted {
		e.SessionName = ""

		return was != ""
	}

	if e.Session == "" {
		return false
	}

	kept := names.Names{Paths: p}

	// The event is worth an email by another name too.
	name, ok, err := kept.Get(*e)
	if err != nil {
		log.Print("name: " + err.Error())
	}

	if ok {
		e.SessionName = name

		return name != was
	}

	if t, isTitler := a.(agent.Titler); isTitler {
		asking, cancel := context.WithTimeout(ctx, titleTimeout)
		defer cancel()

		title, err := t.Title(asking, *e)

		if ctx.Err() != nil {
			return false // that isn't all there is to know
		}

		if err != nil {
			log.Print("name: " + err.Error())
		}

		e.SessionName = cmp.Or(title, e.SessionName)
	}

	if err := kept.Keep(*e); err != nil {
		log.Print("name: " + err.Error())
	}

	return e.SessionName != was
}

// awaitQuiet waits until nothing is added to the file at path anymore, but not
// for long: an agent may tell of an event before it has recorded all that led to
// it.
func awaitQuiet(path string) {
	size := int64(-1)

	for range 10 {
		fi, err := os.Stat(path)
		if err != nil || fi.Size() == size {
			return
		}

		size = fi.Size()

		time.Sleep(200 * time.Millisecond)
	}
}

// serverLine says whether the server runs.
func serverLine(running bool, queued int) string {
	var b strings.Builder

	if running {
		b.WriteString("The server runs")
	} else {
		b.WriteString("The server isn't running, it starts with the next event")
	}

	if queued > 0 {
		b.WriteString(". To be sent: " + plural(queued, "event"))
	}

	return b.String() + "."
}
