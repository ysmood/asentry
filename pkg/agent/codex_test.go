package agent_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ysmood/asentry/pkg/agent"
	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/got"
)

// codex is a user who has Codex, and wants to hear of the given kinds.
func codex(t *testing.T, kinds ...event.Kind) (got.G, *agent.Codex, string) {
	t.Helper()

	g := got.T(t)
	home := t.TempDir()
	g.E(os.Mkdir(filepath.Join(home, ".codex"), 0o755))

	return g, &agent.Codex{Env: agent.Env{
		Paths:    config.Paths{Home: filepath.Join(home, ".config", "asentry"), IsDefault: true},
		UserHome: home,
		Exe:      exe,
		Selects:  func(_ string, k event.Kind) bool { return slices.Contains(kinds, k) },
	}}, filepath.Join(home, ".codex", "hooks.json")
}

func TestCodexParse(t *testing.T) {
	g, c, _ := codex(t)

	for _, tc := range []struct {
		payload string
		want    event.Event
	}{
		{`{"hook_event_name": "Stop", "last_assistant_message": "Done.", "session_id": "s", "cwd": "/w"}`,
			event.Event{Kind: event.Done, Text: "Done.", Session: "s", Dir: "/w"}},
		{`{"hook_event_name": "Stop", "last_assistant_message": null}`,
			event.Event{Kind: event.Done}},
		{`{"hook_event_name": "PermissionRequest", "tool_name": "Bash",
			"tool_input": {"command": "echo hi", "description": "May I?"}}`,
			event.Event{Kind: event.Permission, Text: "**May I?**\n```\necho hi\n```"}},
		{`{"hook_event_name": "PermissionRequest", "tool_name": "web", "tool_input": []}`,
			event.Event{Kind: event.Permission, Text: "Codex wants to use web"}},
		{`{"hook_event_name": "PreToolUse", "tool_name": "request_user_input", "tool_input": {"questions": [
			{"id": "q1", "header": "Pick", "question": "Which one?", "options": [{"label": "A", "description": "first"}]}]}}`,
			event.Event{Kind: event.Question, Text: "**Which one?**\n- A: first"}},
		{`{"hook_event_name": "PostModelRequest", "status": "failed", "error": "high demand"}`,
			event.Event{Kind: event.Failed, Detail: "high demand"}},
		{`{"hook_event_name": "SessionStart", "source": "startup"}`, event.Event{Kind: event.Start}},
		{`{"hook_event_name": "SessionEnd", "reason": "other"}`, event.Event{Kind: event.End}},
	} {
		e, ok, err := c.Parse([]byte(tc.payload))
		g.Desc("%s", tc.payload).E(err)
		g.Desc("%s", tc.payload).True(ok)

		e.Stats, e.Transcript = nil, "" // see stats_test.go
		tc.want.Agent = c.Name()
		g.Desc("%s", tc.payload).Eq(e, tc.want)
	}

	for _, payload := range []string{
		`{"hook_event_name": "PostModelRequest", "status": "completed"}`,
		`{"hook_event_name": "PostModelRequest", "status": "failed", "agent_id": "a1"}`,
		`{"hook_event_name": "PreToolUse", "tool_name": "Bash"}`,
		`{"hook_event_name": "SessionStart", "source": "compact"}`,
		`{"hook_event_name": "Interrupt"}`,
	} {
		_, ok, err := c.Parse([]byte(payload))
		g.Desc("%s", payload).E(err)
		g.Desc("%s", payload).False(ok)
	}
}

func TestCodexAttempt(t *testing.T) {
	g, c, _ := codex(t)

	a, ok := c.Attempt([]byte(`{"hook_event_name": "PostModelRequest", "status": "failed", "turn_id": "t1",
		"transcript_path": "/r.jsonl"}`))
	g.True(ok)
	g.Eq(a, agent.Attempt{Turn: "t1", Transcript: "/r.jsonl", Failed: true})

	a, ok = c.Attempt([]byte(`{"hook_event_name": "PostModelRequest", "status": "completed", "turn_id": "t1"}`))
	g.True(ok)
	g.False(a.Failed)

	_, ok = c.Attempt([]byte(`{"hook_event_name": "Stop", "turn_id": "t1"}`))
	g.False(ok)
}

func TestCodexEnded(t *testing.T) {
	const (
		started  = `{"type": "event_msg", "payload": {"type": "task_started", "turn_id": "t1"}}`
		other    = `{"type": "event_msg", "payload": {"type": "task_complete", "turn_id": "t0", "error": {"message": "x"}}}`
		quoted   = `{"type": "response_item", "payload": {"type": "task_complete", "turn_id": "t1"}}`
		complete = `{"type": "event_msg", "payload": {"type": "task_complete", "turn_id": "t1", "last_agent_message": "ok"}}`
		aborted  = `{"type": "event_msg", "payload": {"type": "turn_aborted", "turn_id": "t1", "reason": "interrupted"}}`
		failure  = `{"type": "event_msg", "payload": {"type": "task_complete", "turn_id": "t1",
			"error": {"message": "high demand", "codex_error_info": "internal_server_error"}}}`
	)

	g, c, _ := codex(t)
	path := filepath.Join(t.TempDir(), "rollout.jsonl")

	check := func(ended, failed bool, lines ...string) event.Event {
		g.Helper()

		for i, l := range lines {
			lines[i] = strings.Join(strings.Fields(l), " ")
		}

		g.E(os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600))

		var e event.Event

		gotEnded, gotFailed, err := c.Ended(agent.Attempt{Turn: "t1", Transcript: path}, &e)
		g.E(err)
		g.Desc("%v", lines).Eq(gotEnded, ended)
		g.Desc("%v", lines).Eq(gotFailed, failed)

		return e
	}

	check(false, false, other, started, quoted)
	check(false, false, started, failure[:60]) // still being written
	check(true, false, started, complete)
	check(true, false, started, aborted)

	e := check(true, true, started, failure)
	g.Eq(e.Error, "internal_server_error")
	g.Eq(e.Detail, "high demand")

	// Only the end of a long transcript is read.
	check(true, true, strings.Repeat("x", 2<<20), failure)

	_, _, err := c.Ended(agent.Attempt{Turn: "t1", Transcript: path + "missing"}, &e)
	g.Err(err)

	// A session that isn't recorded leaves only the attempt to go by.
	_, failed, err := c.Ended(agent.Attempt{Turn: "t1"}, &e)
	g.E(err)
	g.True(failed)
}

func TestCodexInstall(t *testing.T) {
	g, c, path := codex(t, event.Done, event.Question, event.End, event.Idle)

	made, err := c.Install()
	g.E(err)
	g.Eq(made, []string{path})

	want := `{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "^request_user_input$",
        "hooks": [
          {
            "type": "command",
            "command": "'/bin dir/asentry' hook codex",
            "timeout": 10
          }
        ]
      }
    ],
    "SessionEnd": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "'/bin dir/asentry' hook codex",
            "timeout": 3
          }
        ]
      }
    ],
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "'/bin dir/asentry' hook codex",
            "timeout": 10
          }
        ]
      }
    ]
  }
}
`
	g.Eq(g.Read(path).String(), want)

	// Hooks the selected events don't take anymore go, as each has to be approved.
	c.Env.Selects = func(_ string, k event.Kind) bool { return k == event.Done }

	_, err = c.Install()
	g.E(err)
	g.False(strings.Contains(g.Read(path).String(), "PreToolUse"))

	gone, err := c.Remove()
	g.E(err)
	g.Eq(gone, []string{path})

	_, err = os.Stat(path)
	g.Err(err) // it had nothing else in it

	gone, err = c.Remove()
	g.E(err)
	g.Len(gone, 0)
}

func TestCodexPlaces(t *testing.T) {
	g, c, path := codex(t, event.Done, event.Question)

	state := func() agent.State {
		g.Helper()

		places, err := c.Places()
		g.E(err)
		g.Must().Len(places, 1)
		g.Eq(places[0].Path, path)

		return places[0].State
	}

	g.Eq(state(), agent.Missing)

	// asentry's hook for Stop is the second there.
	g.E(os.WriteFile(path, []byte(`{"hooks": {"Stop": [{"hooks": []}]}}`), 0o600))
	g.Eq(state(), agent.Missing)

	_, err := c.Install()
	g.E(err)
	g.Eq(state(), agent.Unapproved)

	approve := func(hooks ...string) {
		toml := "model = \"x\"\n"

		var tomlSb241 strings.Builder
		for _, h := range hooks {
			tomlSb241.WriteString("\n[hooks.state.\"" + path + ":" + h + "\"]\ntrusted_hash = \"sha256:0\"\n")
		}

		toml += tomlSb241.String()

		g.E(os.WriteFile(filepath.Join(filepath.Dir(path), "config.toml"), []byte(toml), 0o600))
	}

	approve("stop:0:0", "pre_tool_use:0:0")
	g.Eq(state(), agent.Unapproved)

	approve("stop:1:0", "pre_tool_use:0:0")
	g.Eq(state(), agent.SetUp)

	// Events selected since take other hooks.
	c.Env.Selects = func(_ string, k event.Kind) bool { return k == event.Done }

	g.Eq(state(), agent.Outdated)

	c.Env.Selects = func(string, event.Kind) bool { return false }

	g.Eq(state(), agent.Outdated)

	_, err = c.Install()
	g.E(err)
	g.Eq(state(), agent.SetUp) // there is nothing to set up

	g.E(os.WriteFile(path, []byte(`{`), 0o600))

	_, err = c.Places()
	g.Err(err)
}

func TestCodexInstallPinsHome(t *testing.T) {
	g, c, path := codex(t, event.Done)
	c.Env.Paths = config.Paths{Home: "/it's here"}

	_, err := c.Install()
	g.E(err)

	var f struct {
		Hooks map[string][]struct{ Hooks []struct{ Command string } }
	}

	g.E(json.Unmarshal(g.Read(path).Bytes(), &f))
	g.Eq(f.Hooks["Stop"][0].Hooks[0].Command, `'/bin dir/asentry' hook --home '/it'\''s here' codex`)
}

// Others' hooks stay as they are, and where they are: Codex knows the ones the
// user approved by their place.
func TestCodexInstallAmongOthers(t *testing.T) {
	const others = `{
  "z": 1,
  "hooks": {
    "Stop": [
      {"hooks": [{"type": "command", "command": "a && b > c", "new": true}]},
      {"hooks": [{"type": "command", "command": "other"}]}
    ],
    "Interrupt": [{"hooks": []}]
  },
  "a": {"y": 1, "b": 2}
}`

	g, c, path := codex(t, event.Done)

	// The file itself is kept elsewhere, as with dotfiles.
	target := filepath.Join(t.TempDir(), "codex-hooks.json")
	g.E(os.WriteFile(target, []byte(others), 0o640))
	g.E(os.Symlink(target, path))

	_, err := c.Install()
	g.E(err)

	installed := g.Read(path).String()
	g.Has(installed, "a && b > c")
	g.Has(installed, "asentry")
	g.Lt(strings.Index(installed, `"other"`), strings.Index(installed, "asentry"))
	g.Lt(strings.Index(installed, `"z"`), strings.Index(installed, `"hooks"`))
	g.Lt(strings.Index(installed, `"y"`), strings.Index(installed, `"b"`))

	g.Eq(g.Read(filepath.Join(c.Env.Paths.Backups(), "codex-hooks.json")).String(), others)

	fi, err := os.Lstat(path)
	g.E(err)
	g.True(fi.Mode()&os.ModeSymlink != 0)

	fi, err = os.Stat(target)
	g.E(err)
	g.Eq(fi.Mode().Perm(), os.FileMode(0o640))

	// Again, with asentry elsewhere: its hook is replaced, not added.
	c.Env.Exe = "/new/asentry"

	_, err = c.Install()
	g.E(err)

	installed = g.Read(path).String()
	g.Eq(strings.Count(installed, "asentry"), 1)
	g.Has(installed, "/new/asentry hook codex")

	_, err = c.Remove()
	g.E(err)
	g.Eq(compact(g, g.Read(path).String()), compact(g, others))

	// Without hooks of asentry's, the file isn't touched at all.
	before := g.Read(path).String()
	gone, err := c.Remove()
	g.E(err)
	g.Len(gone, 0)
	g.Eq(g.Read(path).String(), before)
}

func compact(g got.G, s string) string {
	b, err := json.Marshal(json.RawMessage(s))
	g.E(err)

	return string(b)
}

// A file asentry can't read is left for the user to fix.
func TestCodexInstallBrokenFile(t *testing.T) {
	g, c, path := codex(t, event.Done)

	for _, broken := range []string{`{"hooks": `, `[]`, `{"hooks": []}`, `{"hooks": {"Stop": {}}}`} {
		g.E(os.WriteFile(path, []byte(broken), 0o600))

		_, err := c.Install()
		g.Desc("%s", broken).Err(err)
		g.Desc("%s", broken).Eq(g.Read(path).String(), broken)
	}
}

func TestCodexHome(t *testing.T) {
	g, c, _ := codex(t, event.Done)
	g.True(c.Present())

	c.Env.CodexHome = filepath.Join(c.Env.UserHome, "elsewhere")
	g.False(c.Present())

	g.E(os.Mkdir(c.Env.CodexHome, 0o755))

	made, err := c.Install()
	g.E(err)
	g.Eq(made, []string{filepath.Join(c.Env.CodexHome, "hooks.json")})
}
