package app_test

import (
	"os"
	"path/filepath"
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
		"directory": project, "text": passed, "title": "Fix the login",
	})

	m := e.next()
	e.Eq(m.Subject, "[app] Fix the login #s1")
	e.Has(m.Text, "All tests pass.\n")
	e.Has(m.Text, "Agent: OpenCode\n")

	e.Has(e.must("", "remove"), "Removed opencode: "+plugin)
}
