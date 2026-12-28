package agent_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ysmood/asentry/pkg/event"
)

// Claude Code notes the name the user gave a session in a file too, and at times
// only there.
func TestClaudeTitleFile(t *testing.T) {
	g, c := claude(t, ".claude")

	const (
		prompt = `{"type":"user","message":{"content":"Fix the login"}}` + "\n"
		custom = `{"type":"custom-title","customTitle":"mine"}` + "\n"
	)

	project := filepath.Join(c.Env.UserHome, ".claude", "projects", "-repos-app")
	beside := filepath.Join(project, "s1.jsonl")
	// Where that of a session started from the app can be.
	deeper := filepath.Join(project, "s1", "remote-control", "s1.jsonl")

	g.E(os.MkdirAll(filepath.Dir(deeper), 0o755))

	check := func(transcript, lines, want string) {
		g.Helper()

		g.E(os.WriteFile(transcript, []byte(lines), 0o600))

		e := event.Event{Transcript: transcript, Time: at(g, "12:00:00"), Stats: &event.Stats{}}
		g.E(c.Measure(&e))
		g.Eq(e.SessionName, want)
	}

	note := func(content string) {
		g.E(os.WriteFile(filepath.Join(project, "s1", "custom-title.json"), []byte(content), 0o600))
	}

	check(beside, prompt, login)
	check(deeper, prompt, login)

	// As Claude Code 2.1.358 writes it.
	note(`{"customTitle":"Login page","by":"remote","at":"2026-12-17T10:00:00.000Z"}`)
	check(beside, prompt, "Login page")
	check(deeper, prompt, "Login page")
	check(beside, prompt+custom, "Login page")

	// Another session's isn't this one's.
	check(filepath.Join(project, "s2.jsonl"), prompt, login)

	// One that tells no name leaves it to the transcript.
	note(`{"customTitle":""}`)
	check(beside, prompt+custom, "mine")
	note(`not JSON`)
	check(beside, prompt+custom, "mine")
	check(beside, prompt, login)
}
