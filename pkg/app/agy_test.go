package app_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ysmood/asentry/pkg/config"
)

const agy = "agy"

func TestAgy(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())

	data := filepath.Join(e.home, ".gemini", "antigravity-cli")
	plugin := filepath.Join(e.home, ".gemini", "config", "plugins", "asentry")
	e.E(os.MkdirAll(data, 0o755))

	e.Has(e.must("", "setup"), "Set up agy: "+plugin)

	transcript := filepath.Join(data, "transcript.jsonl")
	e.E(os.WriteFile(transcript, []byte(`{"type":"PLANNER_RESPONSE","content":"All tests pass."}`+"\n"), 0o600))

	e.hookOf(agy, map[string]any{
		"hookEventName": "Stop", "conversationId": "c1", "cwd": project, "terminationReason": "NO_TOOL_CALL",
		"transcriptPath": transcript,
	})

	m := e.next()
	e.Eq(m.Subject, "[app] Antigravity CLI #c1")
	e.Has(m.Text, "All tests pass.\n")
	e.Has(m.Text, "Agent: Antigravity CLI\n")

	e.Has(e.must("", "remove"), "Removed agy: "+plugin)
}
