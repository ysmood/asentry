// Package smtp sends emails through a mail server, with SMTP.
package smtp

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/mail"
	netsmtp "net/smtp"
	"net/textproto"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ysmood/asentry/pkg/mailer"
)

// DefaultPort is the port mail programs submit emails at.
const DefaultPort = 587

// tlsPort is the port servers take emails at with TLS from the start.
const tlsPort = 465

// How a connection is kept private.
const (
	// TLS is from the start.
	TLS = "tls"
	// StartTLS is once connected, before anything else is said.
	StartTLS = "starttls"
	// None is not at all, as for a server on the same machine.
	None = "none"
)

// timeout bounds the sending of one email.
const timeout = time.Minute

// Client is a user of a mail server.
type Client struct {
	Host string
	Port int
	// Username and Password are the user's at the server, which is asked for none
	// when the name is empty. The password is a secret, which no error repeats.
	Username, Password string
	// Security is TLS, StartTLS or None. When empty, see SecurityOf.
	Security string
	// Roots are the authorities whose word a server's certificate is taken on, the
	// system's when nil.
	Roots *x509.CertPool
}

// CheckHost says what is wrong with the name of a server.
func CheckHost(host string) error {
	if net.ParseIP(host) == nil && !regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$`).MatchString(host) {
		return fmt.Errorf("%q isn't the name of a mail server, such as smtp.example.org", host)
	}

	return nil
}

// CheckSecurity says what is wrong with a Security.
func CheckSecurity(security string) error {
	if !slices.Contains([]string{"", TLS, StartTLS, None}, security) {
		return fmt.Errorf("unknown security %q, it must be %s, %s or %s", security, TLS, StartTLS, None)
	}

	return nil
}

// SecurityOf is how the connection to a server is kept private when the user
// didn't say: what is usual at the port, and not at all on the machine itself,
// which nothing leaves.
func SecurityOf(host string, port int) string {
	switch {
	case local(host):
		return None
	case port == tlsPort:
		return TLS
	}

	return StartTLS
}

// local reports whether host is this machine.
func local(host string) bool {
	ip := net.ParseIP(host)

	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

// Send implements mailer.Mailer. A mail server has no use for the id but to tell
// the email by: one whose answer got lost arrives twice, with the same
// Message-ID.
func (c *Client) Send(ctx context.Context, id string, m mailer.Email) error {
	from, to, data, err := message(id, m, time.Now())
	if err != nil {
		return &mailer.RejectedError{Err: fmt.Errorf("smtp: %w", err)}
	}

	server, hangUp, err := c.connect(ctx)
	if err != nil {
		return err
	}

	defer hangUp()

	// A sender the server doesn't allow is for the user to see to.
	if err := server.Mail(from); err != nil {
		return failed(err, refused)
	}

	for _, t := range to {
		if err := server.Rcpt(t); err != nil {
			return failed(err, rejected)
		}
	}

	w, err := server.Data()
	if err != nil {
		return failed(err, rejected)
	}

	if _, err := w.Write(data); err != nil {
		return failed(err, rejected)
	}

	if err := w.Close(); err != nil {
		return failed(err, rejected)
	}

	_ = server.Quit() // it has the email

	return nil
}

// Senders implements mailer.Mailer. A mail server can't tell, but most take
// emails from the address that is the user's name.
func (c *Client) Senders(ctx context.Context) ([]string, error) {
	server, hangUp, err := c.connect(ctx)
	if err != nil {
		return nil, err
	}

	defer hangUp()

	_ = server.Quit()

	if a, err := mail.ParseAddress(c.Username); err == nil && a.Name == "" {
		return []string{a.Address}, nil
	}

	return nil, nil
}

// connect is the server, ready to take an email of the user's, and what ends the
// connection.
func (c *Client) connect(ctx context.Context) (*netsmtp.Client, func(), error) {
	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))

	conn, err := (&net.Dialer{Timeout: timeout}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, nil, failed(err, nil)
	}

	_ = conn.SetDeadline(time.Now().Add(timeout))

	// Closing it twice does no harm.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	hangUp := func() {
		stop()

		_ = conn.Close()
	}

	server, err := c.greet(conn)
	if err != nil {
		hangUp()

		if ctx.Err() != nil {
			err = &mailer.RetryError{Err: ctx.Err()} // which is why it was closed
		}

		return nil, nil, err
	}

	return server, hangUp, nil
}

// greet does what comes before an email on a new connection.
func (c *Client) greet(conn net.Conn) (*netsmtp.Client, error) {
	security := c.Security
	if security == "" {
		security = SecurityOf(c.Host, c.Port)
	}

	config := &tls.Config{ServerName: c.Host, RootCAs: c.Roots, MinVersion: tls.VersionTLS12}

	if security == TLS {
		conn = tls.Client(conn, config)
	}

	server, err := netsmtp.NewClient(conn, c.Host)
	if err != nil {
		return nil, failed(err, nil)
	}

	if security == StartTLS {
		// Not without, or anyone on the way could have the server not offer it.
		if ok, _ := server.Extension("STARTTLS"); !ok {
			return nil, refused(errors.New("the server doesn't offer STARTTLS at this port"))
		}

		if err := server.StartTLS(config); err != nil {
			return nil, failed(err, nil)
		}
	}

	if c.Username == "" {
		return server, nil
	}

	var auth = netsmtp.PlainAuth("", c.Username, c.Password, c.Host)

	// Some servers know only the older way.
	if _, ways := server.Extension("AUTH"); !hasWord(ways, "PLAIN") && hasWord(ways, "LOGIN") {
		auth = &login{username: c.Username, password: c.Password}
	}

	if err := server.Auth(auth); err != nil {
		// What isn't the server's answer is that it can't be asked, as without TLS.
		if _, isAnswer := errors.AsType[*textproto.Error](err); !isAnswer && !lost(err) {
			return nil, refused(err)
		}

		return nil, failed(err, refused)
	}

	return server, nil
}

func hasWord(words, word string) bool {
	return slices.Contains(strings.Fields(strings.ToUpper(words)), word)
}

// login is the way to tell a server who the user is that it calls LOGIN, which
// has no standard.
type login struct{ username, password string }

// Start implements smtp.Auth.
func (l *login) Start(server *netsmtp.ServerInfo) (string, []byte, error) {
	if !server.TLS && !local(server.Name) {
		return "", nil, errors.New("unencrypted connection")
	}

	return "LOGIN", nil, nil
}

// Next implements smtp.Auth.
func (l *login) Next(asked []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}

	switch strings.ToLower(strings.TrimSuffix(strings.TrimSpace(string(asked)), ":")) {
	case "username":
		return []byte(l.username), nil
	case "password":
		return []byte(l.password), nil
	}

	return nil, errors.New("the server asks for something else than a user name and a password")
}

// said is err as the server put it, if it is an answer of the server, which can
// be of many lines.
func said(err error) error {
	if answer, ok := errors.AsType[*textproto.Error](err); ok {
		return fmt.Errorf("%d %s", answer.Code, line(answer.Msg))
	}

	return err
}

// refused is an error the user has to see to.
func refused(err error) error {
	return fmt.Errorf("smtp: %w: %s", mailer.ErrRefused, said(err).Error())
}

// rejected is an error of an email the server will never take.
func rejected(err error) error {
	return &mailer.RejectedError{Err: fmt.Errorf("smtp: %w", said(err))}
}

// lost reports whether err is of the connection, not of what was said on it.
func lost(err error) bool {
	_, isNet := errors.AsType[net.Error](err)

	return isNet || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed)
}

// failed is what an error means: it may pass, unless the server said that it
// won't, which is what hopeless makes of it. Without that it may always pass.
func failed(err error, hopeless func(error) error) error {
	const never = 500 // and above

	if answer, ok := errors.AsType[*textproto.Error](err); ok && answer.Code >= never && hopeless != nil {
		return hopeless(err)
	}

	return &mailer.RetryError{Err: fmt.Errorf("smtp: %w", said(err))}
}
