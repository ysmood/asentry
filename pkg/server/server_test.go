package server_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/mailer"
	"github.com/ysmood/asentry/pkg/queue"
	"github.com/ysmood/asentry/pkg/server"
	"github.com/ysmood/got"
)

var errDown = errors.New("network is down")

// fixture is a server and what it did.
type fixture struct {
	got.G

	server.Server

	mu       sync.Mutex
	tries    int
	sent     []string
	ids      []string
	outcomes []string
	// reply is what comes of a try, given how many came before.
	reply func(n int) error
}

func setup(t *testing.T, reply func(n int) error) *fixture {
	t.Helper()

	dir := t.TempDir()
	f := &fixture{G: got.T(t), reply: reply}

	f.Server = server.Server{
		Queue:     queue.Queue{Paths: config.Paths{Home: filepath.Join(dir, "home")}},
		Exe:       filepath.Join(dir, "asentry"),
		Poll:      5 * time.Millisecond,
		FirstWait: time.Millisecond,
		Send: func(_ context.Context, id string, e event.Event) error {
			f.mu.Lock()
			defer f.mu.Unlock()

			f.ids = append(f.ids, id)
			f.tries++

			err := f.reply(f.tries - 1)
			if err == nil {
				f.sent = append(f.sent, e.Text)
			}

			return err
		},
		Log: func(_ event.Event, outcome string) {
			f.mu.Lock()
			defer f.mu.Unlock()

			f.outcomes = append(f.outcomes, outcome)
		},
	}

	f.E(os.WriteFile(f.Exe, []byte("old"), 0o600))

	return f
}

// start runs the server, until the returned function stops it.
func (f *fixture) start() (stop func() error) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)

	go func() { done <- f.Run(ctx) }()

	f.E(server.AwaitStart(f.Queue.Paths))

	stop = sync.OnceValue(func() error {
		cancel()

		return <-done
	})

	f.Cleanup(func() { _ = stop() })

	return stop
}

func (f *fixture) add(texts ...string) {
	for _, s := range texts {
		f.E(f.Queue.Add(event.Event{Kind: event.Done, Text: s, Time: time.Now()}))
	}
}

func (f *fixture) queued() int {
	files, err := f.Queue.List()
	f.E(err)

	return len(files)
}

// wait waits until is holds.
func (f *fixture) wait(is func() bool) {
	f.Helper()

	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		f.mu.Lock()
		ok := is()
		f.mu.Unlock()

		if ok {
			return
		}
	}

	f.Logf("it never came to it: tries %d, sent %v, outcomes %v", f.tries, f.sent, f.outcomes)
	f.FailNow()
}

func (f *fixture) waitSent(want ...string) {
	f.Helper()

	f.wait(func() bool { return len(f.sent) >= len(want) })
	f.Eq(f.sent, want)
}

func ok(int) error { return nil }

func TestSendsInOrderAndAsTheyCome(t *testing.T) {
	f := setup(t, ok)

	want := make([]string, 20)
	for i := range want {
		want[i] = strconv.Itoa(i)
	}

	f.add(want[:15]...)
	f.start()
	f.waitSent(want[:15]...)

	f.add(want[15:]...)
	f.waitSent(want...)
	f.wait(func() bool { return f.queued() == 0 })

	// Each has an id of its own, by which a service can know one it got before.
	f.Len(slices.Compact(slices.Sorted(slices.Values(f.ids))), len(want))
}

// It never gives up, whatever the reason, and says so once.
func TestTriesForever(t *testing.T) {
	const fails = 30

	f := setup(t, func(n int) error {
		if n < fails {
			return &mailer.RetryError{Err: errDown}
		}

		return nil
	})

	// Old news is sent too.
	f.E(f.Queue.Add(event.Event{Text: "old", Time: time.Now().Add(-1000 * time.Hour)}))
	f.add("a")
	f.start()

	// The pauses double, but another event has it try at once.
	for n := 1; n <= fails; n++ {
		f.wait(func() bool { return f.tries >= n })
		f.E(os.WriteFile(f.Queue.Paths.ConfigFile(), []byte(strconv.Itoa(n)), 0o600))
	}

	f.waitSent("old", "a")
	f.Len(f.outcomes, 3)
	f.Eq(f.outcomes[0], "kept to try again: network is down")
	f.Len(slices.Compact(slices.Clone(f.ids)), 2)
}

// What the user has to fix is tried again as soon as they did, and any other time
// it is worth it.
func TestTriesAgainOnceThingsChange(t *testing.T) {
	var broken sync.Map

	broken.Store("is", true)

	f := setup(t, func(int) error {
		if v, _ := broken.Load("is"); v == true {
			return mailer.ErrRefused
		}

		return nil
	})
	f.FirstWait = time.Hour

	f.add("a")
	f.start()
	f.wait(func() bool { return f.tries == 1 })

	f.add("b")
	f.wait(func() bool { return f.tries == 2 })

	broken.Store("is", false)
	f.E(os.WriteFile(f.Queue.Paths.ConfigFile(), []byte("fixed"), 0o600))
	f.waitSent("a", "b")
}

// The wait a service asks for is kept to, also when something changes.
func TestWaitsAsAsked(t *testing.T) {
	const asked = 200 * time.Millisecond

	f := setup(t, func(n int) error {
		if n == 0 {
			return &mailer.RetryError{After: asked, Err: errDown}
		}

		return nil
	})

	f.add("a")

	start := time.Now()

	f.start()
	f.wait(func() bool { return f.tries == 1 })
	f.add("b")
	f.waitSent("a", "b")
	f.Gte(time.Since(start), asked)
}

// An event that can never be sent doesn't hold up the ones behind it.
func TestDropsHopeless(t *testing.T) {
	f := setup(t, func(n int) error {
		if n == 0 {
			return &mailer.RejectedError{Err: errors.New("no subject")}
		}

		return nil
	})

	f.add("refused", "good")
	f.E(os.WriteFile(filepath.Join(f.Queue.Paths.Queue(), "0.json"), []byte("{"), 0o600))
	f.start()

	f.waitSent("good")
	f.wait(func() bool { return f.queued() == 0 })
	f.Eq(f.outcomes, []string{"dropped, unreadable: 0.json", "dropped: no subject", "sent"})
}

// What an event is completed with stays the same, however often it is tried and
// by how many servers: a service wouldn't know it again otherwise.
func TestPreparesOnce(t *testing.T) {
	var up sync.Map

	f := setup(t, func(int) error {
		if _, is := up.Load("is"); !is {
			return errDown
		}

		return nil
	})

	prepared := 0
	f.Prepare = func(_ context.Context, e *event.Event) bool {
		if e.Transcript == "" {
			return false
		}

		prepared++
		e.Text += strconv.Itoa(prepared)
		e.Transcript = ""

		return true
	}

	f.E(f.Queue.Add(event.Event{Text: "a", Transcript: "/t"}))

	stop := f.start()

	f.wait(func() bool { return f.tries >= 3 })
	f.E(stop())
	f.Eq(f.queued(), 1)

	up.Store("is", true)
	f.start()
	f.waitSent("a1")
}

func TestOneServer(t *testing.T) {
	f := setup(t, ok)
	f.False(server.Running(f.Queue.Paths))

	f.start()
	f.True(server.Running(f.Queue.Paths))

	f.E(f.Run(context.Background())) // returns, as the other serves
	f.True(server.Running(f.Queue.Paths))
}

// However many look whether it runs, a server that starts isn't kept from it.
func TestStartsWhileLookedAt(t *testing.T) {
	f := setup(t, ok)
	f.E(os.MkdirAll(f.Queue.Paths.Home, 0o700))
	f.E(os.WriteFile(f.Queue.Paths.ServerLock(), nil, 0o600))

	ctx, cancel := context.WithCancel(context.Background())
	f.Cleanup(cancel)

	for range 4 {
		go func() {
			for ctx.Err() == nil {
				server.Running(f.Queue.Paths)
			}
		}()
	}

	for i := range 20 {
		f.add(strconv.Itoa(i))

		stop := f.start()

		f.wait(func() bool { return len(f.sent) == i+1 })
		f.E(stop())
	}
}

func TestStop(t *testing.T) {
	f := setup(t, func(int) error { return errDown })
	f.FirstWait = time.Hour

	stopped, err := server.Stop(f.Queue.Paths)
	f.E(err)
	f.False(stopped)

	f.add("a")

	stop := f.start()

	f.wait(func() bool { return f.tries == 1 }) // it is in a long pause now

	stopped, err = server.Stop(f.Queue.Paths)
	f.E(err)
	f.True(stopped)
	f.E(stop())
	f.Eq(f.queued(), 1)

	// A request to stop left behind isn't for the next server.
	f.E(os.WriteFile(f.Queue.Paths.ServerStop(), nil, 0o600))
	f.start()
	time.Sleep(50 * time.Millisecond)
	f.True(server.Running(f.Queue.Paths))
}

// Others may be about to start when it is stopped, as when several events came at
// once.
func TestStopAll(t *testing.T) {
	f := setup(t, ok)

	var wg sync.WaitGroup

	for range 10 {
		wg.Go(func() { f.E(f.Run(context.Background())) })
	}

	f.E(server.AwaitStart(f.Queue.Paths))

	for range 10 {
		_, err := server.Stop(f.Queue.Paths)
		f.E(err)
		time.Sleep(10 * time.Millisecond)
	}

	done := make(chan struct{})

	go func() {
		wg.Wait()
		close(done)
	}()

	for {
		select {
		case <-done:
			f.False(server.Running(f.Queue.Paths))

			return
		case <-time.After(50 * time.Millisecond):
			_, err := server.Stop(f.Queue.Paths)
			f.E(err)
		}
	}
}

// After an upgrade, the new program takes over.
func TestReplaced(t *testing.T) {
	f := setup(t, ok)
	done := make(chan error, 1)

	go func() { done <- f.Run(context.Background()) }()

	f.E(server.AwaitStart(f.Queue.Paths))
	time.Sleep(50 * time.Millisecond)
	f.E(os.WriteFile(f.Exe, []byte("new one"), 0o600))

	select {
	case err := <-done:
		f.Is(err, server.ErrReplaced)
	case <-time.After(10 * time.Second):
		f.Fatal("it goes on")
	}

	f.False(server.Running(f.Queue.Paths))
}
