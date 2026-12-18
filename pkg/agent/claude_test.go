package agent_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ysmood/asentry/pkg/agent"
	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/got"
)

const (
	exe   = "/bin dir/asentry"
	moved = "/moved/asentry"
	name  = "claude"
)

// claude is a user with the given config directories under their home, each of
// which Claude Code has worked in.
func claude(t *testing.T, dirs ...string) (got.G, *agent.Claude) {
	t.Helper()

	g := got.T(t)
	home := t.TempDir()

	for _, d := range dirs {
		g.E(os.MkdirAll(filepath.Join(home, d, "projects"), 0o755))
	}

	return g, &agent.Claude{Env: agent.Env{
		Paths:    config.Paths{Home: filepath.Join(home, ".config", "asentry"), IsDefault: true},
		UserHome: home,
		Exe:      exe,
	}}
}

func TestClaudeParse(t *testing.T) {
	g, c := claude(t, ".claude")

	for _, tc := range []struct {
		payload string
		want    event.Event
	}{
		{`{"hook_event_name": "Stop", "last_assistant_message": "All tests pass."}`,
			event.Event{Kind: event.Done, Text: "All tests pass."}},
		{`{"hook_event_name": "StopFailure", "error": "rate_limit", "error_details": "429",
			"last_assistant_message": "API Error", "agent_id": "a1"}`,
			event.Event{Kind: event.Failed, Text: "API Error", Error: "rate_limit", Detail: "429", Subagent: "a1"}},
		{`{"hook_event_name": "Notification", "notification_type": "permission_prompt",
			"message": "Claude needs your permission to use Bash"}`,
			event.Event{Kind: event.Permission, Text: "Claude needs your permission to use Bash"}},
		{`{"hook_event_name": "Notification", "notification_type": "idle_prompt", "message": "Waiting"}`,
			event.Event{Kind: event.Idle, Text: "Waiting"}},
		{`{"hook_event_name": "PreToolUse", "tool_name": "AskUserQuestion", "tool_input": {"questions": [
			{"question": "Which one?", "options": [{"label": "A", "description": "the first"}, {"label": "B"}]},
			{"question": "Sure?"}]}}`,
			event.Event{Kind: event.Question, Text: "**Which one?**\n- A: the first\n- B\n\n**Sure?**"}},
		{`{"hook_event_name": "PreToolUse", "tool_name": "ExitPlanMode", "tool_input": {"plan": "1. Do it"}}`,
			event.Event{Kind: event.Question, Text: "**Approve this plan?**\n\n1. Do it"}},
		{`{"hook_event_name": "PreToolUse", "tool_name": "AskUserQuestion",
			"tool_input": {"questions": "?"}}`, event.Event{Kind: event.Question}},
		{`{"hook_event_name": "SessionStart", "source": "resume"}`, event.Event{Kind: event.Start}},
		{`{"hook_event_name": "SessionEnd", "reason": "other"}`, event.Event{Kind: event.End}},
	} {
		e, ok, err := c.Parse([]byte(tc.payload))
		g.Desc("%s", tc.payload).E(err)
		g.Desc("%s", tc.payload).True(ok)

		e.Stats, e.Transcript = nil, "" // see stats_test.go
		tc.want.Agent = name
		g.Desc("%s", tc.payload).Eq(e, tc.want)
	}
}

func TestClaudeParseIgnores(t *testing.T) {
	g, c := claude(t, ".claude")

	for _, payload := range []string{
		`{"hook_event_name": "Notification", "notification_type": "auth_success"}`,
		`{"hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_input": {"command": "ls"}}`,
		`{"hook_event_name": "SessionStart", "source": "compact"}`,
		`{"hook_event_name": "SomethingNew"}`,
		`{}`,
	} {
		_, ok, err := c.Parse([]byte(payload))
		g.Desc("%s", payload).E(err)
		g.Desc("%s", payload).False(ok)
	}

	_, _, err := c.Parse([]byte("not JSON"))
	g.Err(err)
}

// The account is told by where the transcript is, and only when it says
// something: there is more than one.
func TestClaudeParseAccount(t *testing.T) {
	// stop is the end of a turn of the session whose transcript is in a config
	// directory, at the path given from its project's.
	stop := func(dir string, path ...string) []byte {
		if path == nil {
			path = []string{"s1.jsonl"}
		}

		return []byte(got.T(t).ToJSONString(map[string]string{
			"hook_event_name": "Stop",
			"session_id":      "s1",
			"cwd":             "/repos/app",
			"transcript_path": filepath.Join(append([]string{dir, "projects", "-repos-app"}, path...)...),
		}))
	}

	g, c := claude(t, ".claude", ".claude-work")

	e, _, err := c.Parse(stop(filepath.Join(c.Env.UserHome, ".claude-work")))
	g.E(err)
	g.Eq(e.Session, "s1")
	g.Eq(e.Dir, "/repos/app")
	g.Eq(e.Account, "claude-work")

	e, _, err = c.Parse(stop(filepath.Join(c.Env.UserHome, ".claude")))
	g.E(err)
	g.Eq(e.Account, name)

	// A session started from the app has a transcript deeper in the directory too.
	e, _, err = c.Parse(stop(filepath.Join(c.Env.UserHome, ".claude-work"), "s1", "remote-control", "s1.jsonl"))
	g.E(err)
	g.Eq(e.Account, "claude-work")

	g, c = claude(t, ".claude")

	e, _, err = c.Parse(stop(filepath.Join(c.Env.UserHome, ".claude")))
	g.E(err)
	g.Eq(e.Account, "")
}

func TestClaudeAccounts(t *testing.T) {
	g, c := claude(t, ".claude", ".claude-work", "elsewhere/work")
	home := c.Env.UserHome
	in := func(name string) string { return filepath.Join(home, name) }

	// Not an account: Claude Code never worked in it.
	g.E(os.Mkdir(in(".claude-backup"), 0o755))
	// One account under two names.
	g.E(os.Symlink(in(".claude-work"), in("alias")))

	g.Eq(c.Accounts(), []string{in(".claude"), in(".claude-work")})

	c.Env.ClaudeDir = in("alias")
	c.Env.ClaudeDirs = []string{in("elsewhere/work"), in("missing")}

	g.Eq(c.Accounts(), []string{in(".claude"), in(".claude-work"), in("elsewhere/work")})

	g, c = claude(t)
	g.False(c.Present())
}

func TestClaudeInstallAndRemove(t *testing.T) {
	g, c := claude(t, ".claude", ".claude-work")
	home := c.Env.UserHome

	links := []string{
		filepath.Join(home, ".claude", "skills", "asentry"),
		filepath.Join(home, ".claude-work", "skills", "asentry"),
	}

	// Another skill, and settings, which are none of asentry's business.
	other := filepath.Join(home, ".claude", "skills", "other", "SKILL.md")
	g.E(os.MkdirAll(filepath.Dir(other), 0o755))
	g.E(os.WriteFile(other, []byte("other"), 0o600))

	for range 2 { // the second time changes nothing
		made, err := c.Install()
		g.E(err)
		g.Eq(made, links)
	}

	for _, l := range links {
		to, err := os.Readlink(l)
		g.E(err)
		g.Eq(to, c.Env.Paths.ClaudePlugin())

		b, err := os.ReadFile(filepath.Join(l, "hooks", "hooks.json"))
		g.E(err)
		checkHooks(g, b, []string{"hook", name})
	}

	_, err := os.Stat(filepath.Join(home, ".claude", "settings.json"))
	g.Err(err)

	gone, err := c.Remove()
	g.E(err)
	g.Eq(gone, links)

	for _, p := range append(links, c.Env.Paths.ClaudePlugin()) {
		_, err := os.Lstat(p)
		g.Desc("%s", p).Err(err)
	}

	g.E(os.Stat(other))

	gone, err = c.Remove()
	g.E(err)
	g.Len(gone, 0)
}

func TestClaudePlaces(t *testing.T) {
	g, c := claude(t, ".claude", ".claude-work")

	states := func() []agent.State {
		g.Helper()

		places, err := c.Places()
		g.E(err)
		g.Must().Len(places, 2)
		g.Eq(places[0].Path, filepath.Join(c.Env.UserHome, ".claude", "skills", "asentry"))

		return []agent.State{places[0].State, places[1].State}
	}

	g.Eq(states(), []agent.State{agent.Missing, agent.Missing})

	_, err := c.Install()
	g.E(err)
	g.Eq(states(), []agent.State{agent.SetUp, agent.SetUp})

	g.E(os.Remove(filepath.Join(c.Env.UserHome, ".claude-work", "skills", "asentry")))
	g.Eq(states(), []agent.State{agent.SetUp, agent.Missing})

	c.Env.Exe = moved

	g.Eq(states(), []agent.State{agent.Outdated, agent.Missing})

	g.E(os.RemoveAll(c.Env.Paths.ClaudePlugin())) // the link leads nowhere
	g.Eq(states(), []agent.State{agent.Outdated, agent.Missing})
}

func checkHooks(g got.G, b []byte, args []string) {
	g.Helper()

	var f struct {
		Hooks map[string][]struct {
			Matcher string
			Hooks   []struct {
				Type, Command string
				Args          []string
			}
		}
	}

	g.E(json.Unmarshal(b, &f))

	for _, on := range []string{"Stop", "StopFailure", "Notification", "PreToolUse", "SessionStart", "SessionEnd"} {
		g.Desc("%s", on).Must().Len(f.Hooks[on], 1)

		h := f.Hooks[on][0].Hooks[0]
		g.Desc("%s", on).Eq(h.Type, "command")
		g.Desc("%s", on).Eq(h.Command, exe)
		g.Desc("%s", on).Eq(h.Args, args)
	}

	// Without a matcher these would run on every tool call.
	g.Eq(f.Hooks["PreToolUse"][0].Matcher, "AskUserQuestion|ExitPlanMode")
}

// A home of its own is passed along, as Claude Code's environment may lack it.
func TestClaudeInstallPinsHome(t *testing.T) {
	g, c := claude(t, ".claude")
	c.Env.Paths.IsDefault = false

	made, err := c.Install()
	g.E(err)

	b, err := os.ReadFile(filepath.Join(made[0], "hooks", "hooks.json"))
	g.E(err)
	checkHooks(g, b, []string{"hook", "--home", c.Env.Paths.Home, name})
}

// What the user put where the link goes is theirs.
func TestClaudeInstallKeepsForeign(t *testing.T) {
	g, c := claude(t, ".claude")
	at := filepath.Join(c.Env.UserHome, ".claude", "skills", "asentry")
	skill := filepath.Join(at, "SKILL.md")

	g.E(os.MkdirAll(at, 0o755))
	g.E(os.WriteFile(skill, []byte("mine"), 0o600))

	_, err := c.Install()
	g.Err(err)
	g.Has(err.Error(), at)

	gone, err := c.Remove()
	g.E(err)
	g.Len(gone, 0)
	g.E(os.Stat(skill))
}

// A link left by a home since deleted, and a copy made where links can't be, are
// asentry's to replace.
func TestClaudeInstallReplacesOld(t *testing.T) {
	g, c := claude(t, ".claude", ".claude-work")

	stale := filepath.Join(c.Env.UserHome, ".claude", "skills", "asentry")
	g.E(os.MkdirAll(filepath.Dir(stale), 0o755))
	g.E(os.Symlink(filepath.Join(c.Env.UserHome, "deleted"), stale))

	manifest := filepath.Join(c.Env.UserHome, ".claude-work", "skills", "asentry", ".claude-plugin", "plugin.json")
	g.E(os.MkdirAll(filepath.Dir(manifest), 0o755))
	g.E(os.WriteFile(manifest, []byte(`{"name": "asentry"}`), 0o600))

	made, err := c.Install()
	g.E(err)

	for _, l := range made {
		to, err := os.Readlink(l)
		g.E(err)
		g.Eq(to, c.Env.Paths.ClaudePlugin())
	}
}
