package agent_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A session can be opened in the web app of the server that OpenCode runs in the
// background.
func TestOpenCodeLink(t *testing.T) {
	g, o, _ := openCode(t)
	o.Env.OpenCodeState = t.TempDir()

	link := func(payload string) string {
		e, ok, err := o.Parse([]byte(payload))
		g.E(err)
		g.True(ok)

		return e.Link
	}

	of := func(session string) string {
		return link(`{"type": "session.execution.succeeded", "data": {"sessionID": "` + session + `"}}`)
	}

	// As OpenCode 2.6.0 writes it.
	serves := func(pid int, url string) {
		g.E(os.WriteFile(filepath.Join(o.Env.OpenCodeState, "service.json"), fmt.Appendf(nil,
			`{"id": "i1", "version": "2.6.0", "url": %q, "pid": %d, "password": "hush"}`, url, pid), 0o600))
	}

	const page = "http://127.0.0.1:49374/?session=ses_0aB1"

	g.Eq(of("ses_0aB1"), "") // none runs

	serves(os.Getpid(), "http://127.0.0.1:49374")
	g.Eq(of("ses_0aB1"), page)

	// A form has the session elsewhere.
	g.Eq(link(`{"type": "form.created", "data": {"form": {"sessionID": "ses_0aB1", "title": "Sign in"}}}`), page)

	// An id becomes a part of the address.
	for _, id := range []string{"", "s1", "ses_", "ses_1&server=https://evil.example", "ses_1#token=x"} {
		g.Desc("%s", id).Eq(of(id), "")
	}

	// One that listens on every address.
	for _, every := range []string{"http://0.0.0.0:49374", "http://[::]:49374"} {
		serves(os.Getpid(), every)
		g.Desc("%s", every).Eq(of("ses_0aB1"), page)
	}

	// Nothing secret gets into an email.
	serves(os.Getpid(), "http://opencode:hush@127.0.0.1:49374/?password=hush#token=hush")
	g.False(strings.Contains(of("ses_0aB1"), "hush"))

	for _, bad := range []string{"", "127.0.0.1:49374", "/x"} {
		serves(os.Getpid(), bad)
		g.Desc("%s", bad).Eq(of("ses_0aB1"), "")
	}

	// One that ran.
	gone := exec.Command(os.Args[0], "-test.run", "^$") //nolint:gosec // this test itself
	g.E(gone.Run())
	serves(gone.Process.Pid, "http://127.0.0.1:49374")
	g.Eq(of("ses_0aB1"), "")
}
