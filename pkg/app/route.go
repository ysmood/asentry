package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/urfave/cli/v3"
	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
)

// The flags of route add.
const (
	dirFlag   = "dir"
	firstFlag = "first"
)

func (a *App) routeCommand() *cli.Command {
	return &cli.Command{
		Name:     "route",
		Category: categoryEvents,
		Usage:    "Send the events of some projects to other addresses",
		Description: "An event goes to the addresses of the first route that is for it, in the order of the list,\n" +
			"and to those you gave setup when none is. To see where the events of a project go, run\n" +
			"`asentry test` in its directory.",
		Commands: []*cli.Command{
			{
				Name:      "add",
				Usage:     "Add a route, after the ones there are",
				ArgsUsage: "ADDRESS...",
				Description: "A PATTERN is for the directory an agent works in, and for those in it. In a name, * stands\n" +
					"for any characters, and ** alone for any number of directories. Quote it, or the shell takes it\n" +
					"for the files there are.\n\n" +
					"Examples:\n" +
					"  asentry route add --dir ~/work me@work.example.org\n" +
					"  asentry route add --dir '~/repos/*-api' --first api@example.org me@example.org",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: dirFlag, Usage: "For the projects in a directory that matches `PATTERN`"},
					&cli.BoolFlag{Name: firstFlag, Usage: "Put it before the ones there are"},
				},
				Action: a.routeAdd,
			},
			{
				Name:   "list",
				Usage:  "Show the routes, and where the rest goes",
				Flags:  []cli.Flag{&cli.BoolFlag{Name: jsonFlag, Usage: "Print JSON"}},
				Action: a.routeList,
			},
			{
				Name:      "remove",
				Usage:     "Remove routes, by their numbers in the list",
				ArgsUsage: "NUMBER...",
				Action:    a.routeRemove,
			},
		},
	}
}

func (a *App) routeAdd(_ context.Context, cmd *cli.Command) error {
	p, c, err := load()
	if err != nil {
		return err
	}

	r := config.Route{To: cmd.Args().Slice()}

	if len(r.To) == 0 {
		return usage(cmd, "a route needs an ADDRESS to send to")
	}

	if !cmd.IsSet(dirFlag) {
		return usage(cmd, "a route needs --"+dirFlag)
	}

	if r.Dir, err = routeDir(cmd.String(dirFlag)); err != nil {
		return err
	}

	if err := r.Check(); err != nil {
		return usage(cmd, err.Error())
	}

	for i, other := range c.Routes {
		if other.Filters() == r.Filters() {
			return &hintError{
				fmt.Errorf("there is a route for %s already", r.Filters()),
				fmt.Sprintf("To change it, first run: asentry route remove %d", i+1),
			}
		}
	}

	at := len(c.Routes)
	if cmd.Bool(firstFlag) {
		at = 0
	}

	c.Routes = slices.Insert(c.Routes, at, r)

	if err := c.Save(p); err != nil {
		return err
	}

	a.infof("Added route %d: %s", at+1, routeLine(r))

	return nil
}

// routeDir is the pattern as it is kept: one for a directory that is typed as it
// is called from here is still for it from elsewhere.
func routeDir(pattern string) (string, error) {
	if pattern == "" || strings.HasPrefix(pattern, "~") {
		return pattern, nil
	}

	return filepath.Abs(pattern)
}

// routeLine says what a route does.
func routeLine(r config.Route) string {
	return r.Filters() + " to " + strings.Join(r.To, ", ")
}

func (a *App) routeList(_ context.Context, cmd *cli.Command) error {
	if err := noArgs(cmd); err != nil {
		return err
	}

	_, c, err := load()
	if err != nil {
		return err
	}

	if cmd.Bool(jsonFlag) {
		e := json.NewEncoder(a.Stdout)
		e.SetIndent("", "  ")
		e.SetEscapeHTML(false) // an address can be like Me <me@example.org>

		return e.Encode(struct {
			Routes []config.Route `json:"routes"`
			// To is who gets what no route is for.
			To []string `json:"to"`
		}{append([]config.Route{}, c.Routes...), append([]string{}, c.To...)})
	}

	rows := make([][]string, 0, len(c.Routes)+1)
	for i, r := range c.Routes {
		rows = append(rows, []string{strconv.Itoa(i + 1), r.Filters(), strings.Join(r.To, ", ")})
	}

	rest := "nobody yet"
	if len(c.To) > 0 {
		rest = strings.Join(c.To, ", ")
	}

	a.printTable(append(rows, []string{"", "the rest", rest}))

	return nil
}

func (a *App) routeRemove(_ context.Context, cmd *cli.Command) error {
	p, c, err := load()
	if err != nil {
		return err
	}

	if !cmd.Args().Present() {
		return usage(cmd, "which route? Give its NUMBER in: asentry route list")
	}

	var gone []int

	for _, arg := range cmd.Args().Slice() {
		n, err := strconv.Atoi(arg)
		if err != nil || n < 1 || n > len(c.Routes) {
			return usage(cmd, fmt.Sprintf("there is no route %q, see: asentry route list", arg))
		}

		gone = append(gone, n-1)
	}

	// From the last, as the numbers of those after one change with it.
	slices.Sort(gone)

	for _, i := range slices.Backward(slices.Compact(gone)) {
		a.infof("Removed route %d: %s", i+1, routeLine(c.Routes[i]))

		c.Routes = slices.Delete(c.Routes, i, i+1)
	}

	return c.Save(p)
}

// recipients is who gets the email of e.
func recipients(c config.Config, e event.Event) []string {
	// Without a home there is no telling what a pattern with ~ is for.
	home, _ := os.UserHomeDir()

	return c.Recipients(e, home)
}
