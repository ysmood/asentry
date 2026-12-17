package app_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
)

const codex = "codex"

func TestCodexSetup(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())

	_, code := e.run("", "setup", codex)
	e.Eq(code, 1) // there is no Codex yet

	dir := filepath.Join(e.home, ".codex")
	hooks := filepath.Join(dir, "hooks.json")
	e.E(os.Mkdir(dir, 0o755))

	out := e.must("", "setup")
	e.Has(out, "Set up codex: "+hooks)
	e.Has(out, "type /hooks")
	e.Has(out, "Set up claude: ")

	for _, name := range []string{"Stop", "PostModelRequest", "PermissionRequest", "PreToolUse"} {
		e.Has(e.Read(hooks).String(), `"`+name+`"`)
	}

	out = e.must("", "remove", codex)
	e.Has(out, "Removed codex: "+hooks)
	e.Has(out, "[hooks.state")

	_, err := os.Stat(hooks)
	e.Err(err)
}

// attempt is what Codex passes its hook after an attempt of a turn, whose
// transcript is at path.
func attempt(status, path string) map[string]any {
	return on("PostModelRequest", map[string]any{
		"turn_id": "t1", "transcript_path": path, "status": status, "error": "high demand",
	})
}

// Codex tells of every failed attempt, but the turn failed only if its
// transcript says so in the end.
func TestCodexFailedTurn(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())

	path := filepath.Join(e.home, "rollout.jsonl")
	e.E(os.WriteFile(path, []byte(`{"type":"event_msg","payload":{"type":"task_started","turn_id":"t1"}}`+"\n"), 0o600))

	e.hookOf(codex, attempt("failed", path))
	e.hookOf(codex, attempt("failed", path))
	e.quiet()

	e.E(os.WriteFile(path, []byte(`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t1",`+
		`"error":{"message":"high demand","codex_error_info":"internal_server_error"}}}`+"\n"), 0o600))

	m := e.next()
	e.Eq(m.Subject, "[app] Codex #s1")
	e.Has(m.Text, "Error: internal_server_error\nDetails: high demand\n")

	// The last attempt, reported late, isn't another failure.
	e.hookOf(codex, attempt("failed", path))
	e.quiet()
}

func TestCodexRecoveredTurn(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())

	path := filepath.Join(e.home, "rollout.jsonl")
	e.E(os.WriteFile(path, nil, 0o600))

	e.hookOf(codex, attempt("failed", path))
	e.hookOf(codex, attempt("completed", path))
	e.hookOf(codex, stop("Done after all."))

	e.Has(e.next().Text, "Done after all.\n")
	e.quiet()
}

func TestCodexFailedNotSelected(t *testing.T) {
	e := setup(t)

	c := config.Default()
	c.Agents = map[string]config.Agent{codex: {Events: []event.Kind{event.Done}}}
	e.configure(c)

	e.hookOf(codex, attempt("failed", ""))

	_, err := os.Stat(e.paths.Turns())
	e.Err(err) // nothing waits for the turn
	e.quiet()
}

// Codex is asked what it calls a session, but only for the first email: one that
// is renamed later would go on in another conversation.
func TestCodexTitle(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())

	transcript := filepath.Join(e.home, "rollout.jsonl")
	prompt := `{"type":"event_msg","payload":{"type":"user_message","message":"Please fix it"}}`
	e.E(os.WriteFile(transcript, []byte(prompt), 0o600))

	title := func(name string) {
		e.program(codex, `read -r _; echo '{"id":1,"result":{}}'; read -r _; read -r _
echo '{"id":2,"result":{"thread":{"name":"`+name+`"}}}'`)
	}

	report := func(session, text string) string {
		p := stop(text)
		p["session_id"] = session
		p["transcript_path"] = transcript
		e.hookOf(codex, p)

		m := e.next()
		e.Has(m.Text, text+"\n")

		return m.Subject
	}

	title(login)
	e.Eq(report("s1", "One."), "[app] Fix the login #s1")

	title("Renamed")
	e.Eq(report("s1", "Two."), "[app] Fix the login #s1")
	e.Eq(report("s2", "One."), "[app] Renamed #s2")

	// It has no title yet, or can't tell.
	title("")
	e.Eq(report("s3", "One."), "[app] Please fix it #s3")
	e.program(codex, "exit 1")
	e.Eq(report("s4", "One."), "[app] Please fix it #s4")
	e.waitLog("name: codex app-server: EOF")

	title("Too late")
	e.Eq(report("s3", "Two."), "[app] Please fix it #s3")
}
