package lock_test

import (
	"path/filepath"
	"testing"

	"github.com/ysmood/asentry/pkg/lock"
	"github.com/ysmood/got"
)

func TestHold(t *testing.T) {
	g := got.T(t)
	path := filepath.Join(t.TempDir(), "new", "server.lock")

	f, err := lock.Hold(path)
	g.E(err)

	_, err = lock.Hold(path)
	g.Is(err, lock.ErrHeld)

	g.E(f.Close())

	f, err = lock.Hold(path)
	g.E(err)
	g.E(f.Close())
}
