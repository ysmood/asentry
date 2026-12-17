// Package email renders events as emails.
package email

import (
	"bytes"
	_ "embed"
	"html/template"
	"path/filepath"
	"strings"
	"time"

	"github.com/ysmood/asentry/pkg/event"
)

// Message is an email about an event.
type Message struct {
	Subject string
	// Text and HTML are the same body, for one kind of reader each.
	Text, HTML string
}

// repo is where to read about asentry.
const repo = "https://github.com/ysmood/asentry"

// agentNames is what the agents call themselves.
var agentNames = map[string]string{
	"claude":   "Claude Code",
	"codex":    "Codex",
	"agy":      "Antigravity CLI",
	"opencode": "OpenCode",
}

//go:embed email.html
var page string

var pageTemplate = template.Must(template.New("email").Parse(page))

// fact is something to know about an event besides what the agent wrote.
type fact struct{ Name, Value string }

// Render is the email that reports e.
func Render(e event.Event) (Message, error) {
	title, color := heading(e.Kind)
	facts := factsOf(e)

	body, err := toHTML(e.Text)
	if err != nil {
		return Message{}, err
	}

	var b bytes.Buffer

	err = pageTemplate.Execute(&b, map[string]any{
		"Title": title,
		"Color": template.CSS(color), //nolint:gosec // one of heading's
		"Body":  template.HTML(body), //nolint:gosec // toHTML leaves nothing harmful in
		"Facts": facts,
		"Stats": statsOf(e.Stats),
		"Repo":  repo,
	})
	if err != nil {
		return Message{}, err
	}

	return Message{Subject: subject(e), Text: plain(title, e.Text, facts, statsOf(e.Stats)), HTML: b.String()}, nil
}

// heading says what happened, and in which color.
func heading(k event.Kind) (title, color string) {
	const (
		green  = "#2da44e"
		red    = "#cf222e"
		yellow = "#d4a72c"
		gray   = "#8c959f"
	)

	switch k {
	case event.Done:
		return "Done", green
	case event.Failed:
		return "Failed", red
	case event.Permission:
		return "Needs permission", yellow
	case event.Question:
		return "Has a question", yellow
	case event.Idle:
		return "Waiting for you", gray
	case event.Start:
		return "Session started", gray
	case event.End:
		return "Session ended", gray
	}

	return string(k), gray
}

// subject is the project and what happened in one line, such as
// "[app] All tests pass.".
func subject(e event.Event) string {
	project := "asentry"
	if e.Dir != "" {
		project = line(filepath.Base(e.Dir))
	}

	return "[" + project + "] " + summary(e)
}

// summary is what happened in one line: what the agent said, where that tells.
func summary(e event.Event) string {
	title, _ := heading(e.Kind)
	said := firstLine(e.Text)

	switch e.Kind {
	case event.Failed:
		// What the agent said is the error again, or came before it.
		for _, why := range []string{line(e.Detail), line(e.Error), said} {
			if why != "" {
				return title + ": " + shorten(why)
			}
		}
	case event.Permission:
		if said != "" {
			return "Permission: " + said
		}
	case event.Question:
		if said != "" {
			return "Question: " + said
		}
	default:
		if said != "" {
			return said
		}
	}

	return title
}

func factsOf(e event.Event) []fact {
	agent := e.Agent
	if n := agentNames[agent]; n != "" {
		agent = n
	}

	if e.Account != "" {
		agent += " (" + e.Account + ")"
	}

	var facts []fact

	for _, f := range []fact{
		{"Error", e.Error},
		{"Details", e.Detail},
		{"Project", e.Dir},
		{"Agent", agent},
		{"Subagent", e.Subagent},
		{"Host", e.Host},
		{"When", when(e.Time)},
	} {
		if f.Value = strings.TrimSpace(f.Value); f.Value != "" {
			facts = append(facts, f)
		}
	}

	return facts
}

// when is a time for people, as an email can be sent long after an event.
func when(t time.Time) string {
	if t.IsZero() {
		return ""
	}

	return t.Format("Mon 2 Jan 2006, 15:04 MST")
}

// plain is the body for readers that don't show HTML.
func plain(title, text string, facts []fact, s *stats) string {
	var b strings.Builder

	b.WriteString(title + "\n\n")

	if text != "" {
		b.WriteString(text + "\n\n")
	}

	b.WriteString("-- \n")

	for _, f := range facts {
		b.WriteString(f.Name + ": " + f.Value + "\n")
	}

	if s != nil {
		b.WriteString("\nSession\n")

		for _, f := range s.Facts {
			b.WriteString(f.Name + ": " + f.Value + "\n")
		}

		for _, r := range s.Rows {
			b.WriteString(r.Name + ": " + r.Turn + " this turn, " + r.Session + " in all\n")
		}
	}

	b.WriteString("\nRouted by asentry: " + repo + "\n")

	return b.String()
}
