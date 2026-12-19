package agent

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/fsx"
)

// OpenCode is OpenCode, since its version 2. It has no hooks that run a command,
// but loads every file in its plugins directory by itself, so asentry puts one
// there that passes on what happens.
type OpenCode struct {
	Env Env
}

//go:embed opencode.js
var openCodePlugin []byte

// openCodeCommand is the line of the plugin that names the command to run.
const openCodeCommand = "const command = [] // filled in by asentry\n"

// openCodeMark starts the plugin, which tells it from a file of the user's.
const openCodeMark = "// Installed by asentry"

// Name implements Agent.
func (o *OpenCode) Name() string { return "opencode" }

// Present implements Agent.
func (o *OpenCode) Present() bool {
	fi, err := os.Stat(o.Env.OpenCodeDir)

	return err == nil && fi.IsDir()
}

// Notes implements Agent.
func (o *OpenCode) Notes() Notes { return Notes{} }

func (o *OpenCode) file() string { return filepath.Join(o.Env.OpenCodeDir, "plugins", "asentry.js") }

// Install implements Agent.
func (o *OpenCode) Install() ([]string, error) {
	path := o.file()

	if _, err := o.ours(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	b, err := o.plugin()
	if err != nil {
		return nil, err
	}

	return []string{path}, fsx.WriteFile(path, b, 0o644)
}

// plugin is the plugin's source.
func (o *OpenCode) plugin() ([]byte, error) {
	command, err := encode(append([]string{o.Env.Exe}, o.Env.hookArgs(o.Name())...), "")
	if err != nil {
		return nil, err
	}

	line := append([]byte("const command = "), command...)

	return bytes.Replace(openCodePlugin, []byte(openCodeCommand), line, 1), nil
}

// Places implements Agent.
func (o *OpenCode) Places() ([]Place, error) {
	p := Place{Path: o.file(), State: Missing}

	if ours, _ := o.ours(); ours {
		want, err := o.plugin()
		if err != nil {
			return nil, err
		}

		p.State = Outdated
		if b, err := os.ReadFile(p.Path); err == nil && bytes.Equal(b, want) {
			p.State = SetUp
		}
	}

	return []Place{p}, nil
}

// Remove implements Agent.
func (o *OpenCode) Remove() ([]string, error) {
	if ours, _ := o.ours(); !ours {
		return nil, nil
	}

	return []string{o.file()}, os.Remove(o.file())
}

// ours reports whether the file there is asentry's. The error says why not.
func (o *OpenCode) ours() (bool, error) {
	b, err := os.ReadFile(o.file())
	if err != nil {
		return false, err
	}

	if !bytes.HasPrefix(b, []byte(openCodeMark)) {
		return false, fmt.Errorf("%s is there already and isn't asentry's: move it away first", o.file())
	}

	return true, nil
}

// openCodePayload is what the plugin passes on: one of OpenCode's events, with
// what asentry wants to know about its session.
type openCodePayload struct {
	Type string `json:"type"`
	Data struct {
		// Every event but form.created has the session's id here.
		SessionID string `json:"sessionID"` //nolint:tagliatelle // OpenCode's name
		// Of session.execution.failed.
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
		// Of permission.asked.
		Action    string   `json:"action"`
		Resources []string `json:"resources"`
		Message   string   `json:"message"`
		// Of form.created.
		Form openCodeForm `json:"form"`
	} `json:"data"`
	Directory string `json:"directory"`
	ParentID  string `json:"parentID"` //nolint:tagliatelle // OpenCode's name
	// Title is the session's name.
	Title string `json:"title"`
	// Text is what the agent said last.
	Text string `json:"text"`
	// Turn is what the turn took so far, and Before what the session had taken when
	// it began.
	Turn   *openCodeTurn `json:"turn"`
	Before openCodeStep  `json:"before"`
}

// openCodeTurn is a turn, with its times in milliseconds.
type openCodeTurn struct {
	Started int64          `json:"started"`
	Until   int64          `json:"until"`
	Model   openCodeModel  `json:"model"`
	Steps   []openCodeStep `json:"steps"`
}

// openCodeStep is what one or more calls of the model took.
type openCodeStep struct {
	Model  openCodeModel `json:"model"`
	Cost   float64       `json:"cost"`
	Tokens struct {
		Input     int `json:"input"`
		Output    int `json:"output"`
		Reasoning int `json:"reasoning"`
		Cache     struct {
			Read  int `json:"read"`
			Write int `json:"write"`
		} `json:"cache"`
	} `json:"tokens"`
}

type openCodeModel struct {
	ID string `json:"id"`
	// Variant is how hard the model thinks, for those that let one choose.
	Variant string `json:"variant"`
}

func (s openCodeStep) usage() event.Usage {
	t := s.Tokens

	return event.Usage{
		Input: t.Input, CacheRead: t.Cache.Read, CacheWrite: t.Cache.Write, Output: t.Output + t.Reasoning, Cost: s.Cost,
	}
}

// stats is how the session went so far.
func (p openCodePayload) stats() *event.Stats {
	s := &event.Stats{Model: p.Before.Model.ID, Effort: p.Before.Model.Variant, Session: p.Before.usage()}
	if p.Turn == nil {
		return s
	}

	if m := p.Turn.Model; m.ID != "" {
		s.Model, s.Effort = m.ID, m.Variant
	}

	for _, step := range p.Turn.Steps {
		u := step.usage()
		u.Calls = 1

		s.Turn = s.Turn.Plus(u)
		s.Context = u.In() + u.Output
	}

	s.Session = s.Session.Plus(s.Turn)
	s.Turn.Time = time.Duration(p.Turn.Until-p.Turn.Started) * time.Millisecond
	// How often OpenCode called the model before isn't known.
	s.Session.Calls = 0

	return s
}

// openCodeForm is a form the user is to fill in, as questions are put.
type openCodeForm struct {
	SessionID string `json:"sessionID"` //nolint:tagliatelle // OpenCode's name
	Title     string `json:"title"`
	Fields    []struct {
		Title       string   `json:"title"`
		Description string   `json:"description"`
		Options     []option `json:"options"`
	} `json:"fields"`
}

// openCodeUntitled is the title of a session that OpenCode has yet to name.
var openCodeUntitled = regexp.MustCompile(`^(New|Child) session - \d{4}-\d{2}-\d{2}T`)

// Parse implements Agent.
func (o *OpenCode) Parse(payload []byte) (event.Event, bool, error) {
	var p openCodePayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return event.Event{}, false, err
	}

	e := event.Event{Agent: o.Name(), Session: p.Data.SessionID, Dir: p.Directory, Stats: p.stats()}
	subagent := p.ParentID != ""

	if !openCodeUntitled.MatchString(p.Title) {
		e.SessionName = p.Title
	}

	switch p.Type {
	case "session.execution.succeeded":
		if !subagent {
			e.Kind, e.Text = event.Done, p.Text
		}
	case "session.execution.failed":
		if !subagent {
			e.Kind, e.Error, e.Detail = event.Failed, p.Data.Error.Type, p.Data.Error.Message
		}
	case "permission.asked":
		e.Kind, e.Text = event.Permission, openCodePermission(p.Data.Message, p.Data.Action, p.Data.Resources)
	case "form.created":
		e.Kind, e.Session, e.Text = event.Question, p.Data.Form.SessionID, p.Data.Form.text()
	case "session.created":
		if !subagent {
			e.Kind = event.Start
		}
	}

	e.Link = o.page(e.Session)

	return e, e.Kind != "", nil
}

// openCodePermission is what the user is asked to allow.
func openCodePermission(message, action string, resources []string) string {
	text := "OpenCode wants to use " + action
	if message != "" {
		text = "**" + message + "**"
	}

	if len(resources) > 0 {
		text += "\n```\n" + strings.Join(resources, "\n") + "\n```"
	}

	return text
}

// text renders what the form asks, as Markdown.
func (f openCodeForm) text() string {
	asked := make([]question, 0, len(f.Fields))

	for _, field := range f.Fields {
		q := question{Question: field.Description, Options: field.Options}
		if q.Question == "" {
			q.Question = field.Title
		}

		asked = append(asked, q)
	}

	if len(asked) == 0 {
		return f.Title
	}

	return render(asked)
}
