package agent_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ysmood/asentry/pkg/agent"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/got"
)

// at is a time on the day of the transcripts below, such as "10:00:05".
func at(g got.G, clock string) time.Time {
	t, err := time.Parse(time.RFC3339, "2026-12-17T"+clock+"Z")
	g.E(err)

	return t
}

// measured is the event a payload is, with the stats as of the time given.
func measured(g got.G, m agent.Meter, payload, clock string) *event.Stats {
	g.Helper()

	e, ok, err := m.Parse([]byte(payload))
	g.E(err)
	g.True(ok)

	e.Time = at(g, clock)
	g.E(m.Measure(&e))

	return e.Stats
}

// The transcript has two turns, with an hour between them, and a subagent in each
// in a file of its own. It has the lines Claude Code writes: several for a call,
// which repeat what it took, the later ones with more of the output. What comes
// after the event isn't for it.
func TestClaudeMeasure(t *testing.T) {
	g, c := claude(t, ".claude")

	const path = "testdata/transcripts/claude/s1.jsonl"

	payload := `{"hook_event_name": "Stop", "transcript_path": "` + path + `", "model": "new",
		"effort": {"level": "xhigh"}, "context_window": {"context_window_size": 1000000}}`

	g.Eq(measured(g, c, payload, "11:00:40"), &event.Stats{
		Model: "new", Effort: "xhigh", Context: 150, Window: 1000000, Turns: 2,
		Turn: event.Usage{
			Time: 40 * time.Second, Calls: 3, Input: 2006, CacheRead: 245, CacheWrite: 10, Output: 36,
		},
		Session: event.Usage{
			Time: 46 * time.Second, Calls: 5, Input: 3016, CacheRead: 245, CacheWrite: 110, Output: 57,
		},
	})

	// A session that ends long after its last turn didn't work until then.
	ended := measured(g, c, strings.Replace(payload, "Stop", "SessionEnd", 1), "11:30:00")
	g.Eq(ended.Turn.Time, 30*time.Second)
}

// Codex tells totals, some of them twice.
func TestCodexMeasure(t *testing.T) {
	g, c, _ := codex(t)

	const path = "testdata/transcripts/codex/rollout.jsonl"

	g.Eq(measured(g, c, `{"hook_event_name": "Stop", "model": "gpt", "transcript_path": "`+path+`"}`, "11:00:06"),
		&event.Stats{
			Model: "gpt", Effort: "xhigh", Context: 220, Window: 1000, Turns: 2,
			Turn:    event.Usage{Time: 6 * time.Second, Calls: 1, Input: 60, CacheRead: 100, CacheWrite: 40, Output: 20},
			Session: event.Usage{Time: 16 * time.Second, Calls: 2, Input: 100, CacheRead: 160, CacheWrite: 40, Output: 30},
		})
}

func TestAgyMeasure(t *testing.T) {
	g, a, _ := agy(t)

	const path = "testdata/transcripts/antigravity-cli/transcript_full.jsonl"

	g.Eq(measured(g, a, `{"hookEventName": "Stop", "modelName": "gemini-4-neon-high", "transcriptPath": "`+path+`"}`,
		"11:00:06"), &event.Stats{
		Model: "gemini-4-neon", Effort: "high", Context: 75, Turns: 2,
		Turn:    event.Usage{Time: 6 * time.Second, Calls: 2, Input: 18, CacheRead: 110, Output: 13},
		Session: event.Usage{Time: 10 * time.Second, Calls: 3, Input: 68, CacheRead: 110, Output: 18},
	})

	e, _, err := a.Parse([]byte(`{"hookEventName": "Stop", "modelName": "some-model"}`))
	g.E(err)
	g.Eq(e.Stats, &event.Stats{Model: "some-model"})
}

// login is how the first prompt of some sessions below begins, or their title.
const login = "Fix the login"

// named is the name of the session a transcript with those lines is of.
func named(t *testing.T, m agent.Meter, payload string, lines ...string) string {
	t.Helper()

	g := got.T(t)

	// agy's is in a directory of that name.
	path := filepath.Join(t.TempDir(), "antigravity-cli", "t.jsonl")
	g.E(os.MkdirAll(filepath.Dir(path), 0o755))
	g.E(os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600))

	e, ok, err := m.Parse([]byte(payload))
	g.E(err)
	g.True(ok)

	e.Time, e.Transcript = at(g, "12:00:00"), path
	g.E(m.Measure(&e))

	return e.SessionName
}

func TestClaudeSessionName(t *testing.T) {
	g, c := claude(t, ".claude")

	const (
		payload = `{"hook_event_name": "Stop"}`
		meta    = `{"type":"user","isMeta":true,"message":{"content":"not the user's"}}`
		prompt  = `{"type":"user","message":{"content":"Fix the login\nIt fails."}}`
		second  = `{"type":"user","message":{"content":"more"}}`
		title   = `{"type":"ai-title","aiTitle":"Login fix"}`
		custom  = `{"type":"custom-title","customTitle":"mine"}`
		// With what Claude Code adds to a prompt.
		list = `{"type":"user","message":{"content":[{"type":"image"},` +
			`{"type":"text","text":"<ide_opened_file>x</ide_opened_file>"},{"type":"text","text":"Fix it"}]}}`
		command = `{"type":"user","message":{"content":"<command-name>/review</command-name>"}}`
	)

	for _, tc := range []struct {
		want  string
		lines []string
	}{
		{login, []string{meta, prompt, second}},
		{"Fix it", []string{list, second}},
		{"Login fix", []string{prompt, title, second}},
		{"mine", []string{prompt, custom, title}},
		// It would have had no name before the second prompt.
		{"", []string{command, second}},
		{"", nil},
	} {
		g.Desc("%v", tc.lines).Eq(named(t, c, payload, tc.lines...), tc.want)
	}
}

func TestCodexSessionName(t *testing.T) {
	g, c, _ := codex(t)

	const (
		payload = `{"hook_event_name": "Stop"}`
		context = `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"text":"\"UserMessage\""}]}}`
		item    = `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage",` +
			`"content":[{"type":"text","text":"Fix the login\nIt fails."}]}}}`
		old = `{"type":"event_msg","payload":{"type":"user_message","message":"Fix it"}}`
		// With what an editor adds to a prompt, and with a tag that is the user's.
		added = `{"type":"event_msg","payload":{"type":"user_message","message":"<ide_opened_file path=\"a\">\nx\n` +
			`</ide_opened_file>\n<note>y</note>\n\nFix it\nnow"}}`
		html = `{"type":"event_msg","payload":{"type":"user_message","message":"<div> is too wide"}}`
	)

	g.Eq(named(t, c, payload, context, item, old), login)
	g.Eq(named(t, c, payload, context, old, item), "Fix it")
	g.Eq(named(t, c, payload, added), "Fix it")
	g.Eq(named(t, c, payload, html), "<div> is too wide")
	g.Eq(named(t, c, payload, context), "")
}

func TestAgySessionName(t *testing.T) {
	g, a, _ := agy(t)

	const (
		payload = `{"hookEventName": "Stop"}`
		tagged  = `{"type":"USER_INPUT","content":"<USER_REQUEST>\nFix the login\n</USER_REQUEST>\n<USER_SETTINGS_CHANGE>"}`
		plain   = `{"type":"USER_INPUT","content":"Fix it"}`
	)

	g.Eq(named(t, a, payload, tagged, plain), login)
	g.Eq(named(t, a, payload, plain, tagged), "Fix it")
}

func TestOpenCodeSessionName(t *testing.T) {
	g, o, _ := openCode(t)

	for title, want := range map[string]string{
		login: login,
		// What a session is called until OpenCode has named it.
		"New session - 2026-12-17T10:00:00.000Z": "",
		"":                                       "",
	} {
		e, _, err := o.Parse([]byte(`{"type": "session.execution.succeeded", "title": "` + title + `"}`))
		g.E(err)
		g.Desc("%s", title).Eq(e.SessionName, want)
	}
}

// OpenCode's plugin passes on the stats itself.
func TestOpenCodeStats(t *testing.T) {
	g, o, _ := openCode(t)

	e, _, err := o.Parse([]byte(`{"type": "session.execution.succeeded",
		"turn": {"started": 1000, "until": 3500, "model": {"id": "model-a", "variant": "max"}, "steps": [
			{"cost": 0.1, "tokens": {"input": 10, "output": 1, "reasoning": 2, "cache": {"read": 5, "write": 6}}},
			{"cost": 0.2, "tokens": {"input": 20, "output": 3, "reasoning": 0, "cache": {"read": 30, "write": 0}}}]},
		"before": {"cost": 1, "model": {"id": "other"},
			"tokens": {"input": 100, "output": 10, "reasoning": 1, "cache": {"read": 50, "write": 5}}}}`))
	g.E(err)
	g.InDelta(e.Stats.Turn.Cost, 0.3, 0.001)
	g.InDelta(e.Stats.Session.Cost, 1.3, 0.001)

	e.Stats.Turn.Cost, e.Stats.Session.Cost = 0, 0
	g.Eq(e.Stats, &event.Stats{
		Model: "model-a", Effort: "max", Context: 53,
		Turn:    event.Usage{Time: 2500 * time.Millisecond, Calls: 2, Input: 30, CacheRead: 35, CacheWrite: 6, Output: 6},
		Session: event.Usage{Input: 130, CacheRead: 85, CacheWrite: 11, Output: 17},
	})

	// Between turns there is only what the session had taken before.
	e, _, err = o.Parse([]byte(`{"type": "session.created", "before": {"model": {"id": "model-a"}}}`))
	g.E(err)
	g.Eq(e.Stats, &event.Stats{Model: "model-a"})
}

// A transcript that says nothing asentry knows, or none, leaves what the hook
// was told.
func TestMeasureNothing(t *testing.T) {
	g, c := claude(t, ".claude")
	path := filepath.Join(t.TempDir(), "s.jsonl")
	payload := `{"hook_event_name": "Stop", "model": "m", "transcript_path": "` + path + `"}`

	g.E(os.WriteFile(path, []byte("not JSON\n{}\n"), 0o600))
	g.Eq(measured(g, c, payload, "10:00:00"), &event.Stats{Model: "m"})

	g.E(os.Remove(path))

	e, _, err := c.Parse([]byte(payload))
	g.E(err)
	g.Err(c.Measure(&e))
}
