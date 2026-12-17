package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/mailer"
	"github.com/ysmood/asentry/pkg/resend"
	"github.com/ysmood/asentry/pkg/ses"
	"golang.org/x/term"
)

// providerNames is what the services call themselves.
var providerNames = map[string]string{config.Resend: "Resend", config.SES: "Amazon SES"}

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
		q.infof("The emails can be sent with:\n  1. Resend, https://resend.com\n  2. Amazon SES, https://aws.amazon.com/ses")

		answer, err := q.text("Which one", "1")
		if err != nil {
			return err
		}

		switch strings.ToLower(answer) {
		case "1", config.Resend:
			c.Provider = config.Resend
		case "2", config.SES:
			c.Provider = config.SES
		default:
			return fmt.Errorf("%q is neither 1 nor 2", answer)
		}
	}

	if c.Provider == config.SES {
		return q.sesKey(c)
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

// suggestFrom is an address the user can send from: at a domain of their own if
// they have one. Empty when there is none, or that can't be told.
func (q *asker) suggestFrom(ctx context.Context, c config.Config) (string, error) {
	senders, err := mailerOf(c).Senders(ctx)
	if errors.Is(err, mailer.ErrRefused) {
		hint := "Copy a key again, or create one, at https://resend.com/api-keys ."
		if c.Provider == config.SES {
			hint = "Check the access key ID and the secret, or create another key, at https://console.aws.amazon.com/iam ."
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
	case err == nil:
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
