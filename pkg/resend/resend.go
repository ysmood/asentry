// Package resend sends emails with Resend (https://resend.com).
package resend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ysmood/asentry/pkg/version"
)

// DefaultURL is where Resend's API is.
const DefaultURL = "https://api.resend.com"

// TestDomain is a domain of Resend's own that anyone can send from, but only to
// the address of their account.
const TestDomain = "resend.dev"

// timeout bounds one request.
const timeout = 30 * time.Second

// ErrRefused is Resend not letting the user send: the key is wrong, say, or the
// domain isn't verified. No email will get through until the user changes that.
var ErrRefused = errors.New("resend refuses to send")

// ErrSendOnly is a key that is good for nothing but sending.
var ErrSendOnly = errors.New("the key can only send")

// RetryError is a failure that may pass: the same email can be sent again.
type RetryError struct {
	// After is how long Resend asked to wait first, 0 when it didn't say.
	After time.Duration
	Err   error
}

func (e *RetryError) Error() string { return e.Err.Error() }

func (e *RetryError) Unwrap() error { return e.Err }

// RejectedError is Resend not taking an email, which it won't however often it is
// sent.
type RejectedError struct{ Err error }

func (e *RejectedError) Error() string { return e.Err.Error() }

func (e *RejectedError) Unwrap() error { return e.Err }

// Email is an email to send.
type Email struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	Text    string   `json:"text"`
	HTML    string   `json:"html"`
}

// Client is a user of Resend's API.
type Client struct {
	// Key is the API key. It is a secret, which no error repeats.
	Key string
	// URL is where the API is, DefaultURL when empty.
	URL string
}

// Send sends m. An email with the id of one sent within a day isn't sent again,
// so one whose answer got lost can be sent once more. An error that isn't a
// *RejectedError may pass, or like ErrRefused, the user may do something about it.
func (c *Client) Send(ctx context.Context, id string, m Email) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}

	_, err = c.call(ctx, http.MethodPost, "/emails", id, b)

	return err
}

// Domains lists the domains the user can send from. The error is ErrSendOnly for
// a key that isn't allowed to know.
func (c *Client) Domains(ctx context.Context) ([]string, error) {
	b, err := c.call(ctx, http.MethodGet, "/domains", "", nil)
	if err != nil {
		return nil, err
	}

	var list struct {
		Data []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"data"`
	}

	if err := json.Unmarshal(b, &list); err != nil {
		return nil, err
	}

	var names []string

	for _, d := range list.Data {
		if d.Status == "verified" {
			names = append(names, d.Name)
		}
	}

	return names, nil
}

func (c *Client) call(ctx context.Context, method, path, id string, body []byte) ([]byte, error) {
	base := c.URL
	if base == "" {
		base = DefaultURL
	}

	req, err := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Content-Type", "application/json")
	// Resend turns away requests without one.
	req.Header.Set("User-Agent", "asentry/"+strings.TrimPrefix(version.Describe(), "v"))

	if id != "" {
		req.Header.Set("Idempotency-Key", id)
	}

	res, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, &RetryError{Err: err}
	}

	defer func() { _ = res.Body.Close() }()

	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, &RetryError{Err: err}
	}

	return b, result(res, b)
}

// result is what the answer to a request means.
func result(res *http.Response, body []byte) error {
	code := res.StatusCode
	if code >= 200 && code < 300 {
		return nil
	}

	var e struct {
		Name    string `json:"name"`
		Message string `json:"message"`
	}

	if json.Unmarshal(body, &e) != nil || e.Message == "" {
		e.Message = res.Status
	}

	err := fmt.Errorf("resend: %s", e.Message)

	switch {
	case e.Name == "restricted_api_key" && code == http.StatusUnauthorized:
		return ErrSendOnly
	// A wrong key is answered with 400 or 401, depending on what was asked for.
	case code == http.StatusUnauthorized, code == http.StatusForbidden, strings.Contains(e.Message, "API key"):
		return fmt.Errorf("%w: %s", ErrRefused, e.Message)
	// An email with this id was taken before, when asentry rendered it otherwise.
	case e.Name == "invalid_idempotent_request",
		code == http.StatusBadRequest, code == http.StatusRequestEntityTooLarge, code == http.StatusUnprocessableEntity:
		return &RejectedError{err}
	}

	seconds, _ := strconv.ParseFloat(res.Header.Get("Retry-After"), 64)

	return &RetryError{After: time.Duration(seconds * float64(time.Second)), Err: err}
}
