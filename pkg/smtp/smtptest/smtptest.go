// Package smtptest is a mail server for tests, which keeps the emails it is
// given.
package smtptest

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"io"
	"math/big"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ysmood/asentry/pkg/mailer"
)

// Host is where a Server listens.
const Host = "127.0.0.1"

// Options is what a server is like.
type Options struct {
	// TLS is whether it speaks TLS from the start, and StartTLS whether it offers
	// to once connected.
	TLS, StartTLS bool
	// Username and Password are of the only user, whom it asks for unless the name
	// is empty.
	Username, Password string
	// Ways are how it lets the user say who they are, PLAIN and LOGIN when nil.
	Ways []string
}

// Server is a mail server.
type Server struct {
	// Port is where it listens, at Host.
	Port int
	// Roots are the authorities of its certificate.
	Roots *x509.CertPool
	// Emails are the ones it was given.
	Emails chan Email

	options  Options
	listener net.Listener
	tls      *tls.Config

	mu      sync.Mutex
	answers map[string]string
}

// Email is an email as a server gets it.
type Email struct {
	// From and To are the addresses it was told the email is from and for.
	From string
	To   []string
	// Data is the email itself.
	Data []byte
}

// Start starts a server, which runs until it is closed.
func Start(o Options) (*Server, error) {
	if o.Ways == nil {
		o.Ways = []string{"PLAIN", "LOGIN"}
	}

	s := &Server{Emails: make(chan Email, 100), options: o, answers: map[string]string{}}

	if err := s.certify(); err != nil {
		return nil, err
	}

	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", Host+":0")
	if err != nil {
		return nil, err
	}

	s.listener = l
	s.Port = l.Addr().(*net.TCPAddr).Port //nolint:forcetypeassert // it listens with TCP

	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}

			go s.serve(conn)
		}
	}()

	return s, nil
}

// Close stops the server.
func (s *Server) Close() { _ = s.listener.Close() }

// Answer has the server answer a command, like RCPT, with the line given instead
// of doing it, until that is empty.
func (s *Server) Answer(command, line string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.answers[command] = line
}

func (s *Server) answer(command string) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.answers[command]
}

// certify gives the server a certificate of its own making.
func (s *Server) certify() error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "smtptest"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP(Host)},
		IsCA:         true, BasicConstraintsValid: true,
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return err
	}

	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return err
	}

	s.Roots = x509.NewCertPool()
	s.Roots.AddCert(cert)
	s.tls = &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
		MinVersion:   tls.VersionTLS12,
	}

	return nil
}

// session is one connection.
type session struct {
	*Server

	conn    net.Conn
	text    *textproto.Conn
	private bool // whether it speaks TLS
	known   bool // whether the user said who they are
	email   Email
}

func (s *Server) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()

	_ = conn.SetDeadline(time.Now().Add(time.Minute))

	c := &session{Server: s, conn: conn}

	if s.options.TLS {
		c.conn, c.private = tls.Server(conn, s.tls), true
	}

	c.text = textproto.NewConn(c.conn)

	if c.say("220 smtptest ESMTP") != nil {
		return
	}

	for {
		line, err := c.text.ReadLine()
		if err != nil {
			return
		}

		command, rest, _ := strings.Cut(line, " ")
		command = strings.ToUpper(command)

		if answer := s.answer(command); answer != "" {
			err = c.say(answer)
		} else {
			err = c.do(command, rest)
		}

		if err != nil {
			return
		}
	}
}

func (c *session) say(line string) error { return c.text.PrintfLine("%s", line) }

// do does what the user asks for. An error ends the session.
func (c *session) do(command, rest string) error {
	switch command {
	case "EHLO":
		return c.offer()
	case "STARTTLS":
		if err := c.say("220 Go ahead"); err != nil {
			return err
		}

		c.conn, c.private = tls.Server(c.conn, c.tls), true
		c.text = textproto.NewConn(c.conn)

		return nil
	case "AUTH":
		return c.auth(rest)
	case "MAIL":
		if c.options.Username != "" && !c.known {
			return c.say("530 5.7.0 Authentication required")
		}

		c.email = Email{From: address(rest)}
	case "RCPT":
		c.email.To = append(c.email.To, address(rest))
	case "DATA":
		if err := c.say("354 Go ahead"); err != nil {
			return err
		}

		data, err := io.ReadAll(c.text.DotReader())
		if err != nil {
			return err
		}

		c.email.Data = data
		c.Emails <- c.email
	case "QUIT":
		_ = c.say("221 Bye")

		return io.EOF
	}

	return c.say("250 OK")
}

// offer says what the server can do.
func (c *session) offer() error {
	lines := []string{"smtptest", "8BITMIME"}

	if c.options.StartTLS && !c.private {
		lines = append(lines, "STARTTLS")
	}

	if c.options.Username != "" {
		lines = append(lines, "AUTH "+strings.Join(c.options.Ways, " "))
	}

	for i, l := range lines {
		sep := "-"
		if i == len(lines)-1 {
			sep = " "
		}

		if err := c.say("250" + sep + l); err != nil {
			return err
		}
	}

	return nil
}

// ask asks the user for something, in base64 as all of it is.
func (c *session) ask(question string) (string, error) {
	if err := c.say("334 " + base64.StdEncoding.EncodeToString([]byte(question))); err != nil {
		return "", err
	}

	line, err := c.text.ReadLine()
	if err != nil {
		return "", err
	}

	b, err := base64.StdEncoding.DecodeString(line)

	return string(b), err
}

func (c *session) auth(rest string) error {
	way, said, _ := strings.Cut(rest, " ")

	var username, password string

	switch strings.ToUpper(way) {
	case "PLAIN":
		b, err := base64.StdEncoding.DecodeString(said)
		if err != nil {
			return err
		}

		if parts := strings.Split(string(b), "\x00"); len(parts) == 3 { //nolint:mnd // who for, who, password
			username, password = parts[1], parts[2]
		}
	case "LOGIN":
		var err error

		if username, err = c.ask("Username:"); err != nil {
			return err
		}

		if password, err = c.ask("Password:"); err != nil {
			return err
		}
	default:
		return c.say("504 5.5.4 Unrecognized authentication type")
	}

	if username != c.options.Username || password != c.options.Password {
		return c.say("535 5.7.8 Username and Password not accepted")
	}

	c.known = true

	return c.say("235 2.7.0 Accepted")
}

// address is the one in what follows MAIL or RCPT, like FROM:<a@b.c> BODY=8BITMIME.
func address(rest string) string {
	_, rest, _ = strings.Cut(rest, "<")
	a, _, _ := strings.Cut(rest, ">")

	return a
}

// Read is the email as the one who gets it reads it. Its addresses have a name
// when the email gives one.
func (e Email) Read() (mailer.Email, error) {
	m, err := mail.ReadMessage(strings.NewReader(string(e.Data)))
	if err != nil {
		return mailer.Email{}, err
	}

	out := mailer.Email{To: []string{}}

	out.Subject, err = new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	if err != nil {
		return out, err
	}

	from, err := m.Header.AddressList("From")
	if err != nil || len(from) != 1 {
		return out, errors.Join(err, errors.New("the email isn't from one address"))
	}

	out.From = named(from[0])

	to, err := m.Header.AddressList("To")
	if err != nil {
		return out, err
	}

	for _, a := range to {
		out.To = append(out.To, named(a))
	}

	_, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil {
		return out, err
	}

	parts := multipart.NewReader(m.Body, params["boundary"])

	for {
		p, err := parts.NextRawPart()
		if errors.Is(err, io.EOF) {
			return out, nil
		}

		if err != nil {
			return out, err
		}

		b, err := io.ReadAll(quotedprintable.NewReader(bufio.NewReader(p)))
		if err != nil {
			return out, err
		}

		// A mail server ends every line its way.
		text := strings.ReplaceAll(string(b), "\r\n", "\n")

		if strings.HasPrefix(p.Header.Get("Content-Type"), "text/html") {
			out.HTML = text
		} else {
			out.Text = text
		}
	}
}

// named is an address as the settings have it.
func named(a *mail.Address) string {
	if a.Name == "" {
		return a.Address
	}

	return a.Name + " <" + a.Address + ">"
}

// Addr is where the server listens.
func (s *Server) Addr() string { return net.JoinHostPort(Host, strconv.Itoa(s.Port)) }
