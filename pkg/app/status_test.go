package app_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ysmood/asentry/pkg/config"
)

func TestStatus(t *testing.T) {
	e := setup(t)
	link := filepath.Join(e.home, ".claude", "skills", "asentry")

	out := e.must("", "status")
	e.Has(out, "No emails are sent")
	e.Has(out, "claude  not set up  "+link)
	e.Has(out, "Run: asentry setup")
	e.False(strings.Contains(out, "codex")) // the user doesn't have it

	e.E(os.Mkdir(filepath.Join(e.home, ".codex"), 0o755))
	e.must("\n"+key+"\n"+to+"\n\n", "setup")
	e.hook(stop("private"))
	e.next()
	e.waitLog(": sent")

	out = e.must("", "status")
	e.Has(out, "Emails go to "+to+" from "+from+", with Resend.\n"+
		"Events to report: done, failed, permission, question, idle.")
	e.Has(out, "claude  set up        "+link)
	e.Has(out, "codex   not approved  ")
	e.Has(out, "claude  just now  done in /repos/app: sent")

	for _, s := range []string{key, "private", "problem", "Run:"} {
		e.Desc("%s", s).False(strings.Contains(out, s))
	}
}

func TestStatusProblem(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())
	e.status.Store(http.StatusForbidden)

	e.hook(stop(""))
	e.waitLog("kept to try again")

	out := e.must("", "status")
	e.Has(out, "The server runs. To be sent: 1 event.")
	e.Has(out, "The last problem, just now: done in /repos/app: kept to try again: "+
		"resend: not allowed to send: Something is wrong")

	var res struct {
		Ready  bool
		Server bool
		Queued int
		Agents []struct {
			Name   string
			Places []struct{ Path, State string }
			Last   struct{ Text string }
		}
		Problem struct{ Text string }
	}

	e.E(json.Unmarshal([]byte(e.must("", "status", "--json")), &res))
	e.True(res.Ready)
	e.True(res.Server)
	e.Eq(res.Queued, 1)
	e.Eq(res.Agents[0].Name, "claude")
	e.Eq(res.Agents[0].Places[0].State, "not set up")
	e.Has(res.Agents[0].Last.Text, "done in /repos/app: kept")
	e.Has(res.Problem.Text, "kept to try again")

	// Once something got through, that is past.
	e.status.Store(0)
	e.next()
	e.waitLog(": sent")

	e.False(strings.Contains(e.must("", "status"), "problem"))
}

func TestLog(t *testing.T) {
	e := setup(t)
	e.Has(e.must("", "log"), "There were no events yet.")

	e.must("{}", "hook", "cursor")
	e.hook(stop("private"))

	out := e.must("", "log")
	e.Has(out, `hook: unknown agent "cursor"`)
	e.Has(out, "claude done in /repos/app: dropped, asentry isn't set up to send emails")

	e.Eq(strings.Count(e.must("", "log", "-n", "1"), "\n"), 1)
	e.Has(e.must("", "log", "--lines", "1"), "claude done")
	e.Eq(e.must("", "log", "--lines", "0"), "")

	// It works when the settings don't, as that is what it says.
	e.E(os.WriteFile(e.paths.ConfigFile(), []byte("{"), 0o600))
	e.must("", "log")
}
