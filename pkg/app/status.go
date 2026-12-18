package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/urfave/cli/v3"
	"github.com/ysmood/asentry/pkg/agent"
	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/journal"
	"github.com/ysmood/asentry/pkg/queue"
	"github.com/ysmood/asentry/pkg/server"
)

// The flags of status and log.
const (
	jsonFlag   = "json"
	linesFlag  = "lines"
	followFlag = "follow"
)

func (a *App) statusCommand() *cli.Command {
	return &cli.Command{
		Name:     "status",
		Category: categoryAgents,
		Usage:    "Show which agents report, and what they reported last",
		Flags:    []cli.Flag{&cli.BoolFlag{Name: jsonFlag, Usage: "Print JSON"}},
		Action:   a.status,
	}
}

func (a *App) logCommand() *cli.Command {
	return &cli.Command{
		Name:     "log",
		Category: categoryEvents,
		Usage:    "Show the events of your agents, and what became of each",
		Description: "It doesn't have what the agents wrote. An event that can't be sent is kept, and tried again until\n" +
			"it is sent. Only the first of the same failures is shown.",
		Flags: []cli.Flag{
			&cli.IntFlag{Name: linesFlag, Aliases: []string{"n"}, Value: 20, Usage: "Show the last `N` lines"},
			&cli.BoolFlag{Name: followFlag, Aliases: []string{"f"}, Usage: "Go on to show new lines as they come"},
		},
		Action: a.log,
	}
}

// statusResult is what status prints as JSON.
type statusResult struct {
	Config string `json:"config"`
	// Provider is the service that sends the emails.
	Provider string `json:"provider"`
	// Ready is whether asentry has all it takes to send emails.
	Ready bool     `json:"ready"`
	From  string   `json:"from"`
	To    []string `json:"to"`
	// Routes send the events of some to other addresses than To.
	Routes []config.Route `json:"routes"`
	Events []event.Kind   `json:"events"`
	// Server is whether the server runs.
	Server bool          `json:"server"`
	Queued int           `json:"queued"`
	Agents []agentResult `json:"agents"`
	// Problem is what last went wrong, unless something was sent since.
	Problem *entryResult `json:"problem"`
}

type agentResult struct {
	Name   string        `json:"name"`
	Places []agent.Place `json:"places"`
	// Last is the agent's last event.
	Last *entryResult `json:"last"`
}

type entryResult struct {
	Time time.Time `json:"time"`
	Text string    `json:"text"`
}

func (a *App) status(_ context.Context, cmd *cli.Command) error {
	if err := noArgs(cmd); err != nil {
		return err
	}

	res, err := status()
	if err != nil {
		return err
	}

	if cmd.Bool(jsonFlag) {
		e := json.NewEncoder(a.Stdout)
		e.SetIndent("", "  ")

		return e.Encode(res)
	}

	a.printStatus(res)

	return nil
}

func status() (*statusResult, error) {
	p, c, err := load()
	if err != nil {
		return nil, err
	}

	env, err := agentEnv(p, c)
	if err != nil {
		return nil, err
	}

	queued, err := queue.Queue{Paths: p}.List()
	if err != nil {
		return nil, err
	}

	entries, err := journal.Journal{Paths: p}.Entries()
	if err != nil {
		return nil, err
	}

	res := &statusResult{
		Config: p.ConfigFile(), Provider: c.Provider, Ready: c.Ready(), From: c.From, To: c.To,
		Routes: append([]config.Route{}, c.Routes...),
		Events: c.Events, Server: server.Running(p), Queued: len(queued),
		Agents: []agentResult{}, Problem: problem(entries),
	}

	for _, ag := range agent.All(env) {
		if !ag.Present() {
			continue
		}

		places, err := ag.Places()
		if err != nil {
			return nil, err
		}

		r := agentResult{Name: ag.Name(), Places: places}

		for _, e := range entries {
			if e.Agent == r.Name {
				r.Last = &entryResult{Time: e.Time, Text: e.Text}
			}
		}

		res.Agents = append(res.Agents, r)
	}

	return res, nil
}

// problem is what last went wrong, nil if a message was sent since.
func problem(entries []journal.Entry) *entryResult {
	var last *entryResult

	for _, e := range entries {
		switch {
		case strings.HasSuffix(e.Text, ": sent"):
			last = nil
		case e.Agent == "", strings.Contains(e.Text, ": kept "), strings.Contains(e.Text, ": dropped: "):
			last = &entryResult{Time: e.Time, Text: e.Text}
		}
	}

	return last
}

func (a *App) printStatus(res *statusResult) {
	kinds := make([]string, len(res.Events))
	for i, k := range res.Events {
		kinds[i] = string(k)
	}

	if res.Ready {
		a.printf("Emails go to %s from %s, with %s.", strings.Join(res.To, ", "), res.From, providerNames[res.Provider])
	} else {
		a.printf("No emails are sent, as it isn't set up how.")
	}

	if len(res.Routes) > 0 {
		a.printf("%s to other addresses, see: asentry route list", plural(len(res.Routes), "route"))
	}

	a.printf("Events to report: %s.", strings.Join(kinds, ", "))
	a.printf("%s", serverLine(res.Server, res.Queued))

	var places, lasts [][]string

	fix := !res.Ready

	for _, r := range res.Agents {
		for _, p := range r.Places {
			places = append(places, []string{r.Name, string(p.State), p.Path})
			fix = fix || p.State == agent.Missing || p.State == agent.Outdated
		}

		if r.Last != nil {
			lasts = append(lasts, []string{r.Name, ago(r.Last.Time), r.Last.Text})
		}
	}

	if len(places) == 0 {
		a.printf("There is no agent on this machine.")
	}

	a.printTable(places)

	if len(lasts) > 0 {
		a.printf("\nThe last events:")
		a.printTable(lasts)
	}

	if res.Problem != nil {
		a.printf("\nThe last problem, %s: %s", ago(res.Problem.Time), res.Problem.Text)
	}

	if fix {
		a.infof("Run: asentry setup")
	}
}

func (a *App) log(ctx context.Context, cmd *cli.Command) error {
	if err := noArgs(cmd); err != nil {
		return err
	}

	// Not load: the log is where it says what is wrong with the settings.
	p, err := config.New()
	if err != nil {
		return err
	}

	j := journal.Journal{Paths: p}

	lines, err := j.Lines()
	if err != nil {
		return err
	}

	for _, l := range lines[max(0, len(lines)-max(0, cmd.Int(linesFlag))):] {
		a.printf("%s", l)
	}

	if cmd.Bool(followFlag) {
		return j.Follow(ctx, a.Stdout)
	}

	if len(lines) == 0 {
		a.infof("There were no events yet.")
	}

	return nil
}

// printf prints a line of what the command is asked for.
func (a *App) printf(format string, args ...any) {
	_, _ = fmt.Fprintf(a.Stdout, format+"\n", args...)
}

// printTable aligns the columns.
func (a *App) printTable(rows [][]string) {
	var widths []int

	for _, row := range rows {
		for i, cell := range row {
			if i == len(widths) {
				widths = append(widths, 0)
			}

			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}

	for _, row := range rows {
		cells := make([]string, len(row))
		for i, cell := range row {
			cells[i] = cell + strings.Repeat(" ", widths[i]-utf8.RuneCountInString(cell))
		}

		a.printf("%s", strings.TrimRight(strings.Join(cells, "  "), " "))
	}
}

// plural is n of something, such as "2 events".
func plural(n int, what string) string {
	if n != 1 {
		what += "s"
	}

	return fmt.Sprintf("%d %s", n, what)
}

// ago is how long ago t was, roughly.
func ago(t time.Time) string {
	const day = 24 * time.Hour

	switch d := time.Since(t); {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < day:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d/day))
	}
}
