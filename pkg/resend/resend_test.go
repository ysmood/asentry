package resend_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ysmood/asentry/pkg/mailer"
	"github.com/ysmood/asentry/pkg/resend"
	"github.com/ysmood/got"
)

const key = "re_secret"

// serve answers every request with h, and returns a client of it.
func serve(g got.G, h http.HandlerFunc) *resend.Client {
	s := httptest.NewServer(h)
	g.Cleanup(s.Close)

	return &resend.Client{Key: key, URL: s.URL}
}

func TestSend(t *testing.T) {
	g := got.T(t)

	var (
		req  *http.Request
		body []byte
	)

	c := serve(g, func(w http.ResponseWriter, r *http.Request) {
		req = r
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"id": "1"}`)
	})

	m := mailer.Email{From: "a <a@b.c>", To: []string{"d@e.f"}, Subject: "s", Text: "t", HTML: "<p>t</p>"}
	g.E(c.Send(context.Background(), "event-1", m))

	g.Eq(req.Method, http.MethodPost)
	g.Eq(req.URL.Path, "/emails")
	g.Eq(req.Header.Get("Authorization"), "Bearer "+key)
	g.Eq(req.Header.Get("Idempotency-Key"), "event-1")
	g.Has(req.Header.Get("User-Agent"), "asentry/")

	var sent mailer.Email

	g.E(json.Unmarshal(body, &sent))
	g.Eq(sent, m)
}

func TestSendErrors(t *testing.T) {
	g := got.T(t)

	var (
		code       int
		retryAfter string
		reply      string
	)

	c := serve(g, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", retryAfter)
		w.WriteHeader(code)
		_, _ = io.WriteString(w, reply)
	})

	send := func(status int, after, body string) error {
		code, retryAfter, reply = status, after, body

		return c.Send(context.Background(), "1", mailer.Email{})
	}

	// What the user has to change, in Resend's words.
	for status, message := range map[int]string{
		http.StatusBadRequest:   "API key is invalid",
		http.StatusUnauthorized: "API key is invalid",
		http.StatusForbidden:    "The b.c domain is not verified.",
	} {
		err := send(status, "", `{"name": "validation_error", "message": "`+message+`"}`)
		g.Desc("%d", status).Is(err, mailer.ErrRefused)
		g.Has(err.Error(), message)
	}

	var retry *mailer.RetryError

	err := send(http.StatusTooManyRequests, "2", `{"name": "rate_limit_exceeded", "message": "Too many"}`)
	g.True(errors.As(err, &retry))
	g.Eq(retry.After, 2*time.Second)
	g.Has(retry.Error(), "Too many")

	for _, status := range []int{http.StatusBadGateway, http.StatusConflict} {
		g.Desc("%d", status).True(errors.As(send(status, "", ""), &retry))
		g.Eq(retry.After, time.Duration(0))
	}

	for status, body := range map[int]string{
		http.StatusUnprocessableEntity: `{"name": "missing_required_field", "message": "no subject"}`,
		http.StatusConflict:            `{"name": "invalid_idempotent_request", "message": "modified"}`,
	} {
		err := send(status, "", body)
		g.Desc("%v", err).Err(err)

		var rejected *mailer.RejectedError

		g.Desc("%v", err).True(errors.As(err, &rejected))
	}
}

func TestSendUnreachable(t *testing.T) {
	g := got.T(t)

	s := httptest.NewServer(nil)
	s.Close() // nobody listens there anymore

	err := (&resend.Client{Key: key, URL: s.URL}).Send(context.Background(), "1", mailer.Email{})

	var retry *mailer.RetryError

	g.True(errors.As(err, &retry))
	g.False(strings.Contains(err.Error(), key))
}

func TestSenders(t *testing.T) {
	g := got.T(t)
	code, reply := http.StatusOK, `{"data": [{"name": "a.b", "status": "verified"}, {"name": "c.d", "status": "pending"}]}`

	c := serve(g, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		_, _ = io.WriteString(w, reply)
	})

	domains, err := c.Senders(context.Background())
	g.E(err)
	g.Eq(domains, []string{"a.b"})

	code, reply = http.StatusUnauthorized, `{"name": "restricted_api_key", "message": "This API key is restricted"}`

	_, err = c.Senders(context.Background())
	g.Is(err, mailer.ErrUnknown)

	code, reply = http.StatusBadRequest, `{"name": "validation_error", "message": "API key is invalid"}`

	_, err = c.Senders(context.Background())
	g.Is(err, mailer.ErrRefused)
}
