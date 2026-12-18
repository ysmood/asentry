package agent_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ysmood/asentry/pkg/agent"
	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/got"
)

// agy is a user who has Antigravity CLI.
func agy(t *testing.T) (got.G, *agent.Agy, string) {
	t.Helper()

	g := got.T(t)
	home := t.TempDir()
	g.E(os.MkdirAll(filepath.Join(home, ".gemini", "antigravity-cli"), 0o755))

	return g, &agent.Agy{Env: agent.Env{
		Paths:    config.Paths{Home: filepath.Join(home, ".config", "asentry"), IsDefault: true},
		UserHome: home,
		Exe:      exe,
	}}, filepath.Join(home, ".gemini", "config", "plugins", "asentry")
}

func TestAgyParse(t *testing.T) {
	g, a, _ := agy(t)

	// As agy 1.5.32 writes it, with an earlier turn, and tools used in this one.
	transcript := filepath.Join(a.Env.UserHome, ".gemini", "antigravity-cli", "transcript_full.jsonl")
	g.E(os.WriteFile(transcript, []byte(`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","content":"hi"}
{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"Hello."}
{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","content":"test it"}
{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"All tests pass."}
{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE"}
{"step_ind`), 0o600))

	for _, tc := range []struct {
		payload string
		want    event.Event
	}{
		{`{"hookEventName": "Stop", "terminationReason": "NO_TOOL_CALL", "error": "", "conversationId": "c1",
			"rootConversationId": "c1", "cwd": "/w", "transcriptPath": "TRANSCRIPT"}`,
			event.Event{Kind: event.Done, Session: "c1", Dir: "/w", Text: "All tests pass."}},
		{`{"hookEventName": "Stop", "terminationReason": "NO_TOOL_CALL"}`,
			event.Event{Kind: event.Done}},
		{`{"hookEventName": "Stop", "terminationReason": "ERROR", "error": "quota exceeded"}`,
			event.Event{Kind: event.Failed, Error: "error", Detail: "quota exceeded"}},
		{`{"hookEventName": "Stop", "terminationReason": "MAX_INVOCATIONS"}`,
			event.Event{Kind: event.Failed, Error: "max_invocations"}},
		{`{"hookEventName": "PreToolUse", "toolCall": {"name": "ask_question", "args": {"questions": [
			{"is_multi_select": false, "options": ["Tea", "Coffee"], "question": "Tea or coffee?"}]}}}`,
			event.Event{Kind: event.Question, Text: "**Tea or coffee?**\n- Tea\n- Coffee"}},
		{`{"hookEventName": "SessionStart"}`, event.Event{Kind: event.Start}},
		{`{"hookEventName": "SessionStart", "lastUserInput": "Fix the login\nIt fails."}`,
			event.Event{Kind: event.Start, SessionName: "Fix the login"}},
	} {
		e, ok, err := a.Parse([]byte(strings.ReplaceAll(tc.payload, "TRANSCRIPT", transcript)))
		g.Desc("%s", tc.payload).E(err)
		g.Desc("%s", tc.payload).True(ok)

		e.Stats, e.Transcript = nil, "" // see stats_test.go
		tc.want.Agent = a.Name()
		g.Desc("%s", tc.payload).Eq(e, tc.want)
	}

	for _, payload := range []string{
		`{"hookEventName": "Stop", "terminationReason": "USER_CANCELED"}`,
		`{"hookEventName": "Stop", "conversationId": "sub", "rootConversationId": "c1"}`,
		`{"hookEventName": "SessionStart", "conversationId": "sub", "rootConversationId": "c1"}`,
		`{"hookEventName": "Stop", "transcriptPath": "/home/u/.gemini/antigravity/brain/c1/transcript.jsonl"}`,
		`{"hookEventName": "Stop", "transcriptPath": "/home/u/.gemini/antigravity-ide/brain/c1/transcript.jsonl"}`,
		`{"hookEventName": "PreToolUse", "toolCall": {"name": "run_command"}}`,
	} {
		_, ok, err := a.Parse([]byte(payload))
		g.Desc("%s", payload).E(err)
		g.Desc("%s", payload).False(ok)
	}
}

func TestAgyInstallAndRemove(t *testing.T) {
	g, a, dir := agy(t)
	g.True(a.Present())

	state := func() agent.State {
		places, err := a.Places()
		g.E(err)
		g.Eq(places[0].Path, dir)

		return places[0].State
	}

	g.Eq(state(), agent.Missing)

	for range 2 {
		made, err := a.Install()
		g.E(err)
		g.Eq(made, []string{dir})
	}

	g.Eq(state(), agent.SetUp)

	hooks := g.Read(filepath.Join(dir, "hooks.json")).String()
	g.Has(hooks, `'/bin dir/asentry' hook agy`)
	g.Has(hooks, `"matcher": "ask_question"`) // else it runs on every tool call

	a.Env.Exe = moved

	g.Eq(state(), agent.Outdated)

	gone, err := a.Remove()
	g.E(err)
	g.Eq(gone, []string{dir})

	_, err = os.Stat(dir)
	g.Err(err)

	gone, err = a.Remove()
	g.E(err)
	g.Len(gone, 0)
}

// What the user put where the plugin goes is theirs.
func TestAgyInstallKeepsForeign(t *testing.T) {
	g, a, dir := agy(t)
	manifest := filepath.Join(dir, "plugin.json")

	g.E(os.MkdirAll(dir, 0o755))
	g.E(os.WriteFile(manifest, []byte(`{"name": "mine"}`), 0o600))

	_, err := a.Install()
	g.Err(err)

	gone, err := a.Remove()
	g.E(err)
	g.Len(gone, 0)
	g.Eq(g.Read(manifest).String(), `{"name": "mine"}`)
}
