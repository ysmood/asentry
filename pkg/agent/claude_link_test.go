package agent_test

import (
	"os"
	"path/filepath"
	"testing"
)

// A session that is at claude.ai too can be opened there.
func TestClaudeLink(t *testing.T) {
	g, c := claude(t, ".claude")

	config := filepath.Join(c.Env.UserHome, ".claude")
	transcript := filepath.Join(config, "projects", "-repos-app", "s1.jsonl")

	link := func() string {
		e, _, err := c.Parse([]byte(
			`{"hook_event_name": "Stop", "session_id": "s1", "transcript_path": "` + transcript + `"}`))
		g.E(err)

		return e.Link
	}

	g.Eq(link(), "")

	// As Claude Code tells the hooks of a session with Remote Control on, and of
	// one in the cloud, which it calls otherwise than its address does.
	for id, want := range map[string]string{
		"session_01AbCdEf":    "https://claude.ai/code/session_01AbCdEf",
		"cse_01AbCdEf":        "https://claude.ai/code/session_01AbCdEf",
		"session_01/../../x":  "",
		"session_":            "",
		"01AbCdEf":            "",
		"session_01?x=1#frag": "",
	} {
		c.Env.ClaudeWeb = id
		g.Desc("%s", id).Eq(link(), want)
	}

	// It doesn't tell those of a session started from its app, but keeps a note of
	// each session that runs, as Claude Code 2.1.352 writes it.
	c.Env.ClaudeWeb = ""

	note := func(pid, content string) {
		g.E(os.MkdirAll(filepath.Join(config, "sessions"), 0o755))
		g.E(os.WriteFile(filepath.Join(config, "sessions", pid+".json"), []byte(content), 0o600))
	}

	note("100", `{"pid": 100, "sessionId": "s2", "cwd": "/repos/web", "bridgeSessionId": "session_01Other"}`)
	note("200", `{"pid": 200, "sessionId": "s1", "cwd": "/repos/app", "kind": "interactive"}`)
	note("300", `not JSON`)
	g.Eq(link(), "") // it isn't connected

	note("200", `{"pid": 200, "sessionId": "s1", "cwd": "/repos/app", "bridgeSessionId": "session_01XyZ"}`)
	g.Eq(link(), "https://claude.ai/code/session_01XyZ")

	// Wherever the transcript is said to be: in the directory, deeper in it, or
	// nowhere.
	for _, path := range []string{
		filepath.Join(config, "projects", "-repos-app", "s1", "remote-control", "s1.jsonl"),
		filepath.Join(c.Env.UserHome, "elsewhere", "s1.jsonl"),
		"",
	} {
		transcript = path
		g.Desc("%s", path).Eq(link(), "https://claude.ai/code/session_01XyZ")
	}

	// What Claude Code tells a hook comes first, if it makes sense.
	c.Env.ClaudeWeb = "session_01Told"

	g.Eq(link(), "https://claude.ai/code/session_01Told")

	c.Env.ClaudeWeb = "true"

	g.Eq(link(), "https://claude.ai/code/session_01XyZ")

	note("200", `{"pid": 200, "sessionId": "s1", "bridgeSessionId": "https://evil.example/"}`)
	g.Eq(link(), "")
}
