package agent

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ysmood/asentry/pkg/event"
)

// Agy is Google's Antigravity CLI. It loads every plugin in its plugins
// directory by itself, so asentry's hooks are such a plugin. It has no hook for
// when it waits for a permission.
type Agy struct {
	Env Env
}

// agyData is the directory of the CLI's own data, beside those of Antigravity's
// app and IDE, which share its plugins.
const agyData = "antigravity-cli"

// Name implements Agent.
func (a *Agy) Name() string { return "agy" }

// Present implements Agent.
func (a *Agy) Present() bool {
	fi, err := os.Stat(filepath.Join(a.Env.UserHome, ".gemini", agyData))

	return err == nil && fi.IsDir()
}

// Notes implements Agent.
func (a *Agy) Notes() Notes { return Notes{} }

// dir is where the plugin goes.
func (a *Agy) dir() string {
	return filepath.Join(a.Env.UserHome, ".gemini", "config", "plugins", pluginName)
}

// Install implements Agent.
func (a *Agy) Install() ([]string, error) {
	dir := a.dir()

	if _, err := os.Lstat(dir); err == nil && !a.ours() {
		return nil, fmt.Errorf("%s is there already and isn't asentry's: move it away first", dir)
	}

	if err := writeFiles(dir, a.plugin()); err != nil {
		return nil, err
	}

	return []string{dir}, nil
}

// Places implements Agent.
func (a *Agy) Places() ([]Place, error) {
	if !a.ours() {
		return []Place{{Path: a.dir(), State: Missing}}, nil
	}

	state, err := filesState(a.dir(), a.plugin())

	return []Place{{Path: a.dir(), State: state}}, err
}

// Remove implements Agent.
func (a *Agy) Remove() ([]string, error) {
	if !a.ours() {
		return nil, nil
	}

	return []string{a.dir()}, os.RemoveAll(a.dir())
}

// ours reports whether the plugin there is asentry's.
func (a *Agy) ours() bool {
	var m manifest

	b, err := os.ReadFile(filepath.Join(a.dir(), "plugin.json"))

	return err == nil && json.Unmarshal(b, &m) == nil && m.Name == pluginName
}

// agyMatcher is the hooks to run before a tool that matches is used.
type agyMatcher struct {
	Matcher string      `json:"matcher"`
	Hooks   []shellHook `json:"hooks"`
}

// plugin is the files of the plugin. It has hooks for every event asentry can
// report, whichever the user selected, so selecting others changes nothing here.
func (a *Agy) plugin() map[string]any {
	run := []shellHook{a.Env.shellHook(a.Name(), hookTimeout)}

	return map[string]any{
		"plugin.json": manifest{Name: pluginName, Description: "Reports what Antigravity CLI does by email."},
		"hooks.json": map[string]any{pluginName: map[string]any{
			onSessionStart: run,
			onStop:         run,
			onPreToolUse:   []agyMatcher{{Matcher: "ask_question", Hooks: run}},
		}},
	}
}

// agyPayload is what agy passes its hooks, as far as asentry uses it.
//
//nolint:tagliatelle // its names are agy's
type agyPayload struct {
	HookEventName      string   `json:"hookEventName"`
	ConversationID     string   `json:"conversationId"`
	RootConversationID string   `json:"rootConversationId"`
	TranscriptPath     string   `json:"transcriptPath"`
	Cwd                string   `json:"cwd"`
	TerminationReason  string   `json:"terminationReason"`
	Error              string   `json:"error"`
	ModelName          string   `json:"modelName"`
	LastUserInput      string   `json:"lastUserInput"`
	ToolCall           struct { // of PreToolUse
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	} `json:"toolCall"`
}

// Parse implements Agent.
func (a *Agy) Parse(payload []byte) (event.Event, bool, error) {
	var p agyPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return event.Event{}, false, err
	}

	e := event.Event{
		Agent: a.Name(), Session: p.ConversationID, Dir: p.Cwd,
		Stats: agyModel(p.ModelName), Transcript: p.TranscriptPath,
		// A subagent's conversation is a part of the one that started it.
		Link: agyPage(p.TranscriptPath, cmp.Or(p.RootConversationID, p.ConversationID)),
	}

	// The app and the IDE are other programs, which show the user what they do.
	if p.TranscriptPath != "" && !slices.Contains(strings.Split(filepath.ToSlash(p.TranscriptPath), "/"), agyData) {
		return e, false, nil
	}

	subagent := p.RootConversationID != "" && p.RootConversationID != p.ConversationID

	switch p.HookEventName {
	case onStop:
		if !subagent {
			e.Kind, e.Error = agyStop(p.TerminationReason)
		}

		if e.Kind != "" {
			e.Text, e.Detail = agyLastMessage(p.TranscriptPath), p.Error
		}
	case onPreToolUse:
		if p.ToolCall.Name == "ask_question" {
			e.Kind, e.Text = event.Question, questions(p.ToolCall.Args)
		}
	case onSessionStart:
		if !subagent {
			// It starts with the first prompt, before the transcript has that.
			e.Kind, e.SessionName = event.Start, promptName(agyPrompt(p.LastUserInput))
		}
	}

	return e, e.Kind != "", nil
}

// agyStop is what it means that a turn ended for reason, and the error if it
// failed.
func agyStop(reason string) (kind event.Kind, err string) {
	switch {
	case reason == "USER_CANCELED":
		return "", ""
	case reason == "ERROR", strings.HasPrefix(reason, "MAX_"): // a limit was reached
		return event.Failed, strings.ToLower(reason)
	}

	return event.Done, ""
}

// agyLine is a line of agy's transcript. Its format isn't documented.
type agyLine struct {
	Type    string `json:"type"`
	Content string `json:"content"`
}

// agyLastMessage is the last thing agy said in answer to the last prompt, which
// it doesn't pass its hooks. Empty when that can't be told from the transcript.
func agyLastMessage(transcript string) string {
	lines, err := tail(transcript)
	if err != nil {
		return ""
	}

	last := ""

	for _, b := range lines {
		var l agyLine
		if json.Unmarshal(b, &l) != nil {
			continue
		}

		switch {
		case l.Type == "USER_INPUT":
			last = ""
		case l.Type == "PLANNER_RESPONSE" && l.Content != "":
			last = l.Content
		}
	}

	return last
}
