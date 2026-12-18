package app_test

import (
	"encoding/json"
	"testing"

	"github.com/ysmood/asentry/pkg/config"
)

// remove is a command of asentry and of asentry route.
const remove = "remove"

// What someone does who wants to hear of a project at another address.
func TestRoute(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())

	const work, team = "work@example.org", "Team <team@example.org>"

	const add, list, dir, repos = "add", "list", "--dir", "/repos"

	route := func(args ...string) string {
		return e.must("", append([]string{"route"}, args...)...)
	}

	report := func(dir string) []string {
		p := stop(passed)
		p["cwd"] = dir
		e.hook(p)

		return e.next().To
	}

	e.Eq(route(list), "  the rest  "+to+"\n")
	e.Eq(report(project), []string{to})

	e.Has(route(add, dir, repos, work), "Added route 1: dir /repos to "+work)
	e.Has(route(add, dir, "/repos/*-api", "--first", team, to),
		"Added route 1: dir /repos/*-api to "+team+", "+to)

	// The server hears of it without being told.
	e.Eq(report(project), []string{work})
	e.Eq(report("/repos/shop-api/cmd"), []string{team, to})
	e.Eq(report("/home/u/app"), []string{to})

	e.Eq(route(list), "1  dir /repos/*-api  "+team+", "+to+"\n"+
		"2  dir /repos        "+work+"\n"+
		"   the rest          "+to+"\n")
	e.Has(e.must("", "status"), "with Resend.\n2 routes to other addresses, see: asentry route list\n")

	var listed struct {
		Routes []config.Route
		To     []string
	}

	e.E(json.Unmarshal([]byte(route(list, "--json")), &listed))
	e.Eq(listed.Routes, []config.Route{{Dir: "/repos/*-api", To: []string{team, to}}, {Dir: repos, To: []string{work}}})
	e.Eq(listed.To, []string{to})

	// A test email goes where the events of the directory it is sent from do, which
	// can be named as it is called from there.
	route(add, dir, ".", "here@example.org")
	e.Has(e.must("", "test"), "Sent an email to here@example.org .")
	e.Eq(e.next().To, []string{"here@example.org"})

	out := route(remove, "3", "1", "3")
	e.Has(out, "Removed route 3: dir ")
	e.Has(out, " to here@example.org\nRemoved route 1: ") // from the last, as numbers change
	e.Eq(route(list), "1  dir /repos  "+work+"\n   the rest    "+to+"\n")

	for _, tc := range []struct {
		code int
		want string
		args []string
	}{
		{2, "a route needs an ADDRESS to send to\nRun: asentry route add --help", []string{add, dir, repos}},
		{2, "a route needs --dir", []string{add, work}},
		{2, `"nobody" isn't an email address`, []string{add, dir, "/home", "nobody"}},
		{2, `"[app" is malformed`, []string{add, dir, "/repos/[app", work}},
		{1, "there is a route for dir /repos already\nTo change it, first run: asentry route remove 1",
			[]string{add, dir, repos, team}},
		{2, `there is no route "2", see: asentry route list`, []string{remove, "2"}},
		{2, "which route?", []string{remove}},
		{2, `unexpected argument "all"`, []string{list, "all"}},
		{2, "unknown command \"ad\"\nDid you mean: asentry route add", []string{"ad"}},
	} {
		out, code := e.run("", append([]string{"route"}, tc.args...)...)
		e.Desc("%v", tc.args).Eq(code, tc.code)
		e.Desc("%v", tc.args).Has(out, tc.want)
	}

	e.Eq(route(list), "1  dir /repos  "+work+"\n   the rest    "+to+"\n")
}
