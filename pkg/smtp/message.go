package smtp

import (
	"bytes"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"regexp"
	"strings"
	"time"

	"github.com/ysmood/asentry/pkg/mailer"
)

// unsafe is what can't be in the part of a Message-ID that asentry makes.
var unsafe = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// line is s as one line, as what a header has. Another line would be another
// header.
func line(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == '\r' || r == '\n' }), " ")
}

// addresses is who m is from, and who it is for: as mere addresses, and as a
// header has them.
func addresses(m mailer.Email) (sender *mail.Address, to, names []string, err error) {
	if sender, err = mail.ParseAddress(m.From); err != nil {
		return nil, nil, nil, fmt.Errorf("%q isn't an email address", m.From)
	}

	for _, t := range m.To {
		a, err := mail.ParseAddress(t)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("%q isn't an email address", t)
		}

		to, names = append(to, a.Address), append(names, a.String())
	}

	if len(to) == 0 {
		return nil, nil, nil, errors.New("the email is for nobody")
	}

	return sender, to, names, nil
}

// message is m as it is given to a mail server: who it is from and for, as mere
// addresses, and the email itself.
func message(id string, m mailer.Email, now time.Time) (from string, to []string, data []byte, err error) {
	sender, to, names, err := addresses(m)
	if err != nil {
		return "", nil, nil, err
	}

	var b bytes.Buffer

	body := multipart.NewWriter(&b)
	_, domain, _ := strings.Cut(sender.Address, "@")

	for _, h := range [][2]string{
		{"From", sender.String()},
		{"To", strings.Join(names, ", ")},
		{"Subject", mime.QEncoding.Encode("utf-8", line(m.Subject))},
		{"Date", now.Format(time.RFC1123Z)},
		{"Message-ID", "<" + unsafe.ReplaceAllString(id, "-") + "@" + domain + ">"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "multipart/alternative;\r\n boundary=\"" + body.Boundary() + "\""},
	} {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}

	b.WriteString("\r\n")

	// The one a mail program likes best is the last.
	for _, part := range [][2]string{{"text/plain", m.Text}, {"text/html", m.HTML}} {
		w, err := body.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {part[0] + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return "", nil, nil, err
		}

		// It keeps the lines as short as a mail server may want them.
		q := quotedprintable.NewWriter(w)
		if _, err := q.Write([]byte(part[1])); err != nil {
			return "", nil, nil, err
		}

		if err := q.Close(); err != nil {
			return "", nil, nil, err
		}
	}

	if err := body.Close(); err != nil {
		return "", nil, nil, err
	}

	return sender.Address, to, b.Bytes(), nil
}
