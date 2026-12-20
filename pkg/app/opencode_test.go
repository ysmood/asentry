package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ysmood/asentry/pkg/config"
)

// tellOpenCode is OpenCode's plugin telling of an event of a session by that title.
func (e *env) tellOpenCode(kind, session, title string) {
	e.hookOf("opencode", map[string]any{
		"type": kind, "data": map[string]any{"sessionID": session}, "directory": project, "text": passed, "title": title,
	})
}

// The events of OpenCode in the tests.
const (
	openCodeDone    = "session.execution.succeeded"
	openCodeRenamed = "session.renamed"
)

func TestOpenCode(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())

	dir := filepath.Join(e.home, ".config", "opencode")
	plugin := filepath.Join(dir, "plugins", "asentry.js")
	e.E(os.MkdirAll(dir, 0o755))

	e.Has(e.must("", "setup"), "Set up opencode: "+plugin)

	e.tellOpenCode(openCodeDone, "s1", login)

	m := e.next()
	e.Eq(m.Subject, "[app] Fix the login #s1")
	e.Has(m.Text, "All tests pass.\n")
	e.Has(m.Text, " · OpenCode · ")
	e.False(strings.Contains(m.Text, "Open the session"))

	// With its server in the background, it can be opened in a browser.
	state := filepath.Join(e.home, ".local", "state", "opencode")
	e.E(os.MkdirAll(state, 0o755))
	e.E(os.WriteFile(filepath.Join(state, "service.json"), []byte(e.ToJSONString(map[string]any{
		"pid": os.Getpid(), "url": "http://127.0.0.1:49374", "password": "hush",
	})), 0o600))

	e.tellOpenCode(openCodeDone, "ses_1", login)

	const page = "http://127.0.0.1:49374/?session=ses_1"

	m = e.next()
	e.Has(m.Text, "Open the session: "+page+"\n\n-- \n")
	e.Has(m.HTML, `<a href="`+page+`" style="color: #0969da">Open the session</a>`)
	e.False(strings.Contains(m.Text+m.HTML+e.log(), "hush"))

	e.Has(e.must("", "remove"), "Removed opencode: "+plugin)
}

// OpenCode can name a session after its first turn, and the user can rename it any
// time.
func TestOpenCodeTitle(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())

	e.tellOpenCode(openCodeDone, "s1", "")
	e.tellOpenCode(openCodeRenamed, "s1", login)
	e.Eq(e.next().Subject, "[app] Fix the login #s1")

	e.tellOpenCode(openCodeDone, "s1", "Renamed")
	e.Eq(e.next().Subject, "[app] Renamed #s1")

	// While the email can't be sent yet, but not once it was tried: it has to stay
	// the same then.
	e.status.Store(500)
	e.tellOpenCode(openCodeDone, "s1", "Before")
	e.waitLog("kept to try again")
	e.tellOpenCode(openCodeRenamed, "s1", "After")
	e.status.Store(0)
	e.Eq(e.next().Subject, "[app] Before #s1")
}

// A name tells what was written in the session.
func TestOpenCodeTitleWithoutText(t *testing.T) {
	e := setup(t)

	c := config.Default()
	c.IncludeText = false
	e.configure(c)

	e.tellOpenCode(openCodeRenamed, "s1", "private")
	e.tellOpenCode(openCodeDone, "s1", "private")
	e.Eq(e.next().Subject, "[app] OpenCode #s1")

	_, err := os.Stat(e.paths.Names())
	e.Err(err)
}
