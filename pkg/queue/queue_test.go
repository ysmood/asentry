package queue_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/queue"
	"github.com/ysmood/got"
)

func setup(t *testing.T) (got.G, queue.Queue) {
	t.Helper()

	return got.T(t), queue.Queue{Paths: config.Paths{Home: t.TempDir()}}
}

func TestQueue(t *testing.T) {
	g, q := setup(t)

	files, err := q.List()
	g.E(err)
	g.Len(files, 0)

	ids := map[string]bool{}

	for i := range 20 {
		g.E(q.Add(event.Event{Kind: event.Done, Text: strconv.Itoa(i)}))
	}

	// One still being written, and something else.
	for _, n := range []string{".new-1.json", "notes.txt"} {
		g.E(os.WriteFile(filepath.Join(q.Paths.Queue(), n), nil, 0o600))
	}

	files, err = q.List()
	g.E(err)
	g.Must().Len(files, 20)

	for i, f := range files {
		e, err := queue.Load(f)
		g.E(err)
		g.Eq(e.Text, strconv.Itoa(i))

		ids[queue.ID(f)] = true
	}

	g.Len(ids, 20)

	g.E(queue.Save(files[0], event.Event{Text: "changed"}))

	e, err := queue.Load(files[0])
	g.E(err)
	g.Eq(e.Text, "changed")
}

func TestRepeats(t *testing.T) {
	g, q := setup(t)
	ev := func(session string, k event.Kind) event.Event {
		return event.Event{Agent: "claude", Session: session, Kind: k}
	}

	g.False(q.Repeats(ev("a", event.Question)))
	g.True(q.Repeats(ev("a", event.Permission)))

	g.False(q.Repeats(ev("b", event.Permission)))
	g.False(q.Repeats(ev("a", event.Done)))
	g.False(q.Repeats(ev("a", event.Done)))

	q.ForgetWaits() // not yet
	g.True(q.Repeats(ev("a", event.Permission)))

	// Long after, it is another wait.
	marks := func() []os.DirEntry {
		m, err := os.ReadDir(q.Paths.Waiting())
		g.E(err)

		return m
	}

	for _, m := range marks() {
		past := time.Now().Add(-11 * time.Second)
		g.E(os.Chtimes(filepath.Join(q.Paths.Waiting(), m.Name()), past, past))
	}

	g.False(q.Repeats(ev("a", event.Permission)))

	q.ForgetWaits()
	g.Len(marks(), 1)
}
