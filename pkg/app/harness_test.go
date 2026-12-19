package app_test

// This file is the harness the end-to-end tests in this package are built on.
// They drive the real asentry binary, as an agent and a user do, against a local
// server that stands in for Resend and SES.
//
// Nothing mutates this process's environment: each test gets a home of its own
// and hands it to the processes it starts through their own cmd.Env, so tests can
// run in parallel.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/mailer"
	"github.com/ysmood/asentry/pkg/queue"
	"github.com/ysmood/asentry/pkg/server"
	"github.com/ysmood/got"
)

const (
	// waitTimeout bounds how long a test waits for a message. Generous, as the wait
	// returns as soon as it arrives.
	waitTimeout = 15 * time.Second

	// grace is how long a test allows for a message that must not come. There is
	// nothing to wait for in that case, so it is a plain pause.
	grace = 300 * time.Millisecond
)

// bin builds the asentry binary once per test run and returns its path.
var bin = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "asentry-e2e-bin")
	if err != nil {
		return "", err
	}

	binDir.Store(&dir)

	path := filepath.Join(dir, "asentry")

	out, err := exec.Command("go", "build", "-o", path, "github.com/ysmood/asentry").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("build asentry: %w: %s", err, out)
	}

	return path, nil
})

// binDir holds the directory bin built into, so TestMain can clean it up.
var binDir atomic.Pointer[string]

func TestMain(m *testing.M) {
	code := m.Run()

	if dir := binDir.Load(); dir != nil {
		_ = os.RemoveAll(*dir)
	}

	os.Exit(code)
}

// The settings of the users in the tests, and the one thing of them that must
// never show.
const (
	key  = "re_secret"
	from = "asentry <asentry@example.org>"
	to   = "me@example.org"
)

// env is one user: a home directory with Claude Code in it, and a Resend account.
type env struct {
	got.G

	home     string
	paths    config.Paths
	url      string
	messages chan mailer.Email
	// vars are what else is in the environment of asentry, like NAME=value.
	vars []string
	// status is what Resend answers, 200 when 0.
	status atomic.Int64
	// sendOnly is whether the keys are good for nothing but sending.
	sendOnly atomic.Bool
}

func setup(t *testing.T) *env {
	t.Helper()
	t.Parallel()

	g := got.T(t)

	// Not t.TempDir, which fails the test when something is still busy there.
	home, err := os.MkdirTemp("", "asentry-e2e") //nolint:usetesting
	g.E(err)

	e := &env{
		G:        g,
		home:     home,
		paths:    config.Paths{Home: filepath.Join(home, ".config", "asentry"), IsDefault: true},
		messages: make(chan mailer.Email, 100),
	}

	e.Cleanup(e.removeHome)

	s := httptest.NewServer(http.HandlerFunc(e.serve))
	e.Cleanup(s.Close)

	e.url = s.URL

	e.E(os.MkdirAll(filepath.Join(home, ".claude", "projects"), 0o755))

	// asentry asks Codex for titles, and must not get to the developer's own.
	e.program(codex, "exit 1")

	return e
}

// bin is the directory of the programs the user has.
func (e *env) bin() string { return filepath.Join(e.home, "bin") }

// program gives the user a program that is the shell script given.
func (e *env) program(name, script string) {
	e.E(os.MkdirAll(e.bin(), 0o755))

	// In one step, as the one before may be running.
	path := filepath.Join(e.bin(), name)
	e.E(os.WriteFile(path+".new", []byte("#!/bin/sh\n"+script+"\n"), 0o700)) //nolint:gosec // it is run
	e.E(os.Rename(path+".new", path))
}

// removeHome stops the test's server, and removes its home. A hook may have just
// asked for another server, which then runs until it finds itself stopped too.
func (e *env) removeHome() {
	for quiet := 0; quiet < 3; quiet++ {
		stopped, err := server.Stop(e.paths)
		e.E(err)

		if stopped {
			quiet = 0
		}

		time.Sleep(20 * time.Millisecond)
	}

	e.E(os.RemoveAll(e.home))
}

// The AWS access key of the users in the tests.
const (
	awsKeyID  = "AKIAIOSFODNN7EXAMPLE"
	awsSecret = "aws/secret+key"
)

// serveSES is SES's side.
func (e *env) serveSES(w http.ResponseWriter, r *http.Request) {
	fail := func(code int, kind, message string) {
		w.Header().Set("X-Amzn-Errortype", kind+":http://internal.amazon.com/")
		w.WriteHeader(code)
		_, _ = fmt.Fprintf(w, `{"message": %q}`, message)
	}

	switch {
	case !strings.Contains(r.Header.Get("Authorization"), "Credential="+awsKeyID+"/"),
		!strings.Contains(r.Header.Get("Authorization"), "/eu-west-1/ses/aws4_request"):
		fail(http.StatusForbidden, "UnrecognizedClientException", "The security token is invalid.")
	case r.Method == http.MethodGet && e.sendOnly.Load():
		fail(http.StatusForbidden, "AccessDeniedException", "not authorized to perform: ses:ListEmailIdentities")
	case r.Method == http.MethodGet:
		_, _ = io.WriteString(w, `{"EmailIdentities": [{"IdentityName": "me@example.org", "SendingEnabled": true},
			{"IdentityName": "new.example", "SendingEnabled": false},
			{"IdentityName": "example.org", "SendingEnabled": true}]}`)
	case e.status.Load() != 0:
		fail(int(e.status.Load()), "SomeException", "Something is wrong")
	default:
		var m struct {
			FromEmailAddress string
			Destination      struct{ ToAddresses []string }
			Content          struct {
				Simple struct {
					Subject struct{ Data string }
					Body    struct{ Text, HTML struct{ Data string } }
				}
			}
		}

		if json.NewDecoder(r.Body).Decode(&m) != nil {
			fail(http.StatusBadRequest, "BadRequestException", "not JSON")

			return
		}

		c := m.Content.Simple
		e.messages <- mailer.Email{
			From: m.FromEmailAddress, To: m.Destination.ToAddresses,
			Subject: c.Subject.Data, Text: c.Body.Text.Data, HTML: c.Body.HTML.Data,
		}

		_, _ = io.WriteString(w, `{"MessageId": "1"}`)
	}
}

// serve is Resend's side.
func (e *env) serve(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/v2/") {
		e.serveSES(w, r)

		return
	}

	answer := func(code int, name, message string) {
		w.WriteHeader(code)
		_, _ = io.WriteString(w, e.ToJSONString(map[string]string{"name": name, "message": message}))
	}

	if r.Header.Get("Authorization") != "Bearer "+key {
		answer(http.StatusUnauthorized, "validation_error", "API key is invalid")

		return
	}

	if r.URL.Path == "/domains" {
		if e.sendOnly.Load() {
			answer(http.StatusUnauthorized, "restricted_api_key", "This API key is restricted to only send emails.")

			return
		}

		_, _ = io.WriteString(w, `{"data": [{"name": "example.org", "status": "verified"}]}`)

		return
	}

	if code := e.status.Load(); code != 0 {
		answer(int(code), "some_error", "Something is wrong")

		return
	}

	var m mailer.Email
	if json.NewDecoder(r.Body).Decode(&m) != nil {
		answer(http.StatusUnprocessableEntity, "invalid_parameter", "not JSON")

		return
	}

	e.messages <- m

	_, _ = io.WriteString(w, `{"id": "1"}`)
}

// run runs `asentry args...` with stdin, and returns its output and exit code.
func (e *env) run(stdin string, args ...string) (string, int) {
	e.Helper()

	path, err := bin()
	e.E(err)

	cmd := exec.Command(path, args...)
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Dir = e.home

	// Nothing of the developer's own asentry and Claude Code may leak in.
	for _, kv := range os.Environ() {
		switch name, _, _ := strings.Cut(kv, "="); name {
		case "HOME", "USERPROFILE", "CLAUDE_CONFIG_DIR", "CODEX_HOME", "OPENCODE_CONFIG_DIR", "XDG_CONFIG_HOME",
			"XDG_STATE_HOME",
			"CLAUDE_CODE_BRIDGE_SESSION_ID", "CLAUDE_CODE_REMOTE_SESSION_ID",
			config.EnvHome, config.EnvResendURL, config.EnvSESURL,
			config.EnvDirectServer:
		default:
			cmd.Env = append(cmd.Env, kv)
		}
	}

	cmd.Env = append(cmd.Env, "PATH="+e.bin()+string(filepath.ListSeparator)+os.Getenv("PATH"),
		"HOME="+e.home, "USERPROFILE="+e.home, config.EnvResendURL+"="+e.url,
		config.EnvSESURL+"="+e.url,
		// Nothing is left with the service manager of whoever runs the tests.
		config.EnvDirectServer+"=1")
	cmd.Env = append(cmd.Env, e.vars...)

	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil {
		e.E(err)
	}

	return string(out), cmd.ProcessState.ExitCode()
}

// must is run for a command that has to succeed.
func (e *env) must(stdin string, args ...string) string {
	e.Helper()

	out, code := e.run(stdin, args...)
	e.Desc("%v: %s", args, out).Must().Eq(code, 0)

	return out
}

// hook reports payload as Claude Code does.
func (e *env) hook(payload map[string]any) {
	e.Helper()

	e.hookOf("claude", payload)
}

// hookOf reports payload as the named agent does.
func (e *env) hookOf(agent string, payload map[string]any) {
	e.Helper()

	want := ""
	if agent == agy {
		want = "{}\n"
	}

	out := e.must(e.ToJSONString(payload), "hook", agent)
	e.Desc("an agent takes a hook's output as instructions").Eq(out, want)
}

// next is the next email that is sent.
func (e *env) next() mailer.Email {
	e.Helper()

	select {
	case m := <-e.messages:
		return m
	case <-time.After(waitTimeout):
		e.Logf("no message came. The log:\n%s", e.log())
		e.FailNow()

		return mailer.Email{}
	}
}

// quiet checks that no message comes.
func (e *env) quiet() {
	e.Helper()

	select {
	case m := <-e.messages:
		e.Logf("unexpected message: %v", m)
		e.Fail()
	case <-time.After(grace):
	}
}

// log is what asentry logged.
func (e *env) log() string {
	b, _ := os.ReadFile(e.paths.LogFile())

	return string(b)
}

// waitLog waits until asentry has logged s.
func (e *env) waitLog(s string) {
	e.Helper()

	for end := time.Now().Add(waitTimeout); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if strings.Contains(e.log(), s) {
			return
		}
	}

	e.Logf("%q was never logged. The log:\n%s", s, e.log())
	e.FailNow()
}

func (e *env) queued() int {
	files, err := queue.Queue{Paths: e.paths}.List()
	e.E(err)

	return len(files)
}

// configure writes the settings, with what it takes to send emails added.
func (e *env) configure(c config.Config) {
	c.Provider, c.ResendKey, c.From, c.To = config.Resend, key, from, []string{to}
	e.E(c.Save(e.paths))
}
