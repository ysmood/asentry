// Package names remembers what sessions were renamed to, for agents that tell of it
// only when it happens: that can be after the event an email is about, and before
// the email is sent.
package names

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/fsx"
)

// maxAge is how long a name is remembered. Events that come later have it
// themselves.
const maxAge = 30 * 24 * time.Hour

// Names is the names of one home's sessions, a file each.
type Names struct {
	Paths config.Paths
}

// Get is what e's session was last renamed to, and when. The name is empty if that
// isn't known.
func (n Names) Get(e event.Event) (name string, at time.Time, err error) {
	fi, err := os.Stat(n.file(e))
	if errors.Is(err, fs.ErrNotExist) {
		return "", time.Time{}, nil
	}

	if err != nil {
		return "", time.Time{}, err
	}

	b, err := os.ReadFile(n.file(e))

	return string(b), fi.ModTime(), err
}

// Set remembers that e's session has the name now that e has.
func (n Names) Set(e event.Event) error {
	n.forget()

	return fsx.WriteFile(n.file(e), []byte(e.SessionName), 0o600)
}

func (n Names) file(e event.Event) string { return filepath.Join(n.Paths.Names(), e.SessionKey()) }

// forget removes the names no email needs anymore.
func (n Names) forget() {
	entries, _ := os.ReadDir(n.Paths.Names())
	for _, e := range entries {
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > maxAge {
			_ = os.Remove(filepath.Join(n.Paths.Names(), e.Name()))
		}
	}
}
