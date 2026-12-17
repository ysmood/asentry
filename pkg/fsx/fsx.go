// Package fsx writes files so that nobody reads half of one.
package fsx

import (
	"os"
	"path/filepath"
)

// WriteFile writes data to path in one step, creating its directory (for the
// user only) when missing: whoever opens path finds the old content or the new
// one, never a part.
func WriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	// The leading dot hides it from whoever lists the directory (see queue.List).
	tmp, err := os.CreateTemp(dir, ".new-*")
	if err != nil {
		return err
	}

	// Gone already when it was renamed into place.
	defer func() { _ = os.Remove(tmp.Name()) }()

	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(perm)
	}

	if cerr := tmp.Close(); err == nil {
		err = cerr
	}

	if err != nil {
		return err
	}

	return os.Rename(tmp.Name(), path)
}
