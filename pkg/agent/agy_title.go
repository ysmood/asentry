package agent

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ysmood/asentry/pkg/event"
)

const (
	// agyTitleWait is how long after an event agy may take to name its session,
	// which it asks a model to do when the first prompt is sent.
	agyTitleWait = 3 * time.Second
	// agyTitlePoll is how often to look for the name while waiting.
	agyTitlePoll = 100 * time.Millisecond
	// agyTitleSize is more than what agy keeps about a session can be.
	agyTitleSize = 64 << 10
)

// Title implements Titler. agy keeps the name it or the user gave a session in a
// file of the session's own, which is there soon after the first prompt. It
// names no session that is run with --print, so there may never be one.
func (a *Agy) Title(ctx context.Context, e event.Event) (string, error) {
	file := agyTitleFile(e.Transcript, e.Session)
	if file == "" {
		return "", nil
	}

	late := time.NewTimer(time.Until(e.Time.Add(agyTitleWait)))
	defer late.Stop()

	for {
		title, err := agyReadTitle(file)
		if title != "" || err != nil {
			return title, err
		}

		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-late.C:
			return "", nil
		case <-time.After(agyTitlePoll):
		}
	}
}

// agyTitleFile is where agy keeps the name of the session with that transcript,
// empty when that can't be told. The transcript is in the session's directory
// in brain, which is beside annotations.
func agyTitleFile(transcript, session string) string {
	// An id comes from outside, and must not lead anywhere.
	if session == "" || strings.ContainsAny(session, `/\`) {
		return ""
	}

	for dir := filepath.Dir(transcript); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if filepath.Base(dir) == "brain" {
			return filepath.Join(filepath.Dir(dir), "annotations", session+".pbtxt")
		}
	}

	return ""
}

// agyReadTitle is the name in file, empty when there is no file or no name yet.
func agyReadTitle(file string) (string, error) {
	f, err := os.Open(file) //nolint:gosec // it is agy's
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}

	if err != nil {
		return "", err
	}

	defer func() { _ = f.Close() }()

	b, err := io.ReadAll(io.LimitReader(f, agyTitleSize))

	return agyTitle(string(b)), err
}

// agyToken is a part of a message in the text format of Protocol Buffers: a
// string, a bracket, a name, a comment, or the colon after a name.
var agyToken = regexp.MustCompile(`"(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*'|[{}<>:]|[A-Za-z_][\w.]*|#[^\n]*`)

// agyTitle is the title in what agy keeps about a session, which is like
// title:"Fix the login" pinned:true. Its format isn't documented.
func agyTitle(annotations string) string {
	tokens := agyToken.FindAllString(annotations, -1)
	depth := 0

	for i, t := range tokens {
		switch t {
		case "{", "<":
			depth++
		case "}", ">":
			depth--
		case "title":
			if depth != 0 || i+2 >= len(tokens) || tokens[i+1] != ":" {
				continue
			}

			if title, err := strconv.Unquote(tokens[i+2]); err == nil {
				return title
			}
		}
	}

	return ""
}
