// Package names remembers what each session was called in its first email. All
// emails about a session have to have the same subject, or mail programs don't
// keep them together, while its name can change: agents make one up while the
// first turn goes on, and users rename sessions.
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

// maxAge is how long after its last email a session's name is forgotten. Gmail
// adds nothing to a conversation after a week.
const maxAge = 30 * 24 * time.Hour

// Names is the names of one home's sessions, a file each.
type Names struct {
	Paths config.Paths
}

// Get is what e's session was called in its first email. ok is false if there was
// none.
func (n Names) Get(e event.Event) (name string, ok bool, err error) {
	b, err := os.ReadFile(n.file(e))
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}

	if err != nil {
		return "", false, err
	}

	now := time.Now()

	return string(b), true, os.Chtimes(n.file(e), now, now)
}

// Keep makes the name e's session has now the one to get from then on, also when
// it has none.
func (n Names) Keep(e event.Event) error {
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
