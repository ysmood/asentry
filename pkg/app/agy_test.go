package app_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
)

const agy = "agy"

// agyStop is what agy tells of a turn that ended well.
func agyStop() map[string]any {
	return map[string]any{"hookEventName": "Stop", "terminationReason": "NO_TOOL_CALL"}
}

func TestAgy(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())

	data := filepath.Join(e.home, ".gemini", "antigravity-cli")
	plugin := filepath.Join(e.home, ".gemini", "config", "plugins", "asentry")
	e.E(os.MkdirAll(data, 0o755))

	e.Has(e.must("", "setup"), "Set up agy: "+plugin)

	transcript := filepath.Join(data, "transcript.jsonl")
	e.E(os.WriteFile(transcript, []byte(`{"type":"PLANNER_RESPONSE","content":"All tests pass."}`+"\n"), 0o600))

	p := agyStop()
	p["conversationId"], p["cwd"], p["transcriptPath"] = "c1", project, transcript
	e.hookOf(agy, p)

	m := e.next()
	e.Eq(m.Subject, "[app] Antigravity CLI #c1")
	e.Has(m.Text, "All tests pass.\n")
	e.Has(m.Text, "-- \n/repos/app · Antigravity CLI · ")

	e.Has(e.must("", "remove"), "Removed agy: "+plugin)
}

// The name agy gave a session is in a file beside the session, a moment after its
// first prompt.
func TestAgyTitle(t *testing.T) {
	e := setup(t)
	c := config.Default()
	c.Events = append(c.Events, event.Start)
	e.configure(c)

	data := filepath.Join(e.home, ".gemini", "antigravity-cli")

	report := func(session, name string, payload map[string]any) string {
		transcript := filepath.Join(data, "brain", session, ".system_generated", "logs", "transcript_full.jsonl")
		e.E(os.MkdirAll(filepath.Dir(transcript), 0o755))
		e.E(os.WriteFile(transcript, []byte(`{"type":"USER_INPUT","content":"Please fix it"}`+"\n"), 0o600))

		payload["conversationId"], payload["cwd"], payload["transcriptPath"] = session, project, transcript
		e.hookOf(agy, payload)

		if name != "" {
			file := filepath.Join(data, "annotations", session+".pbtxt")
			e.E(os.MkdirAll(filepath.Dir(file), 0o755))
			e.E(os.WriteFile(file, []byte(`title:"`+name+`"`), 0o600))
		}

		return e.next().Subject
	}

	start := map[string]any{"hookEventName": "SessionStart", "lastUserInput": "Please fix it"}

	// It is waited for, as it comes after the session starts.
	e.Eq(report("c1", login, start), "[app] Fix the login #c1")
	e.Eq(report("c1", "Renamed", agyStop()), "[app] Fix the login #c1")
	e.Eq(report("c2", "Renamed", agyStop()), "[app] Renamed #c2")

	// With an agy in the background for Remote Control, it can be opened in a browser.
	log := filepath.Join(data, "log", "cli.log")
	e.E(os.MkdirAll(filepath.Dir(log), 0o755))
	e.E(os.MkdirAll(filepath.Join(data, "daemon"), 0o755))
	e.E(os.WriteFile(log, []byte("I1219 04:02:43.9 339 x.go:1] [remote-control-0a1b2c3d-v2] Starting\n"), 0o600))
	e.E(os.WriteFile(filepath.Join(data, "daemon", "cli-server.json"),
		[]byte(e.ToJSONString(map[string]any{"pid": os.Getpid(), "mode": "remote-control", "logFile": log})), 0o600))

	p := agyStop()
	p["conversationId"], p["cwd"] = "c2", project
	p["transcriptPath"] = filepath.Join(data, "brain", "c2", ".system_generated", "logs", "transcript_full.jsonl")
	e.hookOf(agy, p)
	e.Has(e.next().Text, "Open the session: https://antigravity.google.com/r/0a1b2c3d-v2?p=c%2Fc2\n\n-- \n")

	// One that is run with --print gets none.
	e.Eq(report("c3", "", agyStop()), "[app] Please fix it #c3")
}
