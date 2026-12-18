package app_test

import (
	"strings"
	"testing"
	"time"

	"github.com/ysmood/asentry/pkg/mailer"
	"github.com/ysmood/asentry/pkg/smtp/smtptest"
)

// mailPassword is the one of the user's account with a mail server.
const mailPassword = "app password"

// mailServer starts a mail server the user has an account with, and returns it
// with what gets the next email it is given.
func mailServer(e *env) (*smtptest.Server, func() mailer.Email) {
	s, err := smtptest.Start(smtptest.Options{Username: to, Password: mailPassword})
	e.E(err)
	e.Cleanup(s.Close)

	return s, func() mailer.Email {
		e.Helper()

		select {
		case sent := <-s.Emails:
			m, err := sent.Read()
			e.E(err)

			return m
		case <-time.After(waitTimeout):
			e.Logf("no message came. The log:\n%s", e.log())
			e.FailNow()

			return mailer.Email{}
		}
	}
}

// What someone does who has a mail account, and no wish for another service.
func TestSMTP(t *testing.T) {
	e := setup(t)
	s, next := mailServer(e)

	const sender = "asentry <" + to + ">"

	out := e.must("3\n"+s.Addr()+"\n"+to+"\n"+mailPassword+"\n"+to+"\n\n", "setup")
	e.Has(out, "Send them from ["+sender+"]: ") // most servers take the user's own address

	e.hook(stop(passed))

	m := next()
	e.Eq(m.Subject, "[app] Claude Code #s1")
	e.Eq(m.From, sender)
	e.Eq(m.To, []string{to})
	e.Has(m.Text, "All tests pass.\n")
	e.Has(m.HTML, "<p>All tests pass.</p>")

	e.Has(e.must("", "test"), "Sent an email to "+to)
	e.Has(next().Subject, "] Test email")

	out = e.must("", "status")
	e.Has(out, "Emails go to "+to+" from "+sender+", with your mail server.")
	e.False(strings.Contains(out+e.log()+e.must("", "status", "--json"), mailPassword))

	// It is tried until it works, as with the others.
	s.Answer("RCPT", "451 4.7.1 Try again later")
	e.hook(stop("Later."))
	e.waitLog("kept to try again: smtp: 451 4.7.1 Try again later")
	s.Answer("RCPT", "")
	e.Has(next().Text, "Later.\n")

	// What the server will never take doesn't hold up the rest.
	s.Answer("DATA", "554 5.7.1 Rejected as spam")
	e.hook(stop("Buy now."))
	e.waitLog("dropped: smtp: 554 5.7.1 Rejected as spam")
	s.Answer("DATA", "")
	e.hook(stop("Done."))
	e.Has(next().Text, "Done.\n")
}

func TestSMTPSetupFails(t *testing.T) {
	e := setup(t)
	s, next := mailServer(e)

	out, code := e.run("3\n"+s.Addr()+"\n"+to+"\nwrong password\n", "setup")
	e.Eq(code, 1)
	e.Has(out, "smtp: not allowed to send: 535 5.7.8 Username and Password not accepted\n"+
		"Check the server, the user name and the password")
	e.False(strings.Contains(out, "wrong password"))

	// A server that can't be reached may be down, so that isn't the end of it. But
	// it has nothing to suggest.
	gone, _ := mailServer(e)
	gone.Close()

	in := "3\n" + gone.Addr() + "\n" + to + "\n" + mailPassword + "\n" + to + "\n"

	out, code = e.run(in, "setup")
	e.Eq(code, 1)
	e.Has(out, "The mail server can't be reached now: smtp: dial tcp "+gone.Addr())
	e.Has(out, "Send them from: ")

	// The user can go on with another server.
	e.must("3\n"+s.Addr()+"\n"+to+"\n"+mailPassword+"\n"+to+"\n"+from+"\n", "setup", "--email")
	e.must("", "test")
	e.Eq(next().From, from)
}
