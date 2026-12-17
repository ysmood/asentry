// Package journal records what asentry was told and what became of it, as hooks
// and the server run where nobody sees their output.
package journal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
)

// maxSize is how big the log grows before it is set aside for a new one, in
// place of the one set aside before.
const maxSize = 1 << 20

// poll is how often Follow looks for new lines.
const poll = 200 * time.Millisecond

// Journal is the log of one home.
type Journal struct {
	Paths config.Paths
}

// Entry is a line of the log.
type Entry struct {
	Time time.Time
	// Agent is the agent whose event it is about, empty when it is about something
	// that went wrong.
	Agent string
	// Text is the line without those.
	Text string
}

// Event records what became of e, without what the agent wrote.
func (j Journal) Event(e event.Event, outcome string) {
	j.Print(fmt.Sprintf("%s %s in %s: %s", e.Agent, e.Kind, e.Dir, outcome))
}

// Print records a line. Failing to is ignored: there is nowhere left to say so.
func (j Journal) Print(line string) {
	path := j.Paths.LogFile()

	if fi, err := os.Stat(path); err == nil && fi.Size() > maxSize {
		_ = os.Rename(path, path+".1")
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}

	defer func() { _ = f.Close() }()

	// An error may have several lines.
	line = strings.ReplaceAll(line, "\n", " ")

	_, _ = fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), line)
}

// lineOfEvent is what Event records, after the time.
var lineOfEvent = regexp.MustCompile(`^([a-z]+) ([a-z]+ in .*)$`)

// Lines is the log's lines, the oldest first, without those set aside.
func (j Journal) Lines() ([]string, error) {
	b, err := os.ReadFile(j.Paths.LogFile())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	text := strings.TrimSuffix(string(b), "\n")
	if err != nil || text == "" {
		return nil, err
	}

	return strings.Split(text, "\n"), nil
}

// Entries is the log's lines taken apart.
func (j Journal) Entries() ([]Entry, error) {
	lines, err := j.Lines()
	if err != nil {
		return nil, err
	}

	entries := make([]Entry, 0, len(lines))

	for _, l := range lines {
		at, text, _ := strings.Cut(l, " ")

		t, err := time.Parse(time.RFC3339, at)
		if err != nil {
			continue
		}

		e := Entry{Time: t, Text: text}
		if m := lineOfEvent.FindStringSubmatch(text); m != nil {
			e.Agent, e.Text = m[1], m[2]
		}

		entries = append(entries, e)
	}

	return entries, nil
}

// Follow writes what is added to the log to w, until ctx is done.
func (j Journal) Follow(ctx context.Context, w io.Writer) error {
	path := j.Paths.LogFile()
	at := size(path)

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(poll):
		}

		now := size(path)
		if now < at {
			at = 0 // the old log was set aside for a new one
		}

		if now == at {
			continue
		}

		n, err := copyFrom(w, path, at)
		at += n

		if err != nil {
			return err
		}
	}
}

func size(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}

	return fi.Size()
}

func copyFrom(w io.Writer, path string, at int64) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}

	defer func() { _ = f.Close() }()

	if _, err := f.Seek(at, io.SeekStart); err != nil {
		return 0, err
	}

	return io.Copy(w, f)
}
