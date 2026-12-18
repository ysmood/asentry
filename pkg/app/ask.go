package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/mailer"
	"github.com/ysmood/asentry/pkg/resend"
	"github.com/ysmood/asentry/pkg/ses"
	"github.com/ysmood/asentry/pkg/smtp"
	"golang.org/x/term"
)

// providerNames is what the services call themselves.
var providerNames = map[string]string{
	config.Resend: "Resend", config.SES: "Amazon SES", config.SMTP: "your mail server",
}

// asker asks the user for what the settings lack.
type asker struct {
	*App

	in *bufio.Reader
}

// askEmail asks the user for what c lacks to send emails.
func (a *App) askEmail(ctx context.Context, c *config.Config) error {
	if c.Ready() {
		return nil
	}

	q := &asker{App: a, in: bufio.NewReader(a.Stdin)}

	if !c.HasKey() {
		if err := q.key(c); err != nil {
			return err
		}
	}

	// This also finds out whether the key is any good, before asking for more.
	from, err := q.suggestFrom(ctx, *c)
	if err != nil {
		return err
	}

	if len(c.To) == 0 {
		to, err := q.address("Email them to", "")
		if err != nil {
			return err
		}

		c.To = []string{to}
	}

	if c.From == "" {
		if c.From, err = q.address("Send them from", from); err != nil {
			return err
		}
	}

	return nil
}

// key asks which service to use, and for the key to it.
func (q *asker) key(c *config.Config) error {
	if c.Provider == "" {
		q.infof("The emails can be sent with:\n  1. Resend, https://resend.com\n" +
			"  2. Amazon SES, https://aws.amazon.com/ses\n  3. A mail server you have an account with, by SMTP")

		answer, err := q.text("Which one", "1")
		if err != nil {
			return err
		}

		switch strings.ToLower(answer) {
		case "1", config.Resend:
			c.Provider = config.Resend
		case "2", config.SES:
			c.Provider = config.SES
		case "3", config.SMTP:
			c.Provider = config.SMTP
		default:
			return fmt.Errorf("%q is none of 1, 2 and 3", answer)
		}
	}

	switch c.Provider {
	case config.SES:
		return q.sesKey(c)
	case config.SMTP:
		return q.smtpKey(c)
	}

	q.infof("Create an API key at https://resend.com/api-keys .")

	key, err := q.secret("Resend API key")
	if err != nil {
		return err
	}

	if key == "" {
		return errors.New("no API key was given")
	}

	c.ResendKey = key

	return nil
}

func (q *asker) sesKey(c *config.Config) error {
	q.infof("Create an access key of an IAM user that is allowed ses:SendEmail, at\n" +
		"https://console.aws.amazon.com/iam .\n" +
		"With ses:ListEmailIdentities allowed too, setup can suggest a sender.")

	id, err := q.text("AWS access key ID", "")
	if err != nil {
		return err
	}

	if err := ses.CheckKeyID(id); err != nil {
		return err
	}

	secret, err := q.secret("AWS secret access key")
	if err != nil {
		return err
	}

	if secret == "" {
		return errors.New("no secret access key was given")
	}

	region, err := q.text("AWS region", ses.DefaultRegion)
	if err != nil {
		return err
	}

	c.SES = &config.SESAccess{AccessKeyID: id, SecretAccessKey: secret, Region: region}

	return ses.CheckRegion(region)
}

func (q *asker) smtpKey(c *config.Config) error {
	q.infof("It takes what a mail program is given to send with. Some services, such as Gmail, want a\n" +
		"password made for the program, an app password, instead of your own.")

	server, err := q.text("SMTP server, with :port if it isn't "+strconv.Itoa(smtp.DefaultPort), "")
	if err != nil {
		return err
	}

	a := &config.SMTPAccess{Host: server, Port: smtp.DefaultPort}

	if host, port, err := net.SplitHostPort(server); err == nil {
		if a.Port, err = strconv.Atoi(port); err != nil || a.Port < 1 {
			return fmt.Errorf("%q isn't a port", port)
		}

		a.Host = host
	}

	if err := smtp.CheckHost(a.Host); err != nil {
		return err
	}

	if a.Username, err = q.text("User name, if the server asks for one", ""); err != nil {
		return err
	}

	if a.Username != "" {
		if a.Password, err = q.secret("Password"); err != nil {
			return err
		}

		if a.Password == "" {
			return errors.New("no password was given")
		}
	}

	c.SMTP = a

	return nil
}

// suggestFrom is an address the user can send from: at a domain of their own if
// they have one. Empty when there is none, or that can't be told.
func (q *asker) suggestFrom(ctx context.Context, c config.Config) (string, error) {
	senders, err := mailerOf(c).Senders(ctx)
	if errors.Is(err, mailer.ErrRefused) {
		hint := "Copy a key again, or create one, at https://resend.com/api-keys ."

		switch c.Provider {
		case config.SES:
			hint = "Check the access key ID and the secret, or create another key, at https://console.aws.amazon.com/iam ."
		case config.SMTP:
			hint = "Check the server, the user name and the password, which may have to be an app password."
		}

		return "", &hintError{err, hint}
	}

	// After any other failure there are none. The key may only send, or the network
	// be down, which is no reason to stop.
	for _, s := range senders {
		if !strings.Contains(s, "@") {
			return "asentry <asentry@" + s + ">", nil
		}
	}

	switch {
	case len(senders) > 0:
		return "asentry <" + senders[0] + ">", nil
	case c.Provider == config.Resend:
		q.infof("From %s, Resend only sends to the address of your own account.", resend.TestDomain)

		return "asentry <onboarding@" + resend.TestDomain + ">", nil
	case c.Provider == config.SMTP && err != nil:
		// Which a typo does too.
		q.infof("The mail server can't be reached now: %v", err)
	case c.Provider == config.SES && err == nil:
		q.infof("SES has no verified domain or address of yours in %s to send from yet.", c.SES.Region)
	}

	return "", nil
}

// address asks for an email address.
func (q *asker) address(prompt, suggested string) (string, error) {
	answer, err := q.text(prompt, suggested)
	if err != nil {
		return "", err
	}

	if answer == "" {
		return "", errors.New("no email address was given")
	}

	return answer, config.CheckAddress(answer)
}

// text asks for something. An empty answer is for what is suggested, if anything.
func (q *asker) text(prompt, suggested string) (string, error) {
	if suggested != "" {
		prompt += " [" + suggested + "]"
	}

	_, _ = io.WriteString(q.Stderr, prompt+": ")

	line, err := q.in.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}

	if line = strings.TrimSpace(line); line == "" {
		return suggested, nil
	}

	return line, nil
}

// secret asks for something that isn't shown as it is typed.
func (q *asker) secret(prompt string) (string, error) {
	f, ok := q.Stdin.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return q.text(prompt, "")
	}

	_, _ = io.WriteString(q.Stderr, prompt+": ")

	b, err := term.ReadPassword(int(f.Fd()))

	q.infof("")

	return strings.TrimSpace(string(b)), err
}
