// Package ses sends emails with Amazon SES (https://aws.amazon.com/ses).
package ses

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/ysmood/asentry/pkg/mailer"
	"github.com/ysmood/asentry/pkg/version"
)

// DefaultRegion is the region suggested to a user.
const DefaultRegion = "us-east-1"

// timeout bounds one request.
const timeout = 30 * time.Second

// Client is a user of SES's API.
type Client struct {
	// KeyID and Secret are an access key of AWS. The secret is one: no error repeats
	// it.
	KeyID, Secret string
	// Region is where the user's SES is. What is verified in one isn't in others.
	Region string
	// URL is where the API is, the region's when empty.
	URL string
}

// CheckKeyID says what is wrong with the ID of an access key.
func CheckKeyID(id string) error {
	if strings.HasPrefix(id, "ASIA") {
		return errors.New("this access key is a temporary one, which expires: create one of an IAM user")
	}

	if !regexp.MustCompile(`^[A-Z0-9]{16,128}$`).MatchString(id) {
		return errors.New("an AWS access key ID is capital letters and digits, such as AKIAIOSFODNN7EXAMPLE")
	}

	return nil
}

// CheckRegion says what is wrong with the name of a region. It becomes a part of
// the URL the key is used with.
func CheckRegion(region string) error {
	if !regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-[0-9]+$`).MatchString(region) {
		return fmt.Errorf("%q isn't an AWS region, such as %s", region, DefaultRegion)
	}

	return nil
}

// content is a text in an email. The names of SES's JSON are capitalized, as the
// ones of Go's fields are.
type content struct {
	Data    string
	Charset string
}

func utf8(s string) content { return content{Data: s, Charset: "UTF-8"} }

// Send implements mailer.Mailer. SES has no use for the id: an email whose answer
// got lost arrives twice.
func (c *Client) Send(ctx context.Context, _ string, m mailer.Email) error {
	b, err := json.Marshal(map[string]any{
		"FromEmailAddress": m.From,
		"Destination":      map[string]any{"ToAddresses": m.To},
		"Content": map[string]any{"Simple": map[string]any{
			"Subject": utf8(m.Subject),
			"Body":    map[string]any{"Text": utf8(m.Text), "Html": utf8(m.HTML)},
		}},
	})
	if err != nil {
		return err
	}

	_, err = c.call(ctx, http.MethodPost, "/v2/email/outbound-emails", b)

	return err
}

// Senders implements mailer.Mailer.
func (c *Client) Senders(ctx context.Context) ([]string, error) {
	b, err := c.call(ctx, http.MethodGet, "/v2/email/identities", nil)
	if err != nil {
		return nil, err
	}

	var list struct {
		EmailIdentities []struct {
			IdentityName   string
			SendingEnabled bool
		}
	}

	if err := json.Unmarshal(b, &list); err != nil {
		return nil, err
	}

	var names []string

	for _, i := range list.EmailIdentities {
		if i.SendingEnabled {
			names = append(names, i.IdentityName)
		}
	}

	return names, nil
}

func (c *Client) url() string {
	if c.URL != "" {
		return c.URL
	}

	domain := "amazonaws.com"
	if strings.HasPrefix(c.Region, "cn-") {
		domain += ".cn"
	}

	return "https://email." + c.Region + "." + domain
}

func (c *Client) call(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.url()+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "asentry/"+strings.TrimPrefix(version.Describe(), "v"))
	sign(req, body, c.KeyID, c.Secret, c.Region, "ses", time.Now())

	res, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, &mailer.RetryError{Err: err}
	}

	defer func() { _ = res.Body.Close() }()

	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, &mailer.RetryError{Err: err}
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
		Message string `json:"message"`
	}

	if json.Unmarshal(body, &e) != nil || e.Message == "" {
		e.Message = res.Status
	}

	// As in "BadRequestException:http://internal.amazon.com/...".
	kind, _, _ := strings.Cut(res.Header.Get("X-Amzn-Errortype"), ":")
	refused := fmt.Errorf("ses: %w: %s", mailer.ErrRefused, e.Message)
	err := fmt.Errorf("ses: %s", e.Message)

	switch {
	case kind == "AccessDeniedException" && res.Request.Method == http.MethodGet:
		return mailer.ErrUnknown
	case code == http.StatusForbidden, kind == "MailFromDomainNotVerifiedException",
		kind == "AccountSuspendedException", kind == "SendingPausedException", kind == "NotFoundException",
		// This is also what an unverified address is answered with.
		kind == "MessageRejected" && strings.Contains(e.Message, "not verified"):
		return refused
	case kind == "BadRequestException", kind == "MessageRejected":
		return &mailer.RejectedError{Err: err}
	}

	return &mailer.RetryError{Err: err}
}
