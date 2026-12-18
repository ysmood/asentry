package config_test

import (
	"testing"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/got"
)

func TestRecipients(t *testing.T) {
	g := got.T(t)

	const home, app, me = "/home/u", "/repos/app", "me@example.org"

	// to is who gets the events of an agent that works in dir, when there is a
	// route for the pattern.
	to := func(pattern, dir string) string {
		c := config.Config{To: []string{me}, Routes: []config.Route{{Dir: pattern, To: []string{"work@example.org"}}}}
		g.Desc("%s", pattern).E(c.Routes[0].Check())

		return c.Recipients(event.Event{Dir: dir}, home)[0]
	}

	for _, tc := range []struct {
		pattern string
		dirs    []string // that it is for
		others  []string
	}{
		// A project has directories too.
		{"~/work", []string{home + "/work", home + "/work/app/cmd"}, []string{home + "/work2", home, "/work", ""}},
		{"~", []string{home, home + "/app"}, []string{"/home/v", "/"}},
		{app + "/", []string{app}, []string{"/repos"}},
		{"/repos/*-api", []string{"/repos/shop-api", "/repos/shop-api/cmd"}, []string{"/repos/shop", "/repos/a/shop-api"}},
		{"/repos/**/secret", []string{"/repos/secret", "/repos/a/b/secret/x"}, []string{"/repos/a", "/secret"}},
		{"/**", []string{"/", app}, []string{""}},
	} {
		for _, dir := range tc.dirs {
			g.Desc("%s is for %s", tc.pattern, dir).Eq(to(tc.pattern, dir), "work@example.org")
		}

		for _, dir := range tc.others {
			g.Desc("%s isn't for %s", tc.pattern, dir).Eq(to(tc.pattern, dir), me)
		}
	}

	// The first that is for an event has it.
	c := config.Config{To: []string{me}, Routes: []config.Route{
		{Dir: app, To: []string{"app@example.org"}},
		{Dir: "/repos", To: []string{"repos@example.org", "team@example.org"}},
		{Dir: "/repos/web", To: []string{"never@example.org"}},
	}}

	for dir, want := range map[string][]string{
		app:          {"app@example.org"},
		"/repos/web": {"repos@example.org", "team@example.org"},
		home:         {me},
	} {
		g.Desc("%s", dir).Eq(c.Recipients(event.Event{Dir: dir}, home), want)
	}
}

// A route that would do nothing, or take what it doesn't look like, is refused.
func TestLoadRoutes(t *testing.T) {
	g := got.T(t)

	c, err := config.Load(write(t, g, `{"routes": [{"dir": "~/work", "to": ["Work <work@example.org>"]}]}`))
	g.E(err)
	g.Eq(c.Routes, []config.Route{{Dir: "~/work", To: []string{"Work <work@example.org>"}}})

	for route, want := range map[string]string{
		`{"to": ["a@b.c"]}`:                         "a route needs a dir",
		`{"dir": "work", "to": ["a@b.c"]}`:          `the dir "work" of a route isn't an absolute path`,
		`{"dir": "~work", "to": ["a@b.c"]}`:         `the dir "~work" of a route isn't an absolute path`,
		`{"dir": "/repos/[app", "to": ["a@b.c"]}`:   `"[app" is malformed`,
		`{"dir": "/repos"}`:                         "the route for dir /repos has no address to send to",
		`{"dir": "/repos", "to": ["a@b.c", "you"]}`: `"you" isn't an email address`,
	} {
		_, err := config.Load(write(t, g, `{"routes": [`+route+`]}`))
		g.Desc("%s", route).Err(err)
		g.Desc("%s", route).Has(err.Error(), want)
	}
}
