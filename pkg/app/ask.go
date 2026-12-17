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
	"github.com/ysmood/asentry/pkg/resend"
	"golang.org/x/term"
)

// askEmail asks the user for what c lacks to send emails.
func (a *App) askEmail(ctx context.Context, c *config.Config) error {
	if c.Ready() {
		return nil
	}

	in := bufio.NewReader(a.Stdin)

	if c.ResendKey == "" {
		a.infof("The emails are sent with Resend. Create an API key at https://resend.com/api-keys .")

		key, err := a.askSecret(in, "Resend API key: ")
		if err != nil {
			return err
		}

		if key == "" {
			return errors.New("no API key was given")
		}

		c.ResendKey = key
	}

	// This also finds out whether the key is any good, before asking for more.
	from, err := suggestFrom(ctx, c.ResendKey)
	if err != nil {
		return err
	}

	if len(c.To) == 0 {
		to, err := a.askAddress(in, "Email them to: ", "")
		if err != nil {
			return err
		}

		c.To = []string{to}
	}

	if c.From == "" {
		if strings.HasSuffix(from, "@"+resend.TestDomain+">") {
			a.infof("From %s, Resend only sends to the address of your own account.", resend.TestDomain)
		}

		if c.From, err = a.askAddress(in, fmt.Sprintf("Send them from [%s]: ", from), from); err != nil {
			return err
		}
	}

	return nil
}

// suggestFrom is an address the user of key can send from: at a domain of their
// own if they have one, and that can be told.
func suggestFrom(ctx context.Context, key string) (string, error) {
	const at = "asentry <%s@%s>"

	domains, err := resendClient(key).Domains(ctx)
	if errors.Is(err, resend.ErrRefused) {
		return "", &hintError{err, "Copy a key again, or create one, at https://resend.com/api-keys ."}
	}

	// After any other failure there are none. The key may only send, or the network
	// be down, which is no reason to stop.
	if len(domains) == 0 {
		return fmt.Sprintf(at, "onboarding", resend.TestDomain), nil
	}

	return fmt.Sprintf(at, "asentry", domains[0]), nil
}

// askAddress asks for an email address. An empty answer is for the one
// suggested, if any.
func (a *App) askAddress(in *bufio.Reader, prompt, suggested string) (string, error) {
	answer, err := a.ask(in, prompt)
	if err != nil {
		return "", err
	}

	if answer == "" {
		answer = suggested
	}

	if answer == "" {
		return "", errors.New("no email address was given")
	}

	return answer, config.CheckAddress(answer)
}

// askSecret asks for something that isn't shown as it is typed.
func (a *App) askSecret(in *bufio.Reader, prompt string) (string, error) {
	f, ok := a.Stdin.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return a.ask(in, prompt)
	}

	_, _ = io.WriteString(a.Stderr, prompt)

	b, err := term.ReadPassword(int(f.Fd()))

	a.infof("")

	return strings.TrimSpace(string(b)), err
}

func (a *App) ask(in *bufio.Reader, prompt string) (string, error) {
	_, _ = io.WriteString(a.Stderr, prompt)

	line, err := in.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}

	return strings.TrimSpace(line), nil
}
