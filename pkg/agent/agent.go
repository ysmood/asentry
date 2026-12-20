// Package agent knows the AI coding agents asentry reports on: how each is told
// to call asentry, and what its calls mean.
package agent

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/fsx"
)

// Agent is one of the AI coding agents.
type Agent interface {
	// Name is what the user and the config call it.
	Name() string
	// Present reports whether the user has it.
	Present() bool
	// Parse turns what the agent passed its hook into an event. ok is false for
	// something that isn't reported.
	Parse(payload []byte) (e event.Event, ok bool, err error)
	// Install has the agent call asentry, and returns the files it made for that
	// where the agent looks. Installing again brings them up to date.
	Install() ([]string, error)
	// Remove takes out what Install put in, and returns what it took out.
	Remove() ([]string, error)
	// Notes is what the user has to know about that.
	Notes() Notes
	// Places is where Install puts something, and what is there now.
	Places() ([]Place, error)
}

// Place is where an agent looks for what has it call asentry.
type Place struct {
	Path  string `json:"path"`
	State State  `json:"state"`
}

// State is what is at a Place.
type State string

const (
	// SetUp is what Install would put there now.
	SetUp State = "set up"
	// Outdated is something Install put there once, but would put otherwise now:
	// asentry was moved, say, or other events selected.
	Outdated State = "outdated"
	// Unapproved is hooks the agent doesn't run, as the user hasn't approved them.
	Unapproved State = "not approved"
	// Missing is nothing of asentry's.
	Missing State = "not set up"
)

// Notes is what is left for the user to do or know, empty when nothing is.
type Notes struct {
	Installed, Removed string
}

// Attempt is one try of an agent at getting an answer from its model.
type Attempt struct {
	// Turn is the agent's id of the turn it was for.
	Turn string `json:"turn"`
	// Transcript is the file the agent records the session in.
	Transcript string `json:"transcript"`
	// Failed is whether the try failed. The agent may go on to try again.
	Failed bool `json:"failed"`
}

// Retrier is an agent that tells its hooks of each attempt that fails, but not
// when it gives up.
type Retrier interface {
	Agent

	// Attempt is the attempt a payload is about, ok when it is about one.
	Attempt(payload []byte) (a Attempt, ok bool)
	// Ended reports whether the turn of a is over. If it failed, it fills in why
	// in e.
	Ended(a Attempt, e *event.Event) (ended, failed bool, err error)
}

// The names of the agents' hooks, where more than one has a hook of that name.
const (
	onStop             = "Stop"
	onPreToolUse       = "PreToolUse"
	onPostModelRequest = "PostModelRequest"
	onSessionStart     = "SessionStart"
	onSessionEnd       = "SessionEnd"
)

// hookTimeout is how many seconds an agent gives asentry to queue an event.
const hookTimeout = 10

// commandHook is the type of a hook that runs a command.
const commandHook = "command"

// pluginName is the name of the plugins asentry is for the agents that take
// its hooks as one.
const pluginName = "asentry"

// writeFiles writes files, by their paths in dir, as JSON.
func writeFiles(dir string, files map[string]any) error {
	for name, content := range files {
		b, err := encode(content, "  ")
		if err != nil {
			return err
		}

		if err := fsx.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			return err
		}
	}

	return nil
}

// filesState is SetUp if files are in dir as writeFiles writes them, else
// Outdated.
func filesState(dir string, files map[string]any) (State, error) {
	for name, content := range files {
		want, err := encode(content, "  ")
		if err != nil {
			return "", err
		}

		// One that can't be read isn't as it should be either.
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || !same(b, want) {
			return Outdated, nil //nolint:nilerr // see above
		}
	}

	return SetUp, nil
}

// Meter is an agent whose transcripts tell how a session went.
type Meter interface {
	Agent

	// Measure completes the stats of e from its transcript, up to when e was, and
	// finds the name of its session there.
	Measure(e *event.Event) error
}

// Titler is an agent that can be asked what it calls a session.
type Titler interface {
	Agent

	// Title is what e's session is called, empty when it has no name.
	Title(ctx context.Context, e event.Event) (string, error)
}

// Renamer is an agent that tells when a session gets another name, which can be
// after the event an email is about.
type Renamer interface {
	Agent

	// Renamed reports whether that is what payload tells. If so, Parse has the
	// session and its name.
	Renamed(payload []byte) bool
}

// Runner is an agent whose program is run to ask it something later.
type Runner interface {
	Agent

	// Program is where the agent's program is, empty when it can't be found. Only a
	// hook can tell, as the server needn't have the user's PATH.
	Program() string
}

// openingTag is a tag at the start of a text.
var openingTag = regexp.MustCompile(`^<([A-Za-z][\w-]*)[^>]*>`)

// promptName is the name of a session that has none but its first prompt: the
// first line the user wrote. Agents and editors put texts of their own before
// that, in tags, such as which file is open.
func promptName(prompt string) string {
	prompt = strings.TrimSpace(prompt)

	for {
		tag := openingTag.FindStringSubmatch(prompt)
		if tag == nil {
			break
		}

		_, rest, closed := strings.Cut(prompt, "</"+tag[1]+">")
		if !closed {
			break // the user wrote it
		}

		prompt = strings.TrimSpace(rest)
	}

	name, _, _ := strings.Cut(prompt, "\n")

	// A line can be a whole file the user pasted.
	if r := []rune(name); len(r) > maxPromptName {
		name = string(r[:maxPromptName])
	}

	return strings.TrimSpace(name)
}

// maxPromptName is more than is ever shown of a name.
const maxPromptName = 200

// eachLine calls f with each line of the file at path. A line is only good until
// f returns.
func eachLine(path string, f func(line []byte)) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}

	defer func() { _ = file.Close() }()

	// A line can hold a whole file an agent read, so there is no limit to it.
	r := bufio.NewReaderSize(file, 1<<20)

	for {
		b, err := r.ReadBytes('\n')
		if len(b) > 0 {
			f(b)
		}

		if errors.Is(err, io.EOF) {
			return nil
		}

		if err != nil {
			return err
		}
	}
}

// Env is what the agents need to know about this machine.
type Env struct {
	Paths config.Paths
	// UserHome is the user's home directory.
	UserHome string
	// Exe is the asentry binary the agents are to call.
	Exe string
	// ClaudeDir is where $CLAUDE_CONFIG_DIR says Claude Code's config is.
	ClaudeDir string
	// ClaudeWeb is what $CLAUDE_CODE_BRIDGE_SESSION_ID or, in the cloud,
	// $CLAUDE_CODE_REMOTE_SESSION_ID says the session is called at claude.ai. A
	// hook has it from Claude Code.
	ClaudeWeb string
	// ClaudeDirs are more such directories, that the user named.
	ClaudeDirs []string
	// CodexHome is where $CODEX_HOME says Codex's files are.
	CodexHome string
	// OpenCodeDir is OpenCode's config directory.
	OpenCodeDir string
	// OpenCodeState is where OpenCode notes what it is doing.
	OpenCodeState string
	// Selects reports whether the user wants to hear of an agent's events of a
	// kind.
	Selects func(agent string, k event.Kind) bool
}

// hookArgs is the arguments asentry is to be run with by a hook of the agent of
// that name.
func (e Env) hookArgs(name string) []string {
	if e.Paths.IsDefault {
		return []string{"hook", name}
	}

	// The agent needn't have the environment setup was run with.
	return []string{"hook", "--home", e.Paths.Home, name}
}

// All lists the agents asentry knows.
func All(env Env) []Agent {
	return []Agent{&Claude{Env: env}, &Codex{Env: env}, &Agy{Env: env}, &OpenCode{Env: env}}
}

// Reply is what a hook of the agent of that name prints to leave the agent to
// what it was doing. Most take no output for that, and any for instructions.
func Reply(name string) string {
	if name == (&Agy{}).Name() {
		return "{}\n"
	}

	return ""
}

// Find is the agent of that name.
func Find(env Env, name string) (Agent, bool) {
	for _, a := range All(env) {
		if a.Name() == name {
			return a, true
		}
	}

	return nil, false
}
