package agent_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ysmood/asentry/pkg/agent"
	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/got"
)

// openCode is a user who has OpenCode, with path being where the plugin goes.
func openCode(t *testing.T) (g got.G, o *agent.OpenCode, path string) {
	t.Helper()

	dir := t.TempDir()

	return got.T(t), &agent.OpenCode{Env: agent.Env{
		Paths:       config.Paths{Home: filepath.Join(dir, ".config", "asentry"), IsDefault: true},
		Exe:         exe,
		OpenCodeDir: dir,
	}}, filepath.Join(dir, "plugins", "asentry.js")
}

func TestOpenCodeParse(t *testing.T) {
	g, o, _ := openCode(t)

	for _, tc := range []struct {
		payload string
		want    event.Event
	}{
		{`{"type": "session.execution.succeeded", "data": {"sessionID": "s1"}, "directory": "/w", "text": "Done."}`,
			event.Event{Kind: event.Done, Session: "s1", Dir: "/w", Text: "Done."}},
		{`{"type": "session.execution.failed", "data": {"sessionID": "s1", "error": {"type": "provider.invalid-request",
			"message": "bad", "status": 400}}, "text": "half an answer"}`,
			event.Event{Kind: event.Failed, Session: "s1", Error: "provider.invalid-request", Detail: "bad"}},
		{`{"type": "permission.asked", "data": {"id": "p1", "sessionID": "s1", "action": "shell", "resources": ["ls", "pwd"]},
			"parentID": "s0"}`,
			event.Event{Kind: event.Permission, Session: "s1", Text: "OpenCode wants to use shell\n```\nls\npwd\n```"}},
		{`{"type": "permission.asked", "data": {"action": "edit", "resources": [], "message": "May I?"}}`,
			event.Event{Kind: event.Permission, Text: "**May I?**"}},
		{`{"type": "form.created", "data": {"form": {"id": "f1", "sessionID": "s1", "title": "Questions", "fields": [
			{"key": "q0", "title": "Pick", "description": "Which one?", "type": "string",
				"options": [{"value": "A", "label": "A", "description": "first"}, {"value": "B", "label": "B"}]},
			{"key": "q1", "title": "Name"}]}}}`,
			event.Event{Kind: event.Question, Session: "s1", Text: "**Which one?**\n- A: first\n- B\n\n**Name**"}},
		{`{"type": "form.created", "data": {"form": {"title": "Sign in"}}}`,
			event.Event{Kind: event.Question, Text: "Sign in"}},
		{`{"type": "session.created", "data": {"sessionID": "s1"}}`, event.Event{Kind: event.Start, Session: "s1"}},
	} {
		e, ok, err := o.Parse([]byte(tc.payload))
		g.Desc("%s", tc.payload).E(err)
		g.Desc("%s", tc.payload).True(ok)

		e.Stats, e.Transcript = nil, "" // see stats_test.go
		tc.want.Agent = o.Name()
		g.Desc("%s", tc.payload).Eq(e, tc.want)
	}

	// What a subagent does is its parent's to deal with.
	for _, payload := range []string{
		`{"type": "session.execution.succeeded", "parentID": "s0"}`,
		`{"type": "session.execution.failed", "parentID": "s0"}`,
		`{"type": "session.created", "parentID": "s0"}`,
		`{"type": "something.new"}`,
	} {
		_, ok, err := o.Parse([]byte(payload))
		g.Desc("%s", payload).E(err)
		g.Desc("%s", payload).False(ok)
	}
}

func TestOpenCodeInstallAndRemove(t *testing.T) {
	g, o, path := openCode(t)

	state := func() agent.State {
		places, err := o.Places()
		g.E(err)
		g.Eq(places[0].Path, path)

		return places[0].State
	}

	g.Eq(state(), agent.Missing)

	for range 2 {
		made, err := o.Install()
		g.E(err)
		g.Eq(made, []string{path})
	}

	g.Eq(state(), agent.SetUp)

	g.Has(g.Read(path).String(), "\nconst command = [\"/bin dir/asentry\",\"hook\",\"opencode\"]\n")

	o.Env.Exe = moved

	g.Eq(state(), agent.Outdated)

	gone, err := o.Remove()
	g.E(err)
	g.Eq(gone, []string{path})

	gone, err = o.Remove()
	g.E(err)
	g.Len(gone, 0)
}

// What the user put where the plugin goes is theirs.
func TestOpenCodeInstallKeepsForeign(t *testing.T) {
	g, o, path := openCode(t)

	g.E(os.MkdirAll(filepath.Dir(path), 0o755))
	g.E(os.WriteFile(path, []byte("// mine"), 0o600))

	_, err := o.Install()
	g.Err(err)

	gone, err := o.Remove()
	g.E(err)
	g.Len(gone, 0)
	g.Eq(g.Read(path).String(), "// mine")
}

// The plugin itself, run under Node.js as OpenCode runs it (see the harness).
func TestOpenCodePlugin(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs Node.js")
	}

	g, o, path := openCode(t)
	dir := filepath.Dir(path)
	log := filepath.Join(dir, "log")

	// What stands in for asentry. It writes each line at once, as two may run at a
	// time.
	o.Env.Exe = filepath.Join(dir, "record.sh")
	g.E(os.MkdirAll(dir, 0o755))

	script := "#!/bin/sh\nprintf '%s\\n' \"$(cat)\" >>'" + log + "'\n"
	g.E(os.WriteFile(o.Env.Exe, []byte(script), 0o700)) //nolint:gosec // it is run

	_, err = o.Install()
	g.E(err)
	g.E(os.Rename(path, filepath.Join(dir, "asentry.mjs")))
	g.E(os.WriteFile(filepath.Join(dir, "harness.mjs"), g.Read("testdata/opencode_harness.mjs").Bytes(), 0o600))

	out, err := exec.Command(node, filepath.Join(dir, "harness.mjs")).CombinedOutput()
	g.Desc("%s", out).E(err)

	// The directories OpenCode has open.
	const one, two = "/one", "/two"

	const succeeded = "session.execution.succeeded"

	type report struct{ Type, Directory, ParentID, Title, Text string }

	var reports []report

	for l := range strings.Lines(g.Read(log).String()) {
		var r report

		g.E(json.Unmarshal([]byte(l), &r))
		reports = append(reports, r)
	}

	const renamed = "session.renamed"

	g.Len(reports, 8)

	// What the turn took goes with it, and what the session had before.
	for l := range strings.Lines(g.Read(log).String()) {
		if strings.Contains(l, "from one") {
			g.Has(l, `"turn":{"started":1010,"steps":[{"tokens":{"input":2},"cost":1}],"model":{"id":"m1"},"until":1100}`)
			g.Has(l, `"before":{"tokens":{"input":7},"cost":5,"model":{"id":"m0"}}`)
		}
	}

	// The copies report on their own, so which of the two comes first varies.
	slices.SortStableFunc(reports[:3], func(a, b report) int { return strings.Compare(a.Directory, b.Directory) })

	g.Eq(reports, []report{
		{renamed, one, "", "renamed", ""},
		{succeeded, one, "", "renamed", "from one"},
		{succeeded, two, "", "second", "from two"},
		{renamed, two, "", "late", ""},
		{"session.execution.failed", one, "", "", ""},
		{succeeded, one, "one", "", ""},
		{"permission.asked", two, "", "second", ""},
		{"form.created", two, "", "", ""},
	})
}
