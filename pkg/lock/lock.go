// Package lock lets one process at a time do a job: it holds an exclusive lock
// on a file for as long as it runs, and the OS drops the lock however the
// process ends.
package lock

import (
	"errors"
	"os"
	"path/filepath"
)

// ErrHeld is returned by Hold when another process already holds the lock.
var ErrHeld = errors.New("the lock is held by another process")

// Held reports whether a process holds the lock at path. To find out it takes the
// lock for an instant if it is free, so whoever wants it for good has to try more
// than once.
func Held(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}

	defer func() { _ = f.Close() }()

	return lockBusy(tryLock(f))
}

// Hold creates the lock file at path and takes its exclusive lock without
// waiting. Closing the returned file releases it, and so does the process dying
// any other way. The file itself is left there.
func Hold(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}

	if err := tryLock(f); err != nil {
		_ = f.Close()

		if lockBusy(err) {
			return nil, ErrHeld
		}

		return nil, err
	}

	return f, nil
}
