package agent

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/ysmood/asentry/pkg/event"
)

// claudeLine is a line of Claude Code's transcript, as far as it tells what a
// turn took.
type claudeLine struct {
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	// PromptID is the prompt a line of the user's belongs to: the prompt itself, and
	// each result of a tool. The names are Claude Code's.
	PromptID string `json:"promptId"` //nolint:tagliatelle // see above
	Effort   string `json:"effort"`
	Message  struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage struct {
			InputTokens              int `json:"input_tokens"`
			CacheReadInputTokens     int `json:"cache_read_input_tokens"`
			CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
			OutputTokens             int `json:"output_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

func (l *claudeLine) usage() event.Usage {
	u := l.Message.Usage

	return event.Usage{
		Calls: 1, Input: u.InputTokens, CacheRead: u.CacheReadInputTokens,
		CacheWrite: u.CacheCreationInputTokens, Output: u.OutputTokens,
	}
}

// eachClaudeLine calls f with the lines of a transcript that were written until
// the time given, and are the user's or the model's.
func eachClaudeLine(path string, until time.Time, f func(*claudeLine)) error {
	return eachLine(path, func(b []byte) {
		// Most of a transcript is something else, or what tools gave.
		if !bytes.Contains(b, []byte(`"type":"user"`)) && !bytes.Contains(b, []byte(`"type":"assistant"`)) {
			return
		}

		var l claudeLine
		if json.Unmarshal(b, &l) == nil && !l.Timestamp.IsZero() && !l.Timestamp.After(until) {
			f(&l)
		}
	})
}

// Measure implements Meter.
func (c *Claude) Measure(e *event.Event) error {
	var (
		turns  turnLog
		prompt string
		calls  callLog
	)

	err := eachClaudeLine(e.Transcript, e.Time, func(l *claudeLine) {
		if l.Type == "user" {
			if l.PromptID != prompt {
				prompt = l.PromptID

				turns.begin(l.Timestamp)
			}

			turns.seen(l.Timestamp)

			return
		}

		// Claude Code makes up a message to show an error in.
		if l.Type != "assistant" || l.Message.Model == "<synthetic>" {
			return
		}

		turns.seen(l.Timestamp)
		turns.add(calls.step(l.Message.ID, l.usage()))

		e.Stats.Context = l.usage().In() + l.usage().Output

		if l.Message.Model != "" {
			e.Stats.Model = l.Message.Model
		}

		if l.Effort != "" {
			e.Stats.Effort = l.Effort
		}
	})
	if err != nil {
		return err
	}

	turns.finish(e)

	if turns.turns == 0 {
		return nil
	}

	return c.measureSubagents(e, turns.started)
}

// measureSubagents adds what the subagents of e's session took, which Claude Code
// records in files of their own. The last turn began at started.
func (c *Claude) measureSubagents(e *event.Event, started time.Time) error {
	dir := filepath.Join(strings.TrimSuffix(e.Transcript, filepath.Ext(e.Transcript)), "subagents")

	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".jsonl" {
			return nil //nolint:nilerr // most sessions have none
		}

		var calls callLog

		return eachClaudeLine(path, e.Time, func(l *claudeLine) {
			if l.Type != "assistant" {
				return
			}

			u := calls.step(l.Message.ID, l.usage())
			e.Stats.Session = e.Stats.Session.Plus(u)

			if !l.Timestamp.Before(started) {
				e.Stats.Turn = e.Stats.Turn.Plus(u)
			}
		})
	})
}

// callLog makes one of the several lines Claude Code writes for a call of the
// model, each with what the call took until then.
type callLog struct {
	id   string
	last event.Usage
}

// step is what the line of the call with that id adds to the ones before it.
func (c *callLog) step(id string, u event.Usage) event.Usage {
	before := c.last
	if id == "" || id != c.id {
		before = event.Usage{}
	}

	c.id, c.last = id, u

	return event.Usage{
		Calls: u.Calls - before.Calls, Input: u.Input - before.Input, CacheRead: u.CacheRead - before.CacheRead,
		CacheWrite: u.CacheWrite - before.CacheWrite, Output: u.Output - before.Output,
	}
}

// turnLog sums up the turns of a session as its transcript is read.
type turnLog struct {
	turns int
	// done is what the turns before the last one took, and turn what the last did.
	done, turn event.Usage
	// started is when the last turn began, and at when something last happened.
	started, at time.Time
}

// begin begins a turn.
func (t *turnLog) begin(at time.Time) {
	if t.turns > 0 {
		t.turn.Time = t.at.Sub(t.started)
	}

	// What came before the first prompt, if anything, is of no turn but of the
	// session.
	t.done = t.done.Plus(t.turn)

	t.turns++
	t.turn, t.started, t.at = event.Usage{}, at, at
}

// seen notes that the turn was still going on.
func (t *turnLog) seen(at time.Time) {
	if at.After(t.at) {
		t.at = at
	}
}

// add adds what something in the turn took.
func (t *turnLog) add(u event.Usage) { t.turn = t.turn.Plus(u) }

// finish puts the sums in e's stats, with the last turn going on until e.
func (t *turnLog) finish(e *event.Event) {
	if t.turns == 0 {
		return
	}

	// A session ends, and an agent reminds, long after the last turn did.
	if e.Kind != event.End && e.Kind != event.Idle {
		t.at = e.Time
	}

	t.turn.Time = t.at.Sub(t.started)

	e.Stats.Turns = t.turns
	e.Stats.Turn = t.turn
	e.Stats.Session = t.done.Plus(t.turn)
}
