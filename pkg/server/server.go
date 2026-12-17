// Package server sends the queued events, one after the other, for as long as it
// runs. An event leaves the queue when its email is sent, and not before: while
// that fails, the server tries again, forever.
package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/lock"
	"github.com/ysmood/asentry/pkg/mailer"
	"github.com/ysmood/asentry/pkg/queue"
)

const (
	// poll is how often the server looks for something to do, which costs it a look
	// at a few files.
	poll = 500 * time.Millisecond
	// firstWait and maxWait bound the pause between tries, which doubles.
	firstWait = time.Second
	maxWait   = 5 * time.Minute
	// maxAsked bounds how long a pause a service can ask for.
	maxAsked = time.Hour
)

// ErrReplaced is why Run returns when the program it is part of was replaced by
// another, which should take over.
var ErrReplaced = errors.New("the program was replaced")

// Server sends the queue.
type Server struct {
	Queue queue.Queue
	// Send sends an event. The id is the same each time it is tried. For the error
	// see mailer.Mailer.
	Send func(ctx context.Context, id string, e event.Event) error
	// Prepare completes an event before it is first sent, and reports whether it
	// had to. Trying again sends the same, or a service would take it for another.
	Prepare func(ctx context.Context, e *event.Event) bool
	// Log records what became of an event.
	Log func(e event.Event, outcome string)
	// Exe is the program the server is part of.
	Exe string

	// Poll and FirstWait override the constants of those names, for tests.
	Poll, FirstWait time.Duration
}

// Run serves until ctx is done or it is asked to stop (see Stop). When another
// server runs already it returns at once.
func (s *Server) Run(ctx context.Context) error {
	l, err := hold(s.Queue.Paths)
	if errors.Is(err, lock.ErrHeld) {
		return nil
	}

	if err != nil {
		return err
	}

	defer func() { _ = l.Close() }()

	// One left from before isn't for this server.
	_ = os.Remove(s.Queue.Paths.ServerStop())

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	// Also in the middle of sending.
	go s.watch(ctx, cancel)

	s.serve(ctx)

	if errors.Is(context.Cause(ctx), ErrReplaced) {
		return ErrReplaced
	}

	_ = os.Remove(s.Queue.Paths.ServerStop())

	return nil
}

// watch ends the server when it is asked to, or its program was replaced.
func (s *Server) watch(ctx context.Context, end context.CancelCauseFunc) {
	started, seen := stamp(s.Exe), stamp(s.Exe)

	for s.sleep(ctx, s.poll()) {
		if _, err := os.Stat(s.Queue.Paths.ServerStop()); err == nil {
			end(nil)

			return
		}

		// Only once it is the same twice, as it may be still being written.
		now := stamp(s.Exe)
		if now != started && now != "" && now == seen {
			end(ErrReplaced)

			return
		}

		seen = now
	}
}

// serve sends what is queued, as it comes, until ctx is done.
func (s *Server) serve(ctx context.Context) {
	wait, problem := s.firstWait(), ""

	for ctx.Err() == nil {
		before := s.state()

		files, err := s.Queue.List()
		if err == nil && len(files) == 0 {
			s.Queue.ForgetWaits()
			s.await(ctx, before, time.Time{})

			continue
		}

		var e event.Event
		if err == nil {
			e, err = s.deliver(ctx, files[0])
		}

		if err == nil {
			wait, problem = s.firstWait(), ""

			continue
		}

		if ctx.Err() != nil {
			return
		}

		// Once, not for every try of the same.
		if problem != err.Error() {
			problem = err.Error()
			s.Log(e, "kept to try again: "+problem)
		}

		s.pause(ctx, before, err, wait)

		wait = min(wait*2, maxWait)
	}
}

// pause waits before the next try, after one that failed with err.
func (s *Server) pause(ctx context.Context, before state, err error, wait time.Duration) {
	var retry *mailer.RetryError

	if errors.As(err, &retry) && retry.After > wait {
		// What the service asks for is kept to, whatever happens meanwhile.
		s.sleep(ctx, min(retry.After, maxAsked))

		return
	}

	s.await(ctx, before, time.Now().Add(wait))
}

// deliver sends the event in file and removes it, also when it can never be
// sent: it must not hold up the ones behind it. After an error the event is still
// there.
func (s *Server) deliver(ctx context.Context, file string) (event.Event, error) {
	e, err := queue.Load(file)
	if errors.Is(err, fs.ErrNotExist) {
		return e, nil // someone removed it
	}

	if err != nil {
		s.Log(e, "dropped, unreadable: "+filepath.Base(file))

		return e, os.Remove(file)
	}

	if s.Prepare != nil && s.Prepare(ctx, &e) {
		if err := queue.Save(file, e); err != nil {
			return e, err
		}
	}

	err = s.Send(ctx, queue.ID(file), e)

	var rejected *mailer.RejectedError

	switch {
	case errors.As(err, &rejected):
		s.Log(e, "dropped: "+err.Error())
	case err != nil:
		return e, err
	default:
		s.Log(e, "sent")
	}

	return e, os.Remove(file)
}

// state is what the server waits to change: the queue, as the network may be back
// when another event comes, and the settings, as the user may have fixed them.
type state struct{ newest, config string }

func (s *Server) state() state {
	st := state{config: stamp(s.Queue.Paths.ConfigFile())}

	if files, err := s.Queue.List(); err == nil && len(files) > 0 {
		st.newest = files[len(files)-1]
	}

	return st
}

// await waits until the state isn't before anymore, or until a time if one is
// given.
func (s *Server) await(ctx context.Context, before state, until time.Time) {
	for s.sleep(ctx, s.poll()) {
		if s.state() != before || (!until.IsZero() && !time.Now().Before(until)) {
			return
		}
	}
}

// sleep waits for d, and reports whether ctx lasted.
func (s *Server) sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func (s *Server) poll() time.Duration {
	if s.Poll > 0 {
		return s.Poll
	}

	return poll
}

func (s *Server) firstWait() time.Duration {
	if s.FirstWait > 0 {
		return s.FirstWait
	}

	return firstWait
}

// stamp changes when the file at path does, and is empty when there is none.
func stamp(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		return ""
	}

	return fmt.Sprint(fi.ModTime().UnixNano(), fi.Size())
}
