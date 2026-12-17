package journal_test

import (
	"bytes"
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/journal"
	"github.com/ysmood/got"
)

func setup(t *testing.T) (got.G, journal.Journal) {
	t.Helper()

	return got.T(t), journal.Journal{Paths: config.Paths{Home: t.TempDir()}}
}

func TestEntries(t *testing.T) {
	g, j := setup(t)

	entries, err := j.Entries()
	g.E(err)
	g.Len(entries, 0)

	j.Event(event.Event{Agent: "claude", Kind: event.Done, Dir: "/my repos/app: x", Text: "private"}, "sent")
	j.Print("hook: it broke\nbadly in two lines")

	entries, err = j.Entries()
	g.E(err)
	g.Must().Len(entries, 2)

	g.Eq(entries[0].Agent, "claude")
	g.Eq(entries[0].Text, "done in /my repos/app: x: sent")
	g.Lt(time.Since(entries[0].Time), time.Minute)

	g.Eq(entries[1].Agent, "")
	g.Eq(entries[1].Text, "hook: it broke badly in two lines")
}

func TestRotates(t *testing.T) {
	g, j := setup(t)

	g.E(os.WriteFile(j.Paths.LogFile(), bytes.Repeat([]byte("x"), 1<<20+1), 0o600))
	j.Print("new")

	lines, err := j.Lines()
	g.E(err)
	g.Must().Len(lines, 1)
	g.Has(lines[0], " new")
	g.E(os.Stat(j.Paths.LogFile() + ".1"))
}

// buffer is a writer that can be read meanwhile.
type buffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.b.Write(p)
}

func (b *buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.b.String()
}

func TestFollow(t *testing.T) {
	g, j := setup(t)
	j.Print("before")

	ctx, cancel := context.WithCancel(context.Background())
	out, done := &buffer{}, make(chan error)

	go func() { done <- j.Follow(ctx, out) }()

	wait := func(s string) {
		g.Helper()

		for range 100 {
			if strings.Contains(out.String(), s) {
				return
			}

			// What was there when Follow started isn't shown, so keep adding.
			j.Print(s)
			time.Sleep(50 * time.Millisecond)
		}

		g.Logf("%q never came: %s", s, out.String())
		g.FailNow()
	}

	wait("first")

	// The log is set aside, and a new one begins.
	g.E(os.Rename(j.Paths.LogFile(), j.Paths.LogFile()+".1"))
	wait("second")

	cancel()
	g.E(<-done)
	g.False(strings.Contains(out.String(), "before"))
}
