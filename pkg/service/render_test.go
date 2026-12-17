package service

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ysmood/got"

	"github.com/ysmood/asentry/pkg/config"
)

// testEnv is of the environment the tests' services are installed from.
const testEnv = "HTTPS_PROXY=http://proxy"

// testService is the service for a home under a temporary user home, with the
// given environment, its service manager faked by fake.
func testService(t *testing.T, homeName string, environ []string) (*Service, *fakeManager) {
	t.Helper()

	home := t.TempDir()
	p := config.Paths{Home: filepath.Join(home, homeName)}

	s := newService("/opt/asentry bin/asentry", p, environ, home, filepath.Join(home, ".config"))
	s.Name = "asentry" // as of the user's own home, to be short

	f := &fakeManager{}
	s.run = f.run
	s.lingerDir = filepath.Join(home, "linger")

	return s, f
}

// testExe is an executable file standing in for a asentry binary that is there.
func testExe(t *testing.T) string {
	t.Helper()

	p := filepath.Join(t.TempDir(), "asentry")
	got.T(t).E(os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755))

	return p
}

// fakeManager stands in for a service manager's command, recording each call.
type fakeManager struct {
	calls []string
	// answer gives a call's output and error; nil answers every call with
	// nothing, successfully.
	answer func(call string) (string, error)
}

func (f *fakeManager) run(name string, args ...string) (string, error) {
	call := strings.Join(append([]string{name}, args...), " ")
	f.calls = append(f.calls, call)

	if f.answer == nil {
		return "", nil
	}

	return f.answer(call)
}

// The service of the user's own home is plain "asentry", with nothing to pin; any
// other home's is named after it, and tells the server where it is. $HOME being
// another doesn't make a home the user's own, or a test would get to their service.
func TestServiceNameAndEnv(t *testing.T) {
	g := got.T(t)

	u, err := user.Current()
	g.E(err)

	environ := []string{"TERM=xterm", "HTTPS_PROXY=http://proxy", "ASENTRY_RESEND_URL=http://x"}
	kept := []string{"ASENTRY_RESEND_URL=http://x", "HTTPS_PROXY=http://proxy"}

	own := config.Paths{Home: filepath.Join(u.HomeDir, ".config", "asentry"), IsDefault: true}
	s := newService("/bin/asentry", own, environ, u.HomeDir, "")
	g.Eq(s.Name, "asentry")
	g.Eq(s.Env, kept)

	other := config.Paths{Home: filepath.Join(t.TempDir(), ".config", "asentry"), IsDefault: true}
	s = newService("/bin/asentry", other, environ, "", "")
	g.Eq(s.Name, "asentry-"+other.HomeHash())
	g.Eq(s.Env, append([]string{"ASENTRY_HOME=" + other.Home}, kept...))
}

// The launchd agent runs `asentry server` with the pinned environment, escaped as
// XML, and has it started again when it crashed.
func TestLaunchdPlist(t *testing.T) {
	g := got.T(t)

	s, _ := testService(t, "a&b", []string{"NO_PROXY=<x>"})
	plist := s.launchdPlist()

	g.Has(plist, "<string>io.github.ysmood.asentry</string>")
	g.Has(plist, "<string>/opt/asentry bin/asentry</string>\n\t\t<string>server</string>")
	g.Has(plist, "<key>NO_PROXY</key>\n\t\t<string>&lt;x&gt;</string>")
	g.Has(plist, "a&amp;b")
	g.Has(plist, "<key>SuccessfulExit</key>\n\t\t<false/>")

	lintPlist(t, s, plist)
}

// The job a server is started on demand with is the agent's, under a label of its
// own, and not kept alive.
func TestJobPlist(t *testing.T) {
	g := got.T(t)

	s, _ := testService(t, "home", nil)
	plist := s.jobPlist()

	g.Has(plist, "<string>io.github.ysmood.asentry-server</string>")
	g.Has(plist, "<key>ASENTRY_HOME</key>\n\t\t<string>"+s.Paths.Home+"</string>")
	g.False(strings.Contains(plist, "KeepAlive"))

	lintPlist(t, s, plist)
}

// lintPlist checks plist is one launchd can read, where plutil is there to say.
func lintPlist(t *testing.T, s *Service, plist string) {
	t.Helper()

	g := got.T(t)

	plutil, err := exec.LookPath("plutil")
	if err != nil {
		return
	}

	path := filepath.Join(t.TempDir(), "asentry.plist")
	g.E(s.installFile(path, plist))

	out, err := exec.Command(plutil, "-lint", path).CombinedOutput()
	g.Desc("%s", out).E(err)
}

// The transient unit a server is started on demand with runs `asentry server` as
// the installed unit does: in the home, and logging to the server log.
func TestSystemdRunArgs(t *testing.T) {
	g := got.T(t)

	s, _ := testService(t, "other", []string{testEnv})
	args := s.systemdRunArgs("asentry-x.service")

	g.Has(args, "--unit=asentry-x.service")
	g.Has(args, "--collect")
	g.Has(args, "--working-directory="+s.Paths.Home)
	g.Has(args, "--property=StandardOutput=append:"+s.Paths.ServerLog())
	g.Has(args, "--setenv="+testEnv)
	g.Has(args, "--setenv="+config.EnvHome+"="+s.Paths.Home)
	g.Eq(args[len(args)-3:], []string{"--", "/opt/asentry bin/asentry", "server"})
}

// The systemd unit runs `asentry server` with the pinned environment, escaped for
// systemd, and has it started again when it crashed.
func TestSystemdUnit(t *testing.T) {
	g := got.T(t)

	s, _ := testService(t, "50% off", []string{`NO_PROXY=a "b"`})
	s.Exe = `/opt/$x/asentry`
	unit := s.systemdUnit()

	g.Has(unit, `ExecStart="/opt/$$x/asentry" server`)
	g.Has(unit, `Environment="NO_PROXY=a \"b\""`)
	g.Has(unit, `Environment="ASENTRY_HOME=`+strings.ReplaceAll(s.Paths.Home, "%", "%%")+`"`)
	g.Has(unit, "WorkingDirectory="+strings.ReplaceAll(s.Paths.Home, "%", "%%")+"\n")
	g.Has(unit, "Restart=on-failure\n")
	g.Has(unit, "WantedBy=default.target\n")

	// Verifying needs systemd-analyze, and a user runtime directory for it to
	// start a user manager in.
	analyze, err := exec.LookPath("systemd-analyze")
	if err != nil || os.Getenv("XDG_RUNTIME_DIR") == "" {
		return
	}

	// systemd-analyze checks the binary is there, at the path the unit's
	// escaping gives back.
	dir := filepath.Join(t.TempDir(), "50% bin")
	g.E(os.MkdirAll(dir, 0o755))

	s.Exe = filepath.Join(dir, "asentry")
	g.E(os.WriteFile(s.Exe, []byte("#!/bin/sh\n"), 0o755)) //nolint:gosec // an executable stand-in
	unit = s.systemdUnit()

	path := filepath.Join(t.TempDir(), s.Name+".service")
	g.E(s.installFile(path, unit))

	out, err := exec.Command(analyze, "--user", "verify", path).CombinedOutput()
	g.Desc("%s", out).E(err)
}

// The Windows Run entry runs `asentry server --detach`, through cmd.exe only when the
// server needs an environment of its own, and refuses what cmd.exe would mangle.
func TestRunCommand(t *testing.T) {
	g := got.T(t)

	s, _ := testService(t, "home", nil)
	s.Exe = `C:\Program Files\asentry\asentry.exe`
	s.Env = nil

	cmd, err := s.runCommand()
	g.E(err)
	g.Eq(cmd, `"C:\Program Files\asentry\asentry.exe" server --detach`)

	s.Env = []string{`ASENTRY_HOME=C:\Users\me\my home`, "HTTPS_PROXY=http://proxy/a?b&c"}
	cmd, err = s.runCommand()
	g.E(err)
	g.Eq(cmd, `cmd.exe /d /c set "ASENTRY_HOME=C:\Users\me\my home"&& set "HTTPS_PROXY=http://proxy/a?b&c"&& `+
		`"C:\Program Files\asentry\asentry.exe" server --detach`)

	s.Env = []string{`ASENTRY_HOME=C:\100%`}
	_, err = s.runCommand()
	g.Is(err, errCmdUnsafe)
}

// A service manager's command that doesn't answer is killed once runTimeout
// passes, so asentry never waits on it for good.
func TestRunTimeout(t *testing.T) {
	g := got.T(t)

	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("no sleep")
	}

	old := runTimeout
	runTimeout = 100 * time.Millisecond

	t.Cleanup(func() { runTimeout = old })

	_, err := run("sleep", "10")
	g.Has(err.Error(), "no answer in 100ms")
}
