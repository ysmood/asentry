package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ysmood/asentry/pkg/config"
)

func TestOpenCode(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())

	dir := filepath.Join(e.home, ".config", "opencode")
	plugin := filepath.Join(dir, "plugins", "asentry.js")
	e.E(os.MkdirAll(dir, 0o755))

	e.Has(e.must("", "setup"), "Set up opencode: "+plugin)

	e.hookOf("opencode", map[string]any{
		"type": "session.execution.succeeded", "data": map[string]any{"sessionID": "s1"},
		"directory": project, "text": passed, "title": login,
	})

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

	e.hookOf("opencode", map[string]any{
		"type": "session.execution.succeeded", "data": map[string]any{"sessionID": "ses_1"},
		"directory": project, "text": passed, "title": login,
	})

	const page = "http://127.0.0.1:49374/?session=ses_1"

	m = e.next()
	e.Has(m.Text, "Open the session: "+page+"\n\n-- \n")
	e.Has(m.HTML, `<a href="`+page+`" style="color: #0969da">Open the session</a>`)
	e.False(strings.Contains(m.Text+m.HTML+e.log(), "hush"))

	e.Has(e.must("", "remove"), "Removed opencode: "+plugin)
}
