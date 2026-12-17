package ses_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ysmood/asentry/pkg/mailer"
	"github.com/ysmood/asentry/pkg/ses"
	"github.com/ysmood/got"
)

const secret = "aws-secret"

// serve answers every request with h, and returns a client of it.
func serve(g got.G, h http.HandlerFunc) *ses.Client {
	s := httptest.NewServer(h)
	g.Cleanup(s.Close)

	return &ses.Client{KeyID: "AKIAIOSFODNN7EXAMPLE", Secret: secret, Region: "eu-west-1", URL: s.URL}
}

func TestSend(t *testing.T) {
	g := got.T(t)

	var (
		req  *http.Request
		body map[string]any
	)

	c := serve(g, func(w http.ResponseWriter, r *http.Request) {
		req = r
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, `{"MessageId": "1"}`)
	})

	g.E(c.Send(context.Background(), "", mailer.Email{
		From: "a <a@b.c>", To: []string{"d@e.f"}, Subject: "s", Text: "t", HTML: "<p>t</p>",
	}))

	g.Eq(req.Method, http.MethodPost)
	g.Eq(req.URL.Path, "/v2/email/outbound-emails")
	g.Has(req.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/")
	g.Has(req.Header.Get("Authorization"), "/eu-west-1/ses/aws4_request, SignedHeaders=content-type;host;x-amz-date,")

	utf8 := func(s string) map[string]any { return map[string]any{"Data": s, "Charset": "UTF-8"} }
	g.Eq(body, map[string]any{
		"FromEmailAddress": "a <a@b.c>",
		"Destination":      map[string]any{"ToAddresses": []any{"d@e.f"}},
		"Content": map[string]any{"Simple": map[string]any{
			"Subject": utf8("s"),
			"Body":    map[string]any{"Text": utf8("t"), "Html": utf8("<p>t</p>")},
		}},
	})
}

func TestSendErrors(t *testing.T) {
	g := got.T(t)

	var (
		code          int
		kind, message string
	)

	c := serve(g, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Amzn-Errortype", kind+":http://internal.amazon.com/coral/com.amazonaws.ses/")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, `{"message": "`+message+`"}`)
	})

	const refused, rejected, retry = "refused", "rejected", "retry"

	for _, tc := range []struct {
		code                int
		kind, message, want string
	}{
		{http.StatusForbidden, "UnrecognizedClientException", "The security token is invalid.", refused},
		{http.StatusForbidden, "AccessDeniedException", "not authorized to perform ses:SendEmail", refused},
		{http.StatusBadRequest, "MailFromDomainNotVerifiedException", "not verified", refused},
		{http.StatusBadRequest, "SendingPausedException", "paused", refused},
		{http.StatusBadRequest, "MessageRejected", "Email address is not verified.", refused},
		{http.StatusBadRequest, "MessageRejected", "It has a virus.", rejected},
		{http.StatusBadRequest, "BadRequestException", "Missing subject", rejected},
		{http.StatusBadRequest, "LimitExceededException", "quota", retry},
		{http.StatusTooManyRequests, "TooManyRequestsException", "slow down", retry},
		{http.StatusInternalServerError, "InternalFailure", "oops", retry},
	} {
		code, kind, message = tc.code, tc.kind, tc.message
		err := c.Send(context.Background(), "", mailer.Email{})

		var (
			passes   *mailer.RetryError
			hopeless *mailer.RejectedError
			is       string
		)

		switch {
		case errors.Is(err, mailer.ErrRefused):
			is = refused
		case errors.As(err, &hopeless):
			is = rejected
		case errors.As(err, &passes):
			is = retry
		}

		g.Desc("%v", tc).Eq(is, tc.want)
		g.Desc("%v", tc).Has(err.Error(), tc.message)
	}
}

func TestSenders(t *testing.T) {
	g := got.T(t)
	denied := false

	c := serve(g, func(w http.ResponseWriter, _ *http.Request) {
		if denied {
			w.Header().Set("X-Amzn-Errortype", "AccessDeniedException")
			w.WriteHeader(http.StatusForbidden)

			return
		}

		_, _ = io.WriteString(w, `{"EmailIdentities": [
			{"IdentityType": "DOMAIN", "IdentityName": "a.b", "SendingEnabled": true},
			{"IdentityType": "DOMAIN", "IdentityName": "pending.b", "SendingEnabled": false},
			{"IdentityType": "EMAIL_ADDRESS", "IdentityName": "c@d.e", "SendingEnabled": true}]}`)
	})

	senders, err := c.Senders(context.Background())
	g.E(err)
	g.Eq(senders, []string{"a.b", "c@d.e"})

	denied = true

	_, err = c.Senders(context.Background())
	g.Is(err, mailer.ErrUnknown)
}

func TestUnreachable(t *testing.T) {
	g := got.T(t)

	s := httptest.NewServer(nil)
	s.Close() // nobody listens there anymore

	err := (&ses.Client{Secret: secret, URL: s.URL}).Send(context.Background(), "", mailer.Email{})

	var retry *mailer.RetryError

	g.True(errors.As(err, &retry))
	g.False(strings.Contains(err.Error(), secret))
}

func TestChecks(t *testing.T) {
	g := got.T(t)

	g.E(ses.CheckKeyID("AKIAIOSFODNN7EXAMPLE"))

	for _, id := range []string{"", "akiaiosfodnn7example", "AKIA", "ASIAIOSFODNN7EXAMPLE"} {
		g.Desc("%q", id).Err(ses.CheckKeyID(id))
	}

	for _, r := range []string{"us-east-1", "ap-northeast-1", "us-gov-west-1", "cn-north-1"} {
		g.Desc("%q", r).E(ses.CheckRegion(r))
	}

	for _, r := range []string{"", "us", "us-east-1.evil.example", "us-east-1/", "US-EAST-1"} {
		g.Desc("%q", r).Err(ses.CheckRegion(r))
	}
}
