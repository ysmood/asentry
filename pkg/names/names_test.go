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

	get := func(e event.Event) (string, bool) {
		name, ok, err := n.Get(e)
		g.E(err)

		return name, ok
	}

	// An id comes from outside, and must not lead anywhere.
	const codex, id = "codex", "../../s1"

	first := event.Event{Agent: codex, Session: id, SessionName: "Fix the login"}
	unnamed := event.Event{Agent: "claude", Session: id}

	_, ok := get(first)
	g.False(ok)

	g.E(n.Keep(first))
	g.E(n.Keep(unnamed))

	name, ok := get(event.Event{Agent: codex, Session: id, SessionName: "renamed"})
	g.True(ok)
	g.Eq(name, "Fix the login")

	// Having had no name is remembered too.
	name, ok = get(unnamed)
	g.True(ok)
	g.Eq(name, "")

	// What is used is kept, and what isn't is forgotten in time.
	files, err := filepath.Glob(filepath.Join(n.Paths.Names(), "*"))
	g.E(err)
	g.Len(files, 2)

	for _, f := range files {
		old := time.Now().Add(-40 * 24 * time.Hour)
		g.E(os.Chtimes(f, old, old))
	}

	get(first)
	g.E(n.Keep(event.Event{Agent: codex, Session: "s2"}))

	_, ok = get(first)
	g.True(ok)

	_, ok = get(unnamed)
	g.False(ok)
}
