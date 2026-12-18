package smtp_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ysmood/asentry/pkg/mailer"
	"github.com/ysmood/asentry/pkg/smtp"
	"github.com/ysmood/asentry/pkg/smtp/smtptest"
	"github.com/ysmood/got"
)

const (
	user     = "me@example.org"
	password = "app password"
)

// email is one with all that a mail server could take wrong.
var email = mailer.Email{
	From:    "asentry <asentry@example.org>",
	To:      []string{user, "Zoë Team <team@example.org>"},
	Subject: "[app] Fix the login – 日本 #1a2b3c4d",
	Text:    "All tests pass.\n.\n..a line of dots\n" + strings.Repeat("long ", 300) + "\nEnd = é",
	HTML:    "<p>All tests pass.</p>\n<p>End = é</p>\n",
}

// serve starts a mail server, and gives its only user a client for it.
func serve(t *testing.T, o smtptest.Options, security string) (got.G, *smtptest.Server, *smtp.Client) {
	t.Helper()
	t.Parallel()

	g := got.T(t)

	o.Username, o.Password = user, password

	s, err := smtptest.Start(o)
	g.E(err)
	g.Cleanup(s.Close)

	return g, s, &smtp.Client{
		Host: smtptest.Host, Port: s.Port, Username: user, Password: password, Security: security, Roots: s.Roots,
	}
}

func TestSend(t *testing.T) {
	g, s, c := serve(t, smtptest.Options{StartTLS: true}, smtp.StartTLS)

	g.E(c.Send(context.Background(), "q/1", email))

	sent := <-s.Emails
	g.Eq(sent.From, "asentry@example.org")
	g.Eq(sent.To, []string{user, "team@example.org"})

	read, err := sent.Read()
	g.E(err)
	g.Eq(read, email)

	data := string(sent.Data)
	g.Has(data, "Message-ID: <q-1@example.org>\n") // the same when it is sent again
	g.Has(data, "\nMIME-Version: 1.0\n")

	// As any mail server takes it.
	for l := range strings.Lines(data) {
		g.Desc("%s", l).Lte(len(l), 100)
		g.Desc("%s", l).Eq(strings.ToValidUTF8(strings.Map(func(r rune) rune {
			if r > '~' {
				return -1
			}

			return r
		}, l), ""), l)
	}

	// A subject is one line, whatever an agent wrote: another would be another
	// header.
	hidden := email
	hidden.Subject = "Done\r\nBcc: other@example.org\n\nA body"
	g.E(c.Send(context.Background(), "q2", hidden))

	sent = <-s.Emails
	g.Eq(sent.To, []string{user, "team@example.org"})

	read, err = sent.Read()
	g.E(err)
	g.Eq(read.Subject, "Done Bcc: other@example.org A body")
	g.Eq(read.Text, email.Text)
}

// The ways servers have of being talked to.
func TestSendWays(t *testing.T) {
	t.Parallel()

	t.Run("TLS from the start, and the older way to log in", func(t *testing.T) {
		g, s, c := serve(t, smtptest.Options{TLS: true, Ways: []string{"LOGIN"}}, smtp.TLS)

		g.E(c.Send(context.Background(), "q1", email))
		g.Eq((<-s.Emails).From, "asentry@example.org")

		c.Password = "wrong"
		g.Is(c.Send(context.Background(), "q1", email), mailer.ErrRefused)
	})

	t.Run("on this machine, where nothing has to be kept private", func(t *testing.T) {
		g, s, c := serve(t, smtptest.Options{}, "")

		g.E(c.Send(context.Background(), "q1", email))
		g.Eq((<-s.Emails).From, "asentry@example.org")
	})

	t.Run("a server that asks for nobody", func(t *testing.T) {
		g, s, c := serve(t, smtptest.Options{}, smtp.None)
		c.Username, c.Password = "", ""

		g.Is(c.Send(context.Background(), "q1", email), mailer.ErrRefused) // this one does

		open, err := smtptest.Start(smtptest.Options{})
		g.E(err)
		g.Cleanup(open.Close)

		c.Port = open.Port
		g.E(c.Send(context.Background(), "q1", email))
		g.Eq((<-open.Emails).From, "asentry@example.org")
		g.Len(s.Emails, 0)
	})
}

// What goes wrong is for the user to see to, may pass, or never will.
func TestSendFails(t *testing.T) {
	g, s, c := serve(t, smtptest.Options{StartTLS: true}, smtp.StartTLS)
	ctx := context.Background()

	send := func() error { return c.Send(ctx, "q1", email) }

	retried := func(err error) {
		g.Helper()

		_, ok := errors.AsType[*mailer.RetryError](err)
		g.Desc("%v", err).True(ok)
	}

	rejected := func(err error) {
		g.Helper()

		_, ok := errors.AsType[*mailer.RejectedError](err)
		g.Desc("%v", err).True(ok)
	}

	for command, answer := range map[string]string{
		"MAIL": "550 5.7.1 Sender address rejected: not owned by user",
		"AUTH": "535 5.7.8 Username and Password not accepted",
	} {
		s.Answer(command, answer)
		g.Desc("%s", command).Is(send(), mailer.ErrRefused)
		g.Has(send().Error(), "smtp: not allowed to send: "+answer)
		s.Answer(command, "")
	}

	for _, command := range []string{"RCPT", "DATA"} {
		s.Answer(command, "550 5.1.1 No such user")
		rejected(send())
		s.Answer(command, "451 4.7.1 Try again later")
		retried(send())
		g.Eq(send().Error(), "smtp: 451 4.7.1 Try again later")
		s.Answer(command, "")
	}

	// A log has a line for each.
	s.Answer("AUTH", "535-5.7.8 Not accepted.\r\n535 5.7.8 See the help")
	g.Has(send().Error(), "smtp: not allowed to send: 535 5.7.8 Not accepted. 5.7.8 See the help")

	s.Answer("AUTH", "454 4.7.0 Temporary authentication failure")
	retried(send())
	s.Answer("AUTH", "")

	g.Len(s.Emails, 0)
	g.E(send())
	g.Len(s.Emails, 1)

	bad := email
	bad.From = "nobody"
	rejected(c.Send(ctx, "q1", bad))

	// The password is a secret.
	c.Password = "wrong password"
	err := send()
	g.Is(err, mailer.ErrRefused)
	g.False(strings.Contains(err.Error(), "wrong password"))

	c.Password = password

	// Not without TLS, where it is asked for: someone on the way can have it seem
	// that the server doesn't offer it.
	plain, err := smtptest.Start(smtptest.Options{Username: user, Password: password})
	g.E(err)
	g.Cleanup(plain.Close)

	c.Port = plain.Port

	g.Is(send(), mailer.ErrRefused)
	g.Has(send().Error(), "the server doesn't offer STARTTLS at this port")
	g.Len(plain.Emails, 0)

	// Nor to a server that can't show who it is.
	c.Port, c.Roots = s.Port, nil

	retried(send())
	g.Has(send().Error(), "certificate")

	c.Roots = s.Roots
	s.Close()
	retried(send())

	done, cancel := context.WithCancel(ctx)
	cancel()
	retried(c.Send(done, "q1", email))
}

func TestSenders(t *testing.T) {
	g, _, c := serve(t, smtptest.Options{TLS: true}, smtp.TLS)
	ctx := context.Background()

	senders, err := c.Senders(ctx)
	g.E(err)
	g.Eq(senders, []string{user})

	c.Password = "wrong"
	_, err = c.Senders(ctx)
	g.Is(err, mailer.ErrRefused)

	// A name that is no address tells nothing.
	other, err := smtptest.Start(smtptest.Options{TLS: true, Username: "apikey", Password: password})
	g.E(err)
	g.Cleanup(other.Close)

	c.Port, c.Roots, c.Username, c.Password = other.Port, other.Roots, "apikey", password
	senders, err = c.Senders(ctx)
	g.E(err)
	g.Len(senders, 0)
}

func TestSettings(t *testing.T) {
	g := got.T(t)

	for host, port := range map[string]int{
		"smtp.example.org": 465, "mail.example.org": 587, "localhost": 25, "127.0.0.1": 1025, "::1": 465,
	} {
		want := map[int]string{465: smtp.TLS, 587: smtp.StartTLS}[port]
		if host == "localhost" || host == "127.0.0.1" || host == "::1" {
			want = smtp.None
		}

		g.Desc("%s:%d", host, port).Eq(smtp.SecurityOf(host, port), want)
		g.E(smtp.CheckHost(host))
	}

	for _, host := range []string{"", "smtp.example.org/x", "a b", "smtp.example.org:587", "-x", "user@example.org"} {
		g.Desc("%s", host).Err(smtp.CheckHost(host))
	}

	g.E(smtp.CheckSecurity(""))
	g.E(smtp.CheckSecurity(smtp.None))
	g.Has(smtp.CheckSecurity("ssl").Error(), `unknown security "ssl"`)
}
