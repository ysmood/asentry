package settle_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/ysmood/asentry/pkg/agent"
	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/settle"
	"github.com/ysmood/got"
)

var (
	turn   = agent.Attempt{Turn: "t1", Transcript: "/r.jsonl", Failed: true}
	failed = event.Event{Agent: "codex", Kind: event.Failed, Dir: "/repos/app"}
)

func setup(t *testing.T) (got.G, config.Paths, context.Context) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	return got.T(t), config.Paths{Home: t.TempDir()}, ctx
}

// A turn is waited for once, however many of its attempts fail.
func TestBeginOncePerTurn(t *testing.T) {
	g, p, _ := setup(t)

	_, started, err := settle.Begin(p, turn, failed)
	g.E(err)
	g.True(started)

	_, started, err = settle.Begin(p, turn, failed)
	g.E(err)
	g.False(started)

	_, started, err = settle.Begin(p, agent.Attempt{Turn: "t2"}, failed)
	g.E(err)
	g.True(started)
}

func TestWaitFailed(t *testing.T) {
	g, p, ctx := setup(t)

	file, _, err := settle.Begin(p, turn, failed)
	g.E(err)

	looks := 0
	e, isFailed, err := settle.Wait(ctx, file, func(a agent.Attempt, e *event.Event) (bool, bool, error) {
		g.Eq(a, turn)

		looks++
		e.Error = "overloaded"

		return looks == 3, looks == 3, nil
	})
	g.E(err)
	g.True(isFailed)
	g.Eq(e.Error, "overloaded")
	g.Eq(e.Dir, failed.Dir)

	// The last attempt may be reported after the turn's end was seen.
	_, started, err := settle.Begin(p, turn, failed)
	g.E(err)
	g.False(started)
}

// An attempt that succeeds ends the wait, also when the next one has failed
// again by the time the wait looks: that one has a wait of its own.
func TestWaitRecovered(t *testing.T) {
	g, p, ctx := setup(t)

	running := func(agent.Attempt, *event.Event) (bool, bool, error) { return false, false, nil }

	for _, again := range []bool{false, true} {
		file, started, err := settle.Begin(p, turn, failed)
		g.E(err)
		g.True(started)

		_, isFailed, err := settle.Wait(ctx, file, func(a agent.Attempt, e *event.Event) (bool, bool, error) {
			settle.Recovered(p, failed.Agent, turn)

			if again {
				_, started, err := settle.Begin(p, turn, failed)
				g.E(err)
				g.True(started)
			}

			return running(a, e)
		})
		g.E(err)
		g.False(isFailed)
	}

	_, isFailed, err := settle.Wait(ctx, p.Turns()+"/missing.json", running)
	g.E(err)
	g.False(isFailed)
}

func TestWaitGivesUp(t *testing.T) {
	g, p, _ := setup(t)

	file, _, err := settle.Begin(p, turn, failed)
	g.E(err)

	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()

	_, isFailed, err := settle.Wait(ctx, file, func(agent.Attempt, *event.Event) (bool, bool, error) {
		return false, false, nil
	})
	g.Is(err, context.DeadlineExceeded)
	g.False(isFailed)

	errBroken := errors.New("broken")
	_, _, err = settle.Wait(context.Background(), file, func(agent.Attempt, *event.Event) (bool, bool, error) {
		return false, false, errBroken
	})
	g.Is(err, errBroken)
}

func TestBeginForgets(t *testing.T) {
	g, p, _ := setup(t)

	file, _, err := settle.Begin(p, turn, failed)
	g.E(err)

	past := time.Now().Add(-25 * time.Hour)
	g.E(os.Chtimes(file, past, past))

	_, _, err = settle.Begin(p, agent.Attempt{Turn: "t2"}, failed)
	g.E(err)

	_, err = os.Stat(file)
	g.Err(err)
}
