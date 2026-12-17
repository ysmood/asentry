package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/ysmood/asentry/pkg/event"
)

// Codex is OpenAI's Codex. Its hooks are in a file of their own beside its
// config. It runs a hook only once the user approved it, and records each
// approval in the config, so asentry installs no more hooks than the selected
// events take.
type Codex struct {
	Env Env
}

// Name implements Agent.
func (c *Codex) Name() string { return "codex" }

// Present implements Agent.
func (c *Codex) Present() bool {
	fi, err := os.Stat(c.home())

	return err == nil && fi.IsDir()
}

// Notes implements Agent.
func (c *Codex) Notes() Notes {
	return Notes{
		Installed: "Codex runs a new or changed hook only once you approve it: " +
			"start codex, type /hooks, and trust the ones that run asentry.",
		Removed: "Codex keeps its approvals of the removed hooks in " + filepath.Join(c.home(), "config.toml") +
			", in sections starting with [hooks.state. They do nothing, and you can delete them.",
	}
}

// want is the hooks the selected events take, by the names of Codex's events.
func (c *Codex) want() (map[string]json.RawMessage, error) {
	want := map[string]json.RawMessage{}

	for _, k := range event.Kinds() {
		if !c.Env.Selects(c.Name(), k) {
			continue
		}

		name, group, err := c.hook(k)
		if err != nil {
			return nil, err
		}

		if name != "" {
			want[name] = group
		}
	}

	return want, nil
}

// Install implements Agent.
func (c *Codex) Install() ([]string, error) {
	want, err := c.want()
	if err != nil {
		return nil, err
	}

	f := c.file()
	if _, err := f.set(want); err != nil || len(want) == 0 {
		return nil, err
	}

	return []string{f.path}, nil
}

// Remove implements Agent.
func (c *Codex) Remove() ([]string, error) {
	f := c.file()

	changed, err := f.set(nil)
	if err != nil || !changed {
		return nil, err
	}

	return []string{f.path}, nil
}

// Places implements Agent.
func (c *Codex) Places() ([]Place, error) {
	want, err := c.want()
	if err != nil {
		return nil, err
	}

	f := c.file()

	upToDate, places, err := f.has(want)
	if err != nil {
		return nil, err
	}

	p := Place{Path: f.path, State: SetUp}

	switch {
	case len(places) == 0 && len(want) > 0:
		p.State = Missing
	case !upToDate:
		p.State = Outdated
	case !c.approved(places):
		p.State = Unapproved
	}

	return []Place{p}, nil
}

// approved reports whether the user approved the hooks at places, as far as that
// shows: Codex records a hook's hash too, which changes with the hook.
func (c *Codex) approved(places map[string]int) bool {
	b, err := os.ReadFile(filepath.Join(c.home(), "config.toml"))
	if err != nil {
		return len(places) == 0
	}

	for name, i := range places {
		// A hook is known by its file, event and place, as in
		// [hooks.state."/home/u/.codex/hooks.json:pre_tool_use:0:0"].
		if !bytes.Contains(b, fmt.Appendf(nil, "hooks.json:%s:%d:0", snake(name), i)) {
			return false
		}
	}

	return true
}

// snake is a name like PreToolUse as pre_tool_use.
func snake(name string) string {
	var b strings.Builder

	for i, r := range name {
		if unicode.IsUpper(r) && i > 0 {
			b.WriteByte('_')
		}

		b.WriteRune(unicode.ToLower(r))
	}

	return b.String()
}

// home is the directory Codex keeps its files in.
func (c *Codex) home() string {
	if c.Env.CodexHome != "" {
		return c.Env.CodexHome
	}

	return filepath.Join(c.Env.UserHome, ".codex")
}

func (c *Codex) file() hooksFile {
	return hooksFile{
		path:   filepath.Join(c.home(), "hooks.json"),
		ours:   c.ours,
		backup: filepath.Join(c.Env.Paths.Backups(), "codex-hooks.json"),
	}
}

// codexGroup is the hooks to run when an event is about something that matches.
type codexGroup struct {
	Matcher string      `json:"matcher,omitempty"`
	Hooks   []shellHook `json:"hooks"`
}

// hook is what tells of an event of kind k: the name of one of Codex's events,
// empty when none does, and what to run on it.
func (c *Codex) hook(k event.Kind) (string, json.RawMessage, error) {
	var name, matcher string

	timeout := hookTimeout

	switch k {
	case event.Done:
		name = onStop
	case event.Failed:
		name = onPostModelRequest
	case event.Permission:
		name = "PermissionRequest"
	case event.Question:
		name, matcher = onPreToolUse, "^request_user_input$"
	case event.Start:
		name = onSessionStart
	case event.End:
		// Codex allows no more there, and warns in every session when asked for it.
		name, timeout = onSessionEnd, 3
	case event.Idle:
		return "", nil, nil
	}

	b, err := encode(codexGroup{Matcher: matcher, Hooks: []shellHook{c.Env.shellHook(c.Name(), timeout)}}, "")

	return name, b, err
}

// ours reports whether group runs asentry, wherever that was installed, and
// nothing else.
func (c *Codex) ours(group json.RawMessage) bool {
	var g codexGroup
	if json.Unmarshal(group, &g) != nil || len(g.Hooks) != 1 {
		return false
	}

	cmd := g.Hooks[0].Command

	return strings.Contains(cmd, "asentry") && strings.Contains(cmd, " hook ") && strings.HasSuffix(cmd, " "+c.Name())
}

// codexPayload is what Codex passes its hooks, as far as asentry uses it.
type codexPayload struct {
	HookEventName        string          `json:"hook_event_name"`
	SessionID            string          `json:"session_id"`
	TurnID               string          `json:"turn_id"`
	TranscriptPath       string          `json:"transcript_path"`
	Cwd                  string          `json:"cwd"`
	AgentID              string          `json:"agent_id"`
	LastAssistantMessage string          `json:"last_assistant_message"`
	Status               string          `json:"status"`
	Error                string          `json:"error"`
	ToolName             string          `json:"tool_name"`
	ToolInput            json.RawMessage `json:"tool_input"`
	Source               string          `json:"source"`
	Model                string          `json:"model"`
}

// Parse implements Agent.
func (c *Codex) Parse(payload []byte) (event.Event, bool, error) {
	var p codexPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return event.Event{}, false, err
	}

	e := event.Event{
		Agent: c.Name(), Session: p.SessionID, Dir: p.Cwd,
		Stats: &event.Stats{Model: p.Model}, Transcript: p.TranscriptPath,
	}

	switch p.HookEventName {
	case onStop:
		e.Kind, e.Text = event.Done, p.LastAssistantMessage
	case onPostModelRequest:
		// Whether the turn failed with it is for Ended to say. A subagent's failure
		// is its parent's to deal with.
		if p.Status == "failed" && p.AgentID == "" {
			e.Kind, e.Detail = event.Failed, p.Error
		}
	case "PermissionRequest":
		e.Kind, e.Text = event.Permission, codexPermission(p.ToolName, p.ToolInput)
	case onPreToolUse:
		if p.ToolName == "request_user_input" {
			e.Kind, e.Text = event.Question, questions(p.ToolInput)
		}
	case onSessionStart:
		// It also fires when a session goes on after its context was compacted.
		if p.Source != "compact" {
			e.Kind = event.Start
		}
	case onSessionEnd:
		e.Kind = event.End
	}

	return e, e.Kind != "", nil
}

// codexPermission is what a tool waits for the user to allow, and why.
func codexPermission(tool string, input json.RawMessage) string {
	var in struct {
		Command     string `json:"command"`
		Description string `json:"description"`
	}

	// A tool with other input is at least named.
	_ = json.Unmarshal(input, &in)

	text := "Codex wants to use " + tool
	if in.Description != "" {
		text = "**" + in.Description + "**"
	}

	if in.Command != "" {
		text += "\n```\n" + in.Command + "\n```"
	}

	return text
}

// Attempt implements Retrier.
func (c *Codex) Attempt(payload []byte) (Attempt, bool) {
	var p codexPayload
	if json.Unmarshal(payload, &p) != nil || p.HookEventName != onPostModelRequest || p.AgentID != "" {
		return Attempt{}, false
	}

	return Attempt{Turn: p.TurnID, Transcript: p.TranscriptPath, Failed: p.Status == "failed"}, true
}

// codexLine is a line of Codex's transcript, as far as it tells how a turn
// ended.
type codexLine struct {
	Type    string `json:"type"`
	Payload struct {
		Type   string `json:"type"`
		TurnID string `json:"turn_id"`
		Error  *struct {
			Message string          `json:"message"`
			Info    json.RawMessage `json:"codex_error_info"`
		} `json:"error"`
	} `json:"payload"`
}

// Ended implements Retrier.
func (c *Codex) Ended(a Attempt, e *event.Event) (ended, failed bool, err error) {
	if a.Transcript == "" {
		// Codex keeps no record of the session, so the attempt is all there is to go by.
		return true, true, nil
	}

	lines, err := tail(a.Transcript)
	if err != nil {
		return false, false, err
	}

	for _, b := range lines {
		// Most lines are about something else, and can be long.
		if !bytes.Contains(b, []byte(a.Turn)) {
			continue
		}

		var l codexLine
		if json.Unmarshal(b, &l) != nil || l.Type != codexEvent || l.Payload.TurnID != a.Turn {
			continue
		}

		switch l.Payload.Type {
		case "turn_aborted":
			return true, false, nil
		case "task_complete":
			if l.Payload.Error == nil {
				return true, false, nil
			}

			e.Error = strings.Trim(string(l.Payload.Error.Info), `"`)
			e.Detail = l.Payload.Error.Message

			return true, true, nil
		}
	}

	return false, false, nil
}

// tailSize is how much of a transcript's end is read: far more than is written
// in the moment between an event and asentry looking.
const tailSize = 1 << 20

// tail is the last lines of the file at path, a transcript an agent may be
// writing to.
func tail(path string) ([][]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	defer func() { _ = f.Close() }()

	size, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, err
	}

	from := max(0, size-tailSize)

	b := make([]byte, size-from)
	if _, err := f.ReadAt(b, from); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}

	lines := bytes.Split(b, []byte("\n"))
	if from > 0 {
		lines = lines[1:] // the rest of a line that started before
	}

	return lines, nil
}
