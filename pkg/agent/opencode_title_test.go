package agent_test

import (
	"context"
	"testing"
	"time"

	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/names"
)

func TestOpenCodeRenamed(t *testing.T) {
	g, o, _ := openCode(t)

	payload := []byte(`{"type": "session.renamed", "data": {"sessionID": "s1"}, "title": "Fix the login"}`)
	g.True(o.Renamed(payload))

	e, ok, err := o.Parse(payload)
	g.E(err)
	g.False(ok) // it is nothing to send an email about
	g.Eq(e.Session, "s1")
	g.Eq(e.SessionName, login)

	g.False(o.Renamed([]byte(`{"type": "session.execution.succeeded"}`)))
	g.False(o.Renamed([]byte(`{`)))
}

func TestOpenCodeTitle(t *testing.T) {
	g, o, _ := openCode(t)

	rename := func(session, name string) {
		g.E(names.Names{Paths: o.Env.Paths}.Set(event.Event{Agent: o.Name(), Session: session, SessionName: name}))
	}

	title := func(session, name string, at time.Time) string {
		title, err := o.Title(context.Background(), event.Event{
			Agent: o.Name(), Session: session, SessionName: name, Time: at,
		})
		g.E(err)

		return title
	}

	ago, later := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)

	// Nothing else was told.
	g.Eq(title("s1", login, time.Now()), login)
	g.Eq(title("s1", "", ago), "")

	// What is newer counts, the event or what was told.
	rename("s1", "Renamed")
	g.Eq(title("s1", login, ago), "Renamed")
	g.Eq(title("s1", login, later), login)
	g.Eq(title("s1", "", later), "Renamed")

	// A session without a name is about to get one.
	go func() {
		time.Sleep(200 * time.Millisecond)
		rename("s2", login)
	}()

	g.Eq(title("s2", "", time.Now()), login)

	// The server is being stopped.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := o.Title(ctx, event.Event{Agent: o.Name(), Session: "s3", Time: time.Now()})
	g.Is(err, context.Canceled)
}
