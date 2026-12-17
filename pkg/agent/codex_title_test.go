package agent_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/got"
)

// script is a program that is the shell script given.
func script(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "codex")
	got.T(t).E(os.WriteFile(path, []byte("#!/bin/sh\n"+content+"\n"), 0o700)) //nolint:gosec // it is run

	return path
}

// greet is how an app server begins, up to the request for the thread.
const greet = `[ "$1" = app-server ] || exit 1
read -r line; case "$line" in *'"initialize"'*) ;; *) exit 1 ;; esac
echo '{"method":"remoteControl/status/changed","params":{}}'
echo '{"id":1,"result":{"userAgent":"x"}}'
read -r line; case "$line" in *'"initialized"'*) ;; *) exit 1 ;; esac
read -r line; case "$line" in *'"thread/read"'*'"threadId":"s1"'*) ;; *) exit 1 ;; esac
`

func TestCodexTitle(t *testing.T) {
	g, c, _ := codex(t)

	title := func(content string) (string, error) {
		return c.Title(context.Background(), event.Event{
			Session: "s1", Program: script(t, content), Transcript: "/codex home/sessions/2026/12/17/rollout.jsonl",
		})
	}

	// What the server asks on its own can have the same id.
	name, err := title(greet + `echo '{"id":2,"method":"ask"}'
echo '{"id":2,"result":{"thread":{"name":"Fix the login"}}}'`)
	g.E(err)
	g.Eq(name, login)

	name, err = title(greet + `echo '{"id":2,"result":{"thread":{"name":null}}}'`)
	g.E(err)
	g.Eq(name, "")

	// It looks where the session is, and finds what is beside it.
	name, err = title(greet + `printf '{"id":2,"result":{"thread":{"name":"%s %s"}}}' "$CODEX_HOME" "${PATH%%/codex*}"`)
	g.E(err)
	g.Has(name, "/codex home ")

	_, err = title(greet + `echo '{"id":2,"error":{"code":-32600,"message":"thread not loaded: s1"}}'`)
	g.Eq(err.Error(), "codex app-server: thread not loaded: s1")

	for _, content := range []string{"exit 1", "echo not JSON", greet + "exit 0"} {
		_, err = title(content)
		g.Desc("%s", content).Err(err)
	}

	_, err = c.Title(context.Background(), event.Event{Session: "s1", Program: "/nope/codex"})
	g.Err(err)

	// None was found.
	name, err = c.Title(context.Background(), event.Event{Session: "s1"})
	g.E(err)
	g.Eq(name, "")
}

// It must not hold up the emails, whether it doesn't answer or doesn't exit.
func TestCodexTitleHangs(t *testing.T) {
	g, c, _ := codex(t)

	start := time.Now()

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	_, err := c.Title(ctx, event.Event{Session: "s1", Program: script(t, "sleep 60")})
	g.Is(err, context.DeadlineExceeded)

	name, err := c.Title(context.Background(), event.Event{
		Session: "s1", Program: script(t, greet+`echo '{"id":2,"result":{"thread":{"name":"Fix the login"}}}'; sleep 60`),
	})
	g.E(err)
	g.Eq(name, login)
	g.Lt(time.Since(start), 20*time.Second)
}
