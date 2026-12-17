// Package mailer is what the services that send emails have in common.
package mailer

import (
	"context"
	"errors"
	"time"
)

// Email is an email to send.
type Email struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	// Text and HTML are the same body, for one kind of reader each.
	Text string `json:"text"`
	HTML string `json:"html"`
}

// Mailer is a user's account with a service that sends emails.
type Mailer interface {
	// Send sends m. The id is the same each time an email is tried, for a service
	// that can tell by it that it got the email before. An error that isn't a
	// *RejectedError may pass, or like ErrRefused, the user may do something about
	// it.
	Send(ctx context.Context, id string, m Email) error
	// Senders lists what the user may send from: domains, and addresses. The error
	// is ErrRefused for a wrong key, and ErrUnknown for one that isn't allowed to
	// know.
	Senders(ctx context.Context) ([]string, error)
}

// ErrRefused is a service not letting the user send: the key is wrong, say, or
// the sender isn't verified. No email will get through until the user changes
// that.
var ErrRefused = errors.New("not allowed to send")

// ErrUnknown is a key that can't tell what the user may send from.
var ErrUnknown = errors.New("the key isn't allowed to tell")

// RetryError is a failure that may pass: the same email can be sent again.
type RetryError struct {
	// After is how long the service asked to wait first, 0 when it didn't say.
	After time.Duration
	Err   error
}

func (e *RetryError) Error() string { return e.Err.Error() }

func (e *RetryError) Unwrap() error { return e.Err }

// RejectedError is a service not taking an email, which it won't however often it
// is sent.
type RejectedError struct{ Err error }

func (e *RejectedError) Error() string { return e.Err.Error() }

func (e *RejectedError) Unwrap() error { return e.Err }
