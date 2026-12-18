package agent_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A conversation can be opened in a browser through the agy that runs in the
// background for Remote Control.
func TestAgyLink(t *testing.T) {
	g, a, _ := agy(t)

	data := filepath.Join(a.Env.UserHome, ".gemini", "antigravity-cli")
	log := filepath.Join(data, "log", "cli.log")
	g.E(os.MkdirAll(filepath.Dir(log), 0o755))
	g.E(os.MkdirAll(filepath.Join(data, "daemon"), 0o755))

	link := func(ids string) string {
		transcript := filepath.Join(data, "brain", "c1", ".system_generated", "logs", "transcript_full.jsonl")

		e, _, err := a.Parse([]byte(`{"hookEventName": "Stop", ` + ids + `, "transcriptPath": "` + transcript + `"}`))
		g.E(err)

		return e.Link
	}

	// As agy 1.6.0 writes them.
	daemon := func(pid int, mode string) {
		g.E(os.WriteFile(filepath.Join(data, "daemon", "cli-server.json"), fmt.Appendf(nil,
			`{"schemaVersion": 1, "pid": %d, "port": 4400, "csrfToken": "t", "logFile": %q, "mode": %q}`, pid, log, mode),
			0o600))
	}

	started := func(lines string) { g.E(os.WriteFile(log, []byte(lines), 0o600)) }

	const (
		c1   = `"conversationId": "c1"`
		page = "https://antigravity.google.com/r/0a1b2c3d-v2?p=c%2Fc1"
	)

	g.Eq(link(c1), "") // none runs

	daemon(os.Getpid(), "remote-control")
	g.Eq(link(c1), "") // it says nothing yet

	started("I1219 04:02:41.8  21 server.go:3790] Starting language server process\n" +
		"I1219 04:02:43.9 339 remote_control_v2.go:2447] [remote-control-0a1b2c3d-v2] Starting V2 connection\n")
	g.Eq(link(c1), page)

	// A subagent's conversation is a part of the one that started it.
	g.Eq(link(`"conversationId": "sub", "rootConversationId": "c1"`), page)

	// An id becomes a part of the address.
	g.Eq(link(`"conversationId": "c1?x=1&p=c/2"`), "")

	daemon(os.Getpid(), "hub")
	g.Eq(link(c1), "") // it isn't for Remote Control

	// One that ran.
	gone := exec.Command(os.Args[0], "-test.run", "^$") //nolint:gosec // this test itself
	g.E(gone.Run())
	daemon(gone.Process.Pid, "remote-control")
	g.Eq(link(c1), "")
}
