// Package email renders events as emails.
package email

import (
	"bytes"
	_ "embed"
	"html/template"
	"net/netip"
	"net/url"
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

// between is what keeps the things in a line apart.
const between = " · "

// Render is the email that reports e.
func Render(e event.Event) (Message, error) {
	title, color := heading(e.Kind)
	problem, about, link := factsOf(e), aboutOf(e), linkOf(e)

	body, err := toHTML(e.Text)
	if err != nil {
		return Message{}, err
	}

	var b bytes.Buffer

	err = pageTemplate.Execute(&b, map[string]any{
		"Title":   title,
		"Color":   template.CSS(color), //nolint:gosec // one of heading's
		"Body":    template.HTML(body), //nolint:gosec // toHTML leaves nothing harmful in
		"Problem": problem,
		"About":   about,
		"Link":    link,
		"Repo":    repo,
	})
	if err != nil {
		return Message{}, err
	}

	return Message{Subject: subject(e), Text: plain(title, e.Text, link, problem, about), HTML: b.String()}, nil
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

// subject is the project and the session in one line, such as
// "[app] Fix the login #1a2b3c4d". It is no other session's, and the same for all
// emails about one until it is renamed, as mail programs make a conversation of the
// emails with the same subject. What happened is the first thing in the body, which
// they show beside it.
func subject(e event.Event) string {
	project := "asentry"
	if e.Dir != "" {
		project = line(filepath.Base(e.Dir))
	}

	name := shorten(line(e.SessionName))
	if name == "" {
		name = line(agentName(e.Agent))
	}

	s := "[" + project + "] " + name

	// Gmail takes no notice of what is in brackets, so this isn't. The end of an id
	// is random, while the start of some is the time.
	if id := []rune(line(e.Session)); len(id) > 0 {
		s += " #" + string(id[max(0, len(id)-idLength):])
	}

	return s
}

// idLength is how much of a session's id is enough to tell it from others.
const idLength = 8

// agentName is what the agent of that name calls itself.
func agentName(name string) string {
	if n := agentNames[name]; n != "" {
		return n
	}

	return name
}

// linkOf is where the session can be opened, if that is a web page. An event is
// read from a file, and a link is for people to click.
func linkOf(e event.Event) string {
	u, err := url.Parse(e.Link)
	if err != nil || u.Host == "" || line(e.Link) != e.Link {
		return ""
	}

	if u.Scheme == "https" || u.Scheme == "http" && isNear(u.Hostname()) {
		return e.Link
	}

	return ""
}

// isNear reports whether host is this machine or one in the same network, where
// an agent's own server needn't have a certificate.
func isNear(host string) bool {
	if host == "localhost" {
		return true
	}

	ip, err := netip.ParseAddr(host)

	return err == nil && (ip.IsLoopback() || ip.IsPrivate())
}

// factsOf is what went wrong, which is part of what happened.
func factsOf(e event.Event) []fact {
	var facts []fact

	for _, f := range []fact{{"Error", e.Error}, {"Details", e.Detail}} {
		if f.Value = strings.TrimSpace(f.Value); f.Value != "" {
			facts = append(facts, f)
		}
	}

	return facts
}

// aboutOf is the rest there is to know about an event, in a line that is easy to
// pass over: where it was, who it is from, how the session went, and when it was.
// The project is first, as it is what tells one such line from another.
func aboutOf(e event.Event) string {
	agent := agentName(e.Agent)
	if e.Account != "" {
		agent += " (" + e.Account + ")"
	}

	words := append(known(line(e.Dir), line(agent), named("subagent", line(e.Subagent))), statsOf(e.Stats)...)

	return strings.Join(append(words, known(line(e.Host), when(e.Time))...), between)
}

// when is a time for people, as an email can be sent long after an event.
func when(t time.Time) string {
	if t.IsZero() {
		return ""
	}

	return t.Format("Mon 2 Jan 2006, 15:04 MST")
}

// plain is the body for readers that don't show HTML.
func plain(title, text, link string, problem []fact, about string) string {
	var b strings.Builder

	b.WriteString(title + "\n\n")

	if text != "" {
		b.WriteString(text + "\n\n")
	}

	if link != "" {
		b.WriteString("Open the session: " + link + "\n\n")
	}

	b.WriteString("-- \n")

	for _, f := range problem {
		b.WriteString(f.Name + ": " + f.Value + "\n")
	}

	if about != "" {
		b.WriteString(about + "\n")
	}

	b.WriteString("\nRouted by asentry: " + repo + "\n")

	return b.String()
}
