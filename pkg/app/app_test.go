package app_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
)

const project = "/repos/app"

// passed is what an agent says when it is done.
const passed = "All tests pass."

// login is what some sessions are called.
const login = "Fix the login"

// on is what Claude Code passes the hook of that name, with what is particular
// to it in fields.
func on(name string, fields map[string]any) map[string]any {
	p := map[string]any{"hook_event_name": name, "session_id": "s1", "cwd": project}
	maps.Copy(p, fields)

	return p
}

func stop(text string) map[string]any {
	return on("Stop", map[string]any{"last_assistant_message": text})
}

// What a new user does: set up, have Claude Code finish a turn, and remove it.
// The hook is run as the installed plugin says, not as the test thinks.
func TestSetupReportRemove(t *testing.T) {
	e := setup(t)

	out := e.must("\n"+key+"\n"+to+"\n\n", "setup")
	link := filepath.Join(e.home, ".claude", "skills", "asentry")
	e.Has(out, "Set up claude: "+link)

	b, err := os.ReadFile(filepath.Join(link, "hooks", "hooks.json"))
	e.E(err)

	var plugin struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string
				Args    []string
			}
		}
	}

	e.E(json.Unmarshal(b, &plugin))

	h := plugin.Hooks["Stop"][0].Hooks[0]
	cmd := exec.Command(h.Command, h.Args...)
	cmd.Stdin = strings.NewReader(e.ToJSONString(stop(passed)))
	cmd.Env = []string{
		"HOME=" + e.home, "USERPROFILE=" + e.home, config.EnvResendURL + "=" + e.url, config.EnvDirectServer + "=1",
	}
	cmdOut, err := cmd.CombinedOutput()
	e.E(err)
	e.Eq(string(cmdOut), "")

	m := e.next()
	e.Eq(m.Subject, "[app] Claude Code #s1")
	e.Eq(m.From, from) // as suggested, the answer being empty
	e.Eq(m.To, []string{to})

	// A second setup knows all that already.
	e.False(strings.Contains(e.must("", "setup", "claude"), "Resend"))

	e.Has(e.must("", "remove"), "Removed claude: "+link)

	_, err = os.Lstat(link)
	e.Err(err)
	e.E(os.Stat(e.paths.ConfigFile()))
	e.Has(e.must("", "remove"), "There was nothing to remove")
}

func TestSetupRefuses(t *testing.T) {
	e := setup(t)

	for _, tc := range []struct {
		stdin, want string
		args        []string
	}{
		{"", "no API key was given", nil},
		{"4\n", `"4" is none of 1, 2 and 3`, nil},
		{"3\n\n", `"" isn't the name of a mail server`, nil},
		{"3\nsmtp.example.org:mail\n", `"mail" isn't a port`, nil},
		{"smtp\n127.0.0.1:1\n" + to + "\n", "no password was given", nil},
		{"1\nre_wrong\n", "resend: not allowed to send: API key is invalid\nCopy a key again", nil},
		{"\n" + key + "\n", "no email address was given", nil},
		{"\n" + key + "\nme\n", `"me" isn't an email address`, nil},
		{"\n" + key + "\n" + to + "\nme\n", `"me" isn't an email address`, nil},
		{"2\n\n", "an AWS access key ID is", nil},
		{"2\nASIAIOSFODNN7EXAMPLE\n", "is a temporary one", nil},
		{"2\n" + awsKeyID + "\n", "no secret access key was given", nil},
		{"2\n" + awsKeyID + "\nx\nevil.com/\n", "isn't an AWS region", nil},
		{"2\nAKIAWRONGWRONGWRONG1\nx\neu-west-1\n", "ses: not allowed to send: The security token is invalid.\nCheck", nil},
		{"", "no such file", []string{"claude", "--claude-dir", "missing"}},
	} {
		out, code := e.run(tc.stdin, append([]string{"setup"}, tc.args...)...)
		e.Desc("%v", tc).Eq(code, 1)
		e.Desc("%v", tc).Has(out, tc.want)
	}

	// Nothing was installed or saved on the way.
	_, err := os.Lstat(filepath.Join(e.home, ".claude", "skills"))
	e.Err(err)

	_, err = os.Stat(e.paths.ConfigFile())
	e.Err(err)
}

// A key that may only send can't tell the user's domains, so the sender
// suggested is Resend's own.
func TestSetupSendOnlyKey(t *testing.T) {
	e := setup(t)
	e.sendOnly.Store(true)

	out := e.must("\n"+key+"\n"+to+"\n\n", "setup")
	e.Has(out, "Send them from [asentry <onboarding@resend.dev>]: ")
	e.Has(out, "only sends to the address of your own account")

	c, err := config.Load(e.paths)
	e.E(err)
	e.Eq(c.From, "asentry <onboarding@resend.dev>")
}

func TestSES(t *testing.T) {
	e := setup(t)

	out := e.must("2\n"+awsKeyID+"\n"+awsSecret+"\neu-west-1\n"+to+"\n\n", "setup")
	e.Has(out, "AWS region [us-east-1]: ")
	e.Has(out, "Send them from [asentry <asentry@example.org>]: ")

	e.hook(stop(passed))

	m := e.next()
	e.Eq(m.Subject, "[app] Claude Code #s1")
	e.Eq(m.From, from)
	e.Eq(m.To, []string{to})
	e.Has(m.Text, "All tests pass.\n")
	e.Has(m.HTML, "<p>All tests pass.</p>")

	out = e.must("", "status")
	e.Has(out, "Emails go to "+to+" from "+from+", with Amazon SES.")
	e.False(strings.Contains(out+e.log()+e.must("", "status", "--json"), awsSecret))

	// It is tried until it works, as with Resend.
	e.status.Store(http.StatusTooManyRequests)
	e.hook(stop("Later."))
	e.waitLog("kept to try again: ses: Something is wrong")
	e.status.Store(0)
	e.Has(e.next().Text, "Later.\n")
}

// A key that may only send can't tell what the user may send from.
func TestSESSendOnlyKey(t *testing.T) {
	e := setup(t)
	e.sendOnly.Store(true)

	in := "ses\n" + awsKeyID + "\n" + awsSecret + "\neu-west-1\n" + to + "\n"

	out, code := e.run(in, "setup")
	e.Eq(code, 1)
	e.Has(out, "Send them from: ")
	e.Has(out, "no email address was given")

	e.must(in+from+"\n", "setup")
	e.must("", "test")
	e.Eq(e.next().From, from)
}

// The user can change their mind, and keeps what they had if they don't go
// through with it.
func TestSetupEmailAnew(t *testing.T) {
	e := setup(t)

	c := config.Default()
	c.Events = []event.Kind{event.Done}
	e.configure(c)

	before := e.Read(e.paths.ConfigFile()).String()

	_, code := e.run("2\n", "setup", "--email")
	e.Eq(code, 1)
	e.Eq(e.Read(e.paths.ConfigFile()).String(), before)

	e.must("2\n"+awsKeyID+"\n"+awsSecret+"\neu-west-1\n"+to+"\n\n", "setup", "--email")

	after := e.Read(e.paths.ConfigFile()).String()
	e.Has(after, awsSecret)
	e.False(strings.Contains(after, key))

	c, err := config.Load(e.paths)
	e.E(err)
	e.Eq(c.Events, []event.Kind{event.Done}) // the rest stays
}

// Only what is missing is asked for.
func TestSetupAsksForTheRest(t *testing.T) {
	e := setup(t)

	c := config.Default()
	c.ResendKey = key // as of before there was a choice
	e.E(c.Save(e.paths))

	out := e.must(to+"\nMe <x@example.org>\n", "setup")
	e.False(strings.Contains(out, "API key"))

	c, err := config.Load(e.paths)
	e.E(err)
	e.Eq(c.To, []string{to})
	e.Eq(c.From, "Me <x@example.org>")
}

// A config directory named once is remembered.
func TestSetupClaudeDir(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())

	dir := filepath.Join(e.home, "work")
	link := filepath.Join(dir, "skills", "asentry")
	e.E(os.Mkdir(dir, 0o755))

	e.Has(e.must("", "setup", "claude", "--claude-dir", "work"), link)
	e.Has(e.must("", "setup"), link)
	e.Has(e.must("", "remove"), link)
}

func TestHookSelects(t *testing.T) {
	e := setup(t)

	c := config.Default()
	c.Events = []event.Kind{event.Failed}
	e.configure(c)

	e.hook(stop("not selected"))
	e.hook(on("StopFailure", map[string]any{"error": "rate_limit"}))

	e.Has(e.next().Text, "Failed\n\n-- \nError: rate_limit\n")
	e.quiet()
	e.Has(e.log(), "claude done in /repos/app: not selected")
}

func TestHookWithoutText(t *testing.T) {
	e := setup(t)

	c := config.Default()
	c.IncludeText = false
	e.configure(c)

	p := stop("private")
	p["transcript_path"] = e.transcript("s1", `{"type":"ai-title","aiTitle":"private"}`)
	e.hook(p)

	m := e.next()
	e.Eq(m.Subject, "[app] Claude Code #s1")
	e.False(strings.Contains(e.ToJSONString(m)+e.log(), "private"))

	_, err := os.Stat(e.paths.Names())
	e.Err(err)
}

// transcript is the path of a transcript of Claude Code's with the lines given.
func (e *env) transcript(session, lines string) string {
	path := filepath.Join(e.home, ".claude", "projects", "-repos-app", session+".jsonl")

	e.E(os.MkdirAll(filepath.Dir(path), 0o755))
	e.E(os.WriteFile(path, []byte(lines), 0o600))

	return path
}

// The subject has the name the session has now. Mail programs make a conversation of
// the emails with the same subject, which must not be several sessions that go by
// the same name.
func TestSubjectIsTheSession(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())

	const first, second = "11111111-2222-4333-8444-5555aaaaaaaa", "11111111-2222-4333-8444-5555bbbbbbbb"

	for _, tc := range []struct{ session, title, text, subject string }{
		{first, login, passed, "[app] Fix the login #aaaaaaaa"},
		{first, login, "Pushed it.", "[app] Fix the login #aaaaaaaa"},
		{first, "Renamed", "Merged it.", "[app] Renamed #aaaaaaaa"},
		{second, login, passed, "[app] Fix the login #bbbbbbbb"},
	} {
		p := stop(tc.text)
		p["session_id"] = tc.session
		p["transcript_path"] = e.transcript(tc.session, `{"type":"ai-title","aiTitle":"`+tc.title+`"}`)
		e.hook(p)

		m := e.next()
		e.Eq(m.Subject, tc.subject)
		e.Has(m.Text, "Done\n\n"+tc.text+"\n")
	}
}

// The email says how the session went, which is read from its transcript.
func TestHookStats(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())

	now := time.Now().UTC().Format(time.RFC3339)

	p := stop("Done.")
	p["transcript_path"] = e.transcript("s1", `{"type":"user","promptId":"p1","timestamp":"`+now+`"}
{"type":"assistant","timestamp":"`+now+`","message":{"id":"m1","model":"opus",`+
		`"usage":{"input_tokens":1500,"output_tokens":7}}}`)
	p["effort"] = map[string]string{"level": "high"}
	e.hook(p)

	m := e.next()
	e.Has(m.Text, "-- \n/repos/app · Claude Code · opus high · context 1.5K · ")
	e.Eq(strings.Contains(e.log(), "stats:"), false)
}

// A session of Claude Code that is at claude.ai too, as it tells its hooks, can
// be opened from the email.
func TestHookLink(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())

	e.hook(stop(passed))
	e.False(strings.Contains(e.next().Text, "Open the session"))

	e.vars = []string{"CLAUDE_CODE_BRIDGE_SESSION_ID=session_01AbCdEf"}
	e.hook(stop(passed))

	m := e.next()
	e.Has(m.Text, passed+"\n\nOpen the session: https://claude.ai/code/session_01AbCdEf\n\n-- \n")
	e.Has(m.HTML, `<a href="https://claude.ai/code/session_01AbCdEf" style="color: #0969da">Open the session</a>`)

	// One that runs in the cloud calls itself otherwise.
	e.vars = []string{"CLAUDE_CODE_REMOTE_SESSION_ID=cse_01XyZ"}
	e.hook(stop(passed))
	e.Has(e.next().Text, "Open the session: https://claude.ai/code/session_01XyZ\n")
}

// Claude Code raises a question first as a tool call, then as a notification.
func TestHookReportsAWaitOnce(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())

	e.hook(on("PreToolUse", map[string]any{
		"tool_name":  "AskUserQuestion",
		"tool_input": map[string]any{"questions": []any{map[string]any{"question": "Which one?"}}},
	}))
	e.hook(on("Notification", map[string]any{
		"notification_type": "permission_prompt", "message": "Claude needs your permission",
	}))

	e.Has(e.next().Text, "Has a question\n\n**Which one?**\n")
	e.quiet()
}

// Whatever goes wrong, the agent must not notice: a hook's output and exit code
// tell it what to do.
func TestHookNeverBothersTheAgent(t *testing.T) {
	e := setup(t)

	check := func(stdin, logged string, args ...string) {
		e.Helper()

		out, code := e.run(stdin, append([]string{"hook"}, args...)...)
		e.Desc("%s", logged).Eq(out, "")
		e.Desc("%s", logged).Eq(code, 0)
		e.Desc("%s", logged).Has(e.log(), logged)
	}

	check(e.ToJSONString(stop("")), "isn't set up to send emails", "claude")
	check("{}", `unknown agent "cursor"`, "cursor")
	check("{}", `unknown agent ""`)
	check("{}", "flag provided but not defined", "--nope")
	check("not JSON", "invalid character", "claude")

	out, code := e.run("not JSON", "hook", agy)
	e.Eq(out, "{}\n") // agy wants JSON, whatever went wrong
	e.Eq(code, 0)

	e.E(os.WriteFile(e.paths.ConfigFile(), []byte(`{"events": ["nope"]}`), 0o600))
	check(e.ToJSONString(stop("")), `unknown event "nope"`, "claude")
}

// Reporting doesn't wait for Resend, and what it won't take for now is tried
// again until it does, in order.
func TestHookOutage(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())
	e.status.Store(http.StatusForbidden)

	start := time.Now()

	e.hook(stop("first"))
	e.Lt(time.Since(start), 5*time.Second)
	e.waitLog("kept to try again: resend: not allowed to send: Something is wrong")
	e.hook(stop("second"))
	e.Eq(e.queued(), 2)

	e.status.Store(0)
	e.Has(e.next().Text, "first\n")
	e.Has(e.next().Text, "second\n")
	e.Eq(strings.Count(e.log(), "kept to try again"), 1)
	e.False(strings.Contains(e.log(), key))
}

// A change of the settings applies to what is waiting already.
func TestServerReadsSettingsAnew(t *testing.T) {
	e := setup(t)

	c := config.Default()
	e.configure(c)

	c.Provider, c.ResendKey, c.From, c.To = config.Resend, "re_wrong", from, []string{to}
	e.E(c.Save(e.paths))

	e.hook(stop("Done."))
	e.waitLog("API key is invalid")

	e.configure(c)
	e.Has(e.next().Text, "Done.\n")
}

func TestServerCommands(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())

	status := func() string { return e.must("", "status") }

	e.Has(status(), "The server isn't running, it starts with the next event.")
	e.Has(e.must("", "server", "--stop"), "The server isn't running.")

	e.Eq(e.must("", "server", "--detach"), "")
	e.Has(status(), "The server runs.")
	e.Eq(e.must("", "server", "--detach"), "") // it runs already
	e.Eq(e.must("", "server"), "")             // so this has nothing to do

	e.Eq(e.must("", "server", "--restart"), "")
	e.Has(status(), "The server runs.")

	e.Eq(e.must("", "server", "--stop"), "")
	e.Has(status(), "The server isn't running")

	_, code := e.run("", "server", "--stop", "--restart")
	e.Eq(code, 2)
}

// What was queued when the server stopped, or the machine went down, is sent by the
// next server.
func TestServerTakesOverTheQueue(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())
	e.status.Store(http.StatusBadGateway)

	e.hook(stop("Done."))
	e.waitLog("kept to try again")
	e.must("", "server", "--stop")
	e.Has(e.must("", "status"), "To be sent: 1 event.")

	e.status.Store(0)
	e.must("", "server", "--detach")
	e.Has(e.next().Text, "Done.\n")
}

func TestHooksAtOnce(t *testing.T) {
	const events = 20

	e := setup(t)
	e.configure(config.Default())

	var (
		wg   sync.WaitGroup
		want = make([]string, events)
		sent = make([]string, events)
	)

	for i := range events {
		want[i] = fmt.Sprintf("event %02d", i)

		wg.Go(func() { e.hook(stop(want[i])) })
	}

	wg.Wait()

	for i := range sent {
		// The text is after the title.
		sent[i] = strings.Split(e.next().Text, "\n")[2]
	}

	slices.Sort(sent)
	e.Eq(sent, want)
	e.quiet()
	e.Eq(e.queued(), 0)
}

func TestTest(t *testing.T) {
	e := setup(t)

	out, code := e.run("", "test")
	e.Eq(code, 1)
	e.Has(out, "isn't set up to send emails\nRun: asentry setup")

	e.configure(config.Default())
	e.Has(e.must("", "test"), "Sent an email to "+to)
	e.Has(e.next().Subject, "] Test email")

	e.status.Store(http.StatusForbidden)

	out, code = e.run("", "test")
	e.Eq(code, 1)
	e.Has(out, "Something is wrong\nTo change the key or the addresses, run: asentry setup --email")
}

func TestUsage(t *testing.T) {
	e := setup(t)

	e.Has(e.must(""), "COMMANDS:")
	e.Has(e.must("", "help"), "asentry setup claude")
	e.Has(e.must("", "help"), "VERSION:\n   "+e.must("", "version"))
	e.Has(e.must("", "help"), "Source and docs: https://github.com/ysmood/asentry\n")
	e.Has(e.must("", "setup", "--help"), "--claude-dir DIR")
	e.Eq(e.must("", "version"), e.must("", "--version"))

	// What only the agents and asentry itself run isn't shown.
	for _, hidden := range []string{"hook", "__settle"} {
		e.Desc("%s", hidden).False(strings.Contains(e.must(""), "  "+hidden+" "))
	}

	for _, tc := range []struct {
		want string
		args []string
	}{
		{"unknown command \"stup\"\nDid you mean: asentry setup", []string{"stup"}},
		{"unknown agent \"cursor\"\nRun: asentry setup --help", []string{"setup", "cursor"}},
		{"-nope\nRun: asentry remove --help", []string{remove, "--nope"}},
		{"unexpected argument \"now\"\nRun: asentry test --help", []string{"test", "now"}},
	} {
		out, code := e.run("", tc.args...)
		e.Desc("%v", tc.args).Eq(code, 2)
		e.Desc("%v", tc.args).Has(out, tc.want)
	}
}
