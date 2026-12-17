// Package queue keeps the events waiting to be sent on disk, a file each, so
// the hook that reports one needn't wait for the email, and none is lost when the
// network is down.
package queue

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/fsx"
)

// ext ends the name of every queued event's file.
const ext = ".json"

// repeatWindow is how soon after a session said it waits for the user another
// such event is the same wait: Claude Code's notification of a question comes
// about six seconds after the question.
const repeatWindow = 10 * time.Second

// Queue is the events of one home waiting to be sent.
type Queue struct {
	Paths config.Paths
}

// Add queues e. Files sort by name in the order they were added.
func (q Queue) Add(e event.Event) error {
	name := fmt.Sprintf("%020d-%s%s", time.Now().UnixNano(), rand.Text()[:8], ext)

	return Save(filepath.Join(q.Paths.Queue(), name), e)
}

// ID tells the event in file from all others.
func ID(file string) string { return strings.TrimSuffix(filepath.Base(file), ext) }

// Save makes e the event queued in file.
func Save(file string, e event.Event) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}

	return fsx.WriteFile(file, b, 0o600)
}

// List is the files of the queued events, the oldest first.
func (q Queue) List() ([]string, error) {
	entries, err := os.ReadDir(q.Paths.Queue())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	var files []string

	for _, e := range entries {
		// One still being written starts with a dot (see fsx.WriteFile).
		if n := e.Name(); strings.HasSuffix(n, ext) && !strings.HasPrefix(n, ".") {
			files = append(files, filepath.Join(q.Paths.Queue(), n))
		}
	}

	return files, err
}

// Load is the event queued in file.
func Load(file string) (event.Event, error) {
	var e event.Event

	b, err := os.ReadFile(file)
	if err != nil {
		return e, err
	}

	return e, json.Unmarshal(b, &e)
}

// Repeats reports whether e tells of a wait its session has just told of: agents
// can raise both a question and a permission for one. If not, e is what the next
// one is compared with.
func (q Queue) Repeats(e event.Event) bool {
	if !e.Kind.Waiting() || e.Session == "" {
		return false
	}

	// The session's id comes from outside, so it doesn't name the file itself.
	sum := sha256.Sum256([]byte(e.Agent + "/" + e.Session))
	mark := filepath.Join(q.Paths.Waiting(), hex.EncodeToString(sum[:8]))

	if fi, err := os.Stat(mark); err == nil && time.Since(fi.ModTime()) < repeatWindow {
		return true
	}

	// Without the mark the worst is a second message.
	_ = fsx.WriteFile(mark, nil, 0o600)

	return false
}

// ForgetWaits removes the marks no event can repeat anymore.
func (q Queue) ForgetWaits() {
	entries, _ := os.ReadDir(q.Paths.Waiting())
	for _, e := range entries {
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > repeatWindow {
			_ = os.Remove(filepath.Join(q.Paths.Waiting(), e.Name()))
		}
	}
}
