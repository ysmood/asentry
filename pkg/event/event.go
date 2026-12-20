// Package event is what asentry knows about something an agent did, whichever
// agent it was: every agent's own payload is turned into an Event.
package event

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"time"
)

// Kind is what happened. It is also the name a user selects the event by in the
// config.
type Kind string

const (
	// Done is a turn that finished: the agent waits for the next prompt.
	Done Kind = "done"
	// Failed is a turn that ended on an error.
	Failed Kind = "failed"
	// Permission is an agent waiting for the user to allow something.
	Permission Kind = "permission"
	// Question is an agent waiting for the user's answer, or for a plan to be
	// approved.
	Question Kind = "question"
	// Idle is an agent reminding that it has been waiting for a prompt.
	Idle Kind = "idle"
	// Start is a session that began or was resumed.
	Start Kind = "start"
	// End is a session that was closed.
	End Kind = "end"
)

// Kinds lists every kind.
func Kinds() []Kind {
	return []Kind{Done, Failed, Permission, Question, Idle, Start, End}
}

// Defaults lists the kinds reported unless the config says otherwise: the ones
// that mean it's the user's turn.
func Defaults() []Kind {
	return []Kind{Done, Failed, Permission, Question, Idle}
}

// Valid reports whether k is a kind asentry knows.
func (k Kind) Valid() bool { return slices.Contains(Kinds(), k) }

// Waiting reports whether k means the agent is blocked until the user acts.
func (k Kind) Waiting() bool { return k == Permission || k == Question }

// Event is one thing an agent did.
type Event struct {
	// Agent is the agent's name, like "claude".
	Agent string `json:"agent"`
	Kind  Kind   `json:"kind"`
	// Time is when asentry was told.
	Time time.Time `json:"time"`
	// Session is the agent's own id for the session.
	Session string `json:"session,omitempty"`
	// SessionName is what the agent or the user calls the session, or else how its
	// first prompt begins. Empty when that isn't known.
	SessionName string `json:"session_name,omitempty"`
	// Dir is the directory the agent works in.
	Dir string `json:"dir,omitempty"`
	// Link is the address of a page where the session can be opened, empty when
	// it has none.
	Link string `json:"link,omitempty"`
	// Account names which of the agent's accounts it was, empty when there is
	// only one.
	Account string `json:"account,omitempty"`
	// Host is the machine's name.
	Host string `json:"host,omitempty"`
	// Text is what the agent said or asks, in Markdown.
	Text string `json:"text,omitempty"`
	// Error is the kind of error a turn failed on, like "rate_limit".
	Error string `json:"error,omitempty"`
	// Detail is the raw error message, when there is one.
	Detail string `json:"detail,omitempty"`
	// Subagent is the id of the subagent the event is about, empty for the
	// session itself.
	Subagent string `json:"subagent,omitempty"`
	// Stats is how the session went so far. With a Transcript given, which is the
	// file the agent records the session in, the rest of it is still to be read
	// from there (see agent.Meter).
	Stats      *Stats `json:"stats,omitempty"`
	Transcript string `json:"transcript,omitempty"`
	// Program is where the agent's program is, for an agent that is run to ask it
	// for the session's name later (see agent.Runner).
	Program string `json:"program,omitempty"`
	// Redacted is whether Redact was called, for what is read from the Transcript
	// later.
	Redacted bool `json:"redacted,omitempty"`
	// Prepared is whether the server completed the event, which it does once: an
	// email that is tried again has to be the same.
	Prepared bool `json:"prepared,omitempty"`
}

// SessionKey stands for e's session, whichever agent's, in the name of a file: its
// id comes from outside.
func (e *Event) SessionKey() string {
	sum := sha256.Sum256([]byte(e.Agent + "/" + e.Session))

	return hex.EncodeToString(sum[:8])
}

// Redact drops everything the agent wrote, which leaves what happened and where.
// A session's name is made from what was written in it.
func (e *Event) Redact() {
	e.Text = ""
	e.Detail = ""
	e.SessionName = ""
	e.Redacted = true
}
