package config

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/ysmood/asentry/pkg/event"
)

// Route sends the events it is for to other addresses than Config.To. It is for
// an event that passes all of its filters.
type Route struct {
	// Dir is a filter by the directory the agent works in: a pattern for it, or for
	// one above it. In a name * stands for any characters, ** for any number of
	// directories, and a ~ at the start for the user's home directory.
	Dir string `json:"dir,omitempty"`
	// To is who gets the emails.
	To []string `json:"to"`
}

// Recipients is who gets the email of e: those of the first route that is for it,
// or else To. home is the user's home directory.
func (c Config) Recipients(e event.Event, home string) []string {
	for _, r := range c.Routes {
		if r.matches(e, home) {
			return r.To
		}
	}

	return c.To
}

// Filters is what an event has to be like for the route, for people to read.
func (r Route) Filters() string { return "dir " + r.Dir }

// Check finds what would make a route do nothing, or something else than it
// looks like.
func (r Route) Check() error {
	if r.Dir == "" {
		return errors.New("a route needs a dir: what no route is for goes to the addresses of \"to\"")
	}

	if d := filepath.ToSlash(r.Dir); d != "~" && !strings.HasPrefix(d, "~/") && !filepath.IsAbs(r.Dir) && !path.IsAbs(d) {
		return fmt.Errorf("the dir %q of a route isn't an absolute path, nor does it start with ~/", r.Dir)
	}

	for _, name := range dirNames(r.Dir) {
		if _, err := path.Match(name, ""); err != nil {
			return fmt.Errorf("the dir %q of a route isn't a pattern: %q is malformed", r.Dir, name)
		}
	}

	if len(r.To) == 0 {
		return fmt.Errorf("the route for %s has no address to send to", r.Filters())
	}

	for _, a := range r.To {
		if err := CheckAddress(a); err != nil {
			return err
		}
	}

	return nil
}

func (r Route) matches(e event.Event, home string) bool {
	if e.Dir == "" {
		return false
	}

	pattern := r.Dir
	if rest, ok := strings.CutPrefix(pattern, "~"); ok {
		pattern = home + "/" + rest
	}

	return dirMatches(dirNames(pattern), dirNames(e.Dir))
}

// dirNames is the names a path is made of.
func dirNames(dir string) []string {
	return strings.FieldsFunc(filepath.ToSlash(dir), func(r rune) bool { return r == '/' })
}

// dirMatches reports whether the pattern is for the directory, or one above it:
// a project has directories too.
func dirMatches(pattern, dir []string) bool {
	if len(pattern) == 0 {
		return true
	}

	if pattern[0] == "**" {
		for i := range len(dir) + 1 {
			if dirMatches(pattern[1:], dir[i:]) {
				return true
			}
		}

		return false
	}

	if len(dir) == 0 {
		return false
	}

	ok, _ := path.Match(pattern[0], dir[0])

	return ok && dirMatches(pattern[1:], dir[1:])
}
