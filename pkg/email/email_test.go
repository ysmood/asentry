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

	for _, tc := range []struct {
		want string
		e    event.Event
	}{
		{"All tests pass.", event.Event{Kind: event.Done, Text: "All tests pass. I also fixed the lint."}},
		{"Fixed the race in lock.go", event.Event{
			Kind: event.Done, Text: "## Summary\n\n- **Fixed** the race in `lock.go`\n- More",
		}},
		{"See the docs for more", event.Event{Kind: event.Done, Text: "See [the docs](https://x.y/z)\nfor more"}},
		{"Summary", event.Event{Kind: event.Done, Text: "# Summary"}},
		{"Released v0.1.0 today", event.Event{Kind: event.Done, Text: "```\ncode\n```\nReleased v0.1.0 today"}},
		{"修好了。", event.Event{Kind: event.Done, Text: "修好了。还有别的。"}},
		{"Done", event.Event{Kind: event.Done}},
		{"Failed: high demand", event.Event{
			Kind: event.Failed, Text: "API Error", Error: "overloaded", Detail: "high\ndemand",
		}},
		{"Failed: rate_limit", event.Event{Kind: event.Failed, Error: "rate_limit"}},
		{"Failed: API Error", event.Event{Kind: event.Failed, Text: "API Error"}},
		{"Failed", event.Event{Kind: event.Failed}},
		{"Permission: May I run it?", event.Event{Kind: event.Permission, Text: "**May I run it?**\n```\nls\n```"}},
		{"Needs permission", event.Event{Kind: event.Permission}},
		{"Question: Which one?", event.Event{Kind: event.Question, Text: "**Which one?**\n- A: first"}},
		{"Claude is waiting for your input", event.Event{Kind: event.Idle, Text: "Claude is waiting for your input"}},
		{"Session started", event.Event{Kind: event.Start}},
		{"Session ended", event.Event{Kind: event.End}},
	} {
		tc.e.Dir = "/repos/app"

		m, err := email.Render(tc.e)
		g.E(err)
		g.Eq(m.Subject, "[app] "+tc.want)
	}

	m, err := email.Render(event.Event{Kind: event.Done})
	g.E(err)
	g.Eq(m.Subject, "[asentry] Done")
}

// A subject is one line of a sane length, whatever an agent or a directory's
// name has in it.
func TestSubjectIsALine(t *testing.T) {
	g := got.T(t)

	m, err := email.Render(event.Event{
		Kind: event.Done, Dir: "/repos/a\r\nBcc: x@y.z", Text: strings.Repeat("word ", 100),
	})
	g.E(err)
	g.Has(m.Subject, "[a Bcc: x@y.z] word")
	g.True(strings.HasSuffix(m.Subject, " word..."))
	g.Lt(len(m.Subject), 125)
	g.False(strings.ContainsAny(m.Subject, "\r\n"))

	m, err = email.Render(event.Event{Kind: event.Done, Text: strings.Repeat("长", 200)})
	g.E(err)
	g.Eq(m.Subject, "[asentry] "+strings.Repeat("长", 97)+"...")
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
Project: /repos/<app>
Agent: Claude Code (claude-work)
Host: mac

Routed by asentry: https://github.com/ysmood/asentry
`)

	for _, want := range []string{
		"Failed</p>", "It <strong>broke</strong>.", "<td>1</td>", "Claude Code (claude-work)",
		"/repos/&lt;app&gt;", "#cf222e",
		`<a href="https://github.com/ysmood/asentry" style="color: #57606a">Routed by asentry</a>`,
	} {
		g.Desc("%s", want).Has(m.HTML, want)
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
	g.Has(m.Text, "When: Thu 17 Dec 2026, 22:54 UTC\n")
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

	g.Has(m.Text, `
Session
Model: claude-opus
Effort: xhigh
Context: 662K of 1M (66%)
Turns: 29
Time: 3m 2s this turn, 1h 18m in all
Model calls: 4 this turn, 209 in all
Tokens in: 2K (99% cached) this turn, 68M (97% cached) in all
Tokens out: 999 this turn, 402K in all
Cost: - this turn, $1.23 in all

Routed by`)

	for _, want := range []string{"Session</p>", ">This turn</td>", "<td>68M (97% cached)</td>"} {
		g.Desc("%s", want).Has(m.HTML, want)
	}

	// Only what is known is shown.
	m = render(&event.Stats{Model: "m"})
	g.Has(m.Text, "\nSession\nModel: m\n\nRouted by")
	g.False(strings.Contains(m.HTML, "This turn"))

	for _, s := range []*event.Stats{nil, {}} {
		m = render(s)
		g.False(strings.Contains(m.Text+m.HTML, "Session"))
	}
}
