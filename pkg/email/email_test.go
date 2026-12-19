package email_test

import (
	"strings"
	"testing"
	"time"

	"github.com/ysmood/asentry/pkg/email"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/got"
)

func TestSubject(t *testing.T) {
	g := got.T(t)

	const (
		id  = "0193c1a2-0000-7000-8000-00001a2b3c4d"
		dir = "/repos/app"
	)

	for _, tc := range []struct {
		want string
		e    event.Event
	}{
		{"[app] Fix the login #1a2b3c4d", event.Event{Dir: dir, Session: id, SessionName: "Fix the login"}},
		// What happened doesn't show, or the emails of a session wouldn't stay together.
		{"[app] Fix the login #1a2b3c4d", event.Event{
			Kind: event.Failed, Text: "text", Error: "error", Dir: dir, Session: id, SessionName: "Fix the login",
		}},
		{"[app] Claude Code #1a2b3c4d", event.Event{Agent: "claude", Dir: dir, Session: id}},
		{"[app] other #s1", event.Event{Agent: "other", Dir: dir, Session: "s1"}},
		{"[asentry] Test email", event.Event{Agent: "asentry", SessionName: "Test email"}},
	} {
		m, err := email.Render(tc.e)
		g.E(err)
		g.Eq(m.Subject, tc.want)
	}
}

// A subject is one line of a sane length, whatever an agent or a directory's
// name has in it.
func TestSubjectIsALine(t *testing.T) {
	g := got.T(t)

	m, err := email.Render(event.Event{
		Dir: "/repos/a\r\nBcc: x@y.z", Session: "s\r\n1", SessionName: strings.Repeat("word\n", 100),
	})
	g.E(err)
	g.Has(m.Subject, "[a Bcc: x@y.z] word")
	g.True(strings.HasSuffix(m.Subject, " word... #s 1"))
	g.Lt(len(m.Subject), 125)
	g.False(strings.ContainsAny(m.Subject, "\r\n"))

	m, err = email.Render(event.Event{SessionName: strings.Repeat("长", 200)})
	g.E(err)
	g.Eq(m.Subject, "[asentry] "+strings.Repeat("长", 77)+"...")
}

func TestBody(t *testing.T) {
	g := got.T(t)

	m, err := email.Render(event.Event{
		Agent: "claude", Account: "claude-work", Kind: event.Failed, Host: "mac", Dir: "/repos/<app>",
		Text: "It **broke**.\n\n| a | b |\n| - | - |\n| 1 | 2 |", Error: "rate_limit", Detail: "429",
	})
	g.E(err)

	g.Eq(m.Text, `Failed

It **broke**.

| a | b |
| - | - |
| 1 | 2 |

-- 
Error: rate_limit
Details: 429
/repos/<app> · Claude Code (claude-work) · mac

Routed by asentry: https://github.com/ysmood/asentry
`)

	// What went wrong is part of what happened. The rest is a line to pass over.
	for _, want := range []string{
		"Failed</p>", "It <strong>broke</strong>.", "<td>1</td>", "#cf222e",
		"<td>rate_limit</td>", "<td>429</td>",
		`>/repos/&lt;app&gt; · Claude Code (claude-work) · mac · <a href="https://github.com/ysmood/asentry" ` +
			`style="color: #57606a">Routed by asentry</a></p>`,
	} {
		g.Desc("%s", want).Has(m.HTML, want)
	}

	// It is one line, whatever a directory is called.
	m, err = email.Render(event.Event{Agent: "codex", Subagent: "s\n1", Dir: "/repos/a\nb", Host: "mac"})
	g.E(err)
	g.Has(m.Text, "-- \n/repos/a b · Codex · subagent s 1 · mac\n\nRouted by")
	g.False(strings.Contains(m.HTML, "<table"))

	m, err = email.Render(event.Event{Kind: event.Done})
	g.E(err)
	g.Has(m.Text, "Done\n\n-- \n\nRouted by")
	g.Has(m.HTML, `color: #57606a"><a href=`)
}

// A session that has a page can be opened from the email, under what the agent
// wrote and above the line with the rest.
func TestLink(t *testing.T) {
	g := got.T(t)

	const page = "https://claude.ai/code/session_01AbCdEf"

	m, err := email.Render(event.Event{
		Agent: "codex", Kind: event.Failed, Text: "It broke.", Error: "rate_limit", Link: page,
	})
	g.E(err)
	g.Has(m.Text, "It broke.\n\nOpen the session: "+page+"\n\n-- \nError: rate_limit\nCodex\n")

	link := `<p style="margin-top: 24px"><a href="` + page + `" style="color: #0969da">Open the session</a></p>`
	g.Has(m.HTML, link)
	g.Gt(strings.Index(m.HTML, link), strings.Index(m.HTML, "<td>rate_limit</td>"))
	g.Lt(strings.Index(m.HTML, link), strings.Index(m.HTML, ">Codex · "))

	// An agent's own server is near, and has no certificate.
	for _, near := range []string{
		"http://127.0.0.1:49374/?session=ses_1", "http://[::1]:49374/", "http://localhost:49374/",
		"http://192.168.1.2:49374/",
	} {
		m, err := email.Render(event.Event{Kind: event.Done, Link: near})
		g.E(err)
		g.Has(m.Text, "Open the session: "+near+"\n")
		g.Has(m.HTML, `<a href="`+near+`"`)
	}

	// An event is read from a file, and a link is for people to click.
	for _, bad := range []string{
		"http://8.8.8.8/", "http://127.0.0.1.evil.example/", "http://127.0.0.1@evil.example/",
		"", "http://claude.ai/code/session_1", "javascript:alert(1)", "https:///x", "claude.ai/code/session_1",
		"https://claude.ai/\nBcc: x@example.org", "file:///etc/passwd",
	} {
		m, err := email.Render(event.Event{Kind: event.Done, Text: "Done.", Link: bad})
		g.E(err)
		g.Desc("%s", bad).False(strings.Contains(m.Text+m.HTML, "Open the session"))
	}
}

// What an agent writes may be what a page it read told it to.
func TestBodyIsHarmless(t *testing.T) {
	g := got.T(t)

	m, err := email.Render(event.Event{Kind: event.Done, Text: `
<script>alert(1)</script> <img src="https://evil.example/1">

![secret](https://evil.example/?q="x"&y) ![x](javascript:alert(2)) [y](javascript:alert(3))`})
	g.E(err)

	for _, bad := range []string{"<script", "<img", "javascript:"} {
		g.Desc("%s", bad).False(strings.Contains(m.HTML, bad))
	}

	g.Has(m.HTML, `Image: secret</a>`)
}

// An email can come long after the event.
func TestWhen(t *testing.T) {
	g := got.T(t)

	m, err := email.Render(event.Event{Kind: event.Done, Time: time.Date(2026, 12, 17, 22, 54, 0, 0, time.UTC)})
	g.E(err)
	g.Has(m.Text, "-- \nThu 17 Dec 2026, 22:54 UTC\n")
}

func TestStats(t *testing.T) {
	g := got.T(t)

	render := func(s *event.Stats) email.Message {
		m, err := email.Render(event.Event{Kind: event.Done, Text: "Done.", Dir: "/repos/app", Stats: s})
		g.E(err)

		return m
	}

	m := render(&event.Stats{
		Model: "claude-opus", Effort: "xhigh", Context: 662_000, Window: 1_000_000, Turns: 29,
		Turn: event.Usage{Time: 3*time.Minute + 2*time.Second, Calls: 4, Input: 10, CacheRead: 1990, Output: 999},
		Session: event.Usage{
			Time: 78 * time.Minute, Calls: 209, Input: 2_000_000, CacheRead: 66_000_000, Output: 402_567, Cost: 1.234,
		},
	})

	const all = "/repos/app · claude-opus xhigh · context 66% · turn 3m 2s · session 1h 18m, $1.23"

	g.Has(m.Text, "-- \n"+all+"\n\nRouted by")
	g.Has(m.HTML, ">"+all+" · <a href=")

	// Only what is known is shown.
	for want, s := range map[string]*event.Stats{
		" · m":                   {Model: "m"},
		" · high · context 1.5K": {Effort: "high", Context: 1500},
		" · turn under $0.01 · session 2d 1h": {
			Turn: event.Usage{Cost: 0.001}, Session: event.Usage{Time: 49 * time.Hour},
		},
		"":  nil,
		" ": {},
	} {
		g.Desc("%s", want).Has(render(s).Text, "-- \n/repos/app"+strings.TrimRight(want, " ")+"\n")
	}
}
