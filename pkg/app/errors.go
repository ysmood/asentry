package app

import (
	"errors"
	"fmt"

	"github.com/urfave/cli/v3"
	"github.com/ysmood/asentry/pkg/mailer"
)

// The exit codes are documented in the README.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

// usageError is a command that was typed wrong.
type usageError struct {
	message string
	hint    string
}

func (e *usageError) Error() string { return e.message }

// hintError adds to an error how to fix it.
type hintError struct {
	error

	hint string
}

func (e *hintError) Unwrap() error { return e.error }

// usage is the error of cmd having been typed wrong.
func usage(cmd *cli.Command, message string) *usageError {
	return &usageError{message, fmt.Sprintf("Run: %s --help", cmd.FullName())}
}

var (
	errNotReady = errors.New("asentry isn't set up to send emails")
	errNoClaude = errors.New("there is no claude on this machine")
)

func exitCodeOf(err error) int {
	if _, ok := errors.AsType[*usageError](err); ok {
		return exitUsage
	}

	return exitError
}

// hintOf is how to fix the error, empty when there is nothing to say.
func hintOf(err error) string {
	var (
		wrong *usageError
		hint  *hintError
	)

	switch {
	case errors.As(err, &wrong):
		return wrong.hint
	case errors.As(err, &hint):
		return hint.hint
	case errors.Is(err, errNotReady):
		return "Run: asentry setup"
	case errors.Is(err, mailer.ErrRefused):
		return "To change the key or the addresses, run: asentry setup --email"
	default:
		return ""
	}
}
