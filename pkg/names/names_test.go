package names_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/names"
	"github.com/ysmood/got"
)

func TestNames(t *testing.T) {
	g := got.T(t)
	n := names.Names{Paths: config.Paths{Home: t.TempDir()}}

	// An id comes from outside, and must not lead anywhere.
	const id = "../../s1"

	get := func(agent string) (string, time.Time) {
		name, at, err := n.Get(event.Event{Agent: agent, Session: id})
		g.E(err)

		return name, at
	}

	set := func(agent, name string) {
		g.E(n.Set(event.Event{Agent: agent, Session: id, SessionName: name}))
	}

	name, at := get("codex")
	g.Eq(name, "")
	g.True(at.IsZero())

	set("codex", "Fix the login")
	set("claude", "another")
	set("codex", "Renamed")

	name, at = get("codex")
	g.Eq(name, "Renamed")
	g.Lt(time.Since(at), time.Minute)

	// They are forgotten in time.
	files, err := filepath.Glob(filepath.Join(n.Paths.Names(), "*"))
	g.E(err)
	g.Len(files, 2)

	for _, f := range files {
		old := time.Now().Add(-40 * 24 * time.Hour)
		g.E(os.Chtimes(f, old, old))
	}

	set("claude", "another")

	name, _ = get("codex")
	g.Eq(name, "")

	name, _ = get("claude")
	g.Eq(name, "another")
}
