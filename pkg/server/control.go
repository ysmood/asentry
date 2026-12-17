package server

import (
	"errors"
	"os"
	"time"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/fsx"
	"github.com/ysmood/asentry/pkg/lock"
)

// holdTimeout is how long a server tries to get the lock: someone looking
// whether one runs holds it for an instant.
const holdTimeout = time.Second

// changeTimeout bounds how long a server takes to stop or to start.
const changeTimeout = 15 * time.Second

// look is how often to look whether it has.
const look = 20 * time.Millisecond

func hold(p config.Paths) (*os.File, error) {
	for end := time.Now().Add(holdTimeout); ; time.Sleep(look) {
		l, err := lock.Hold(p.ServerLock())
		if !errors.Is(err, lock.ErrHeld) || time.Now().After(end) {
			return l, err
		}
	}
}

// Running reports whether the home has a server running.
func Running(p config.Paths) bool { return lock.Held(p.ServerLock()) }

// Stop has the home's server stop, and waits until it did. It reports whether
// there was one. What is queued stays there.
func Stop(p config.Paths) (bool, error) {
	if !Running(p) {
		return false, nil
	}

	var err error

	stopped := await(func() bool {
		if !Running(p) {
			return true
		}

		// A server takes the file away when it starts or stops. If one is there
		// nevertheless, it was about to start when the other stopped.
		if _, serr := os.Stat(p.ServerStop()); serr != nil {
			err = fsx.WriteFile(p.ServerStop(), nil, 0o600)
		}

		return err != nil
	})

	if err == nil && !stopped {
		err = errors.New("the server doesn't stop")
	}

	return true, err
}

// AwaitStart waits until the home has a server running.
func AwaitStart(p config.Paths) error {
	if !await(func() bool { return Running(p) }) {
		return errors.New("the server doesn't start, see " + p.ServerLog())
	}

	return nil
}

func await(done func() bool) bool {
	for end := time.Now().Add(changeTimeout); time.Now().Before(end); time.Sleep(look) {
		if done() {
			return true
		}
	}

	return false
}
