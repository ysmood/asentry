package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/mail"
	"os"
	"slices"

	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/asentry/pkg/fsx"
	"github.com/ysmood/asentry/pkg/ses"
	"github.com/ysmood/asentry/pkg/smtp"
)

// EnvResendURL and EnvSESURL have asentry use other APIs than the real ones, for
// tests.
const (
	EnvResendURL = "ASENTRY_RESEND_URL"
	EnvSESURL    = "ASENTRY_SES_URL"
)

// The services that can send the emails.
const (
	Resend = "resend"
	SES    = "ses"
	SMTP   = "smtp"
)

// Config is the user's settings.
type Config struct {
	// Provider is the service that sends the emails: Resend, SES, or SMTP for a mail
	// server.
	Provider string `json:"provider"`
	// ResendKey is the user's API key of Resend. It is a secret: never print or
	// log it.
	ResendKey string `json:"resend_key,omitempty"`
	// SES is the user's access to Amazon SES.
	SES *SESAccess `json:"ses,omitempty"`
	// SMTP is the user's access to a mail server.
	SMTP *SMTPAccess `json:"smtp,omitempty"`
	// From is the address emails come from, which the service must allow, and
	// To the addresses they go to. Each may have a name, as in "Me <me@x.org>".
	From string   `json:"from"`
	To   []string `json:"to"`
	// Routes send the events of some to other addresses than To. The first that is
	// for an event has it.
	Routes []Route `json:"routes,omitempty"`
	// Events are the kinds to report.
	Events []event.Kind `json:"events"`
	// Agents overrides settings for one agent, by its name.
	Agents map[string]Agent `json:"agents,omitempty"`
	// IncludeText is whether to send what the agent wrote, not only what
	// happened and where.
	IncludeText bool `json:"include_text"`
	// ClaudeDirs are Claude Code config directories setup can't find by itself.
	ClaudeDirs []string `json:"claude_dirs,omitempty"`
}

// SESAccess is an access key of AWS, and the region to use SES in. The secret is
// one: never print or log it.
type SESAccess struct {
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	Region          string `json:"region"`
}

// SMTPAccess is a mail server, and the user's account with it. The password is a
// secret: never print or log it.
type SMTPAccess struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	// Username is empty for a server that asks for none.
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	// Security is how the connection is kept private: smtp.TLS, smtp.StartTLS or
	// smtp.None. When empty, see smtp.SecurityOf.
	Security string `json:"security,omitempty"`
}

// Agent is the settings of one agent.
type Agent struct {
	// Events replaces Config.Events for the agent. An empty list reports none of
	// its events, a missing one leaves Config.Events in force.
	Events []event.Kind `json:"events"`
}

// Default is the settings of a user who chose nothing yet.
func Default() Config {
	return Config{Events: event.Defaults(), IncludeText: true}
}

// Load reads the settings. Those a config file leaves out, or all of them when
// there is none, are the defaults.
func Load(p Paths) (Config, error) {
	c := Default()

	b, err := os.ReadFile(p.ConfigFile())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return c, err
	}

	if err == nil {
		if err := json.Unmarshal(b, &c); err != nil {
			return c, fmt.Errorf("%s: %w", p.ConfigFile(), err)
		}
	}

	// Of before there was a choice.
	if c.Provider == "" && c.ResendKey != "" {
		c.Provider = Resend
	}

	if err := c.check(); err != nil {
		return c, fmt.Errorf("%s: %w", p.ConfigFile(), err)
	}

	return c, nil
}

// Save writes the settings, readable by the user only as they hold a secret.
func (c Config) Save(p Paths) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}

	return fsx.WriteFile(p.ConfigFile(), append(b, '\n'), 0o600)
}

// Ready reports whether the settings have all it takes to send an email.
func (c Config) Ready() bool { return c.HasKey() && c.From != "" && len(c.To) > 0 }

// HasKey reports whether there is a key for the service.
func (c Config) HasKey() bool {
	switch c.Provider {
	case Resend:
		return c.ResendKey != ""
	case SES:
		return c.SES != nil && c.SES.AccessKeyID != "" && c.SES.SecretAccessKey != "" && c.SES.Region != ""
	case SMTP:
		return c.SMTP != nil && c.SMTP.Host != "" && c.SMTP.Port != 0
	}

	return false
}

// Selects reports whether the user wants to hear of agent's events of kind k.
func (c Config) Selects(agent string, k event.Kind) bool {
	if a, ok := c.Agents[agent]; ok && a.Events != nil {
		return slices.Contains(a.Events, k)
	}

	return slices.Contains(c.Events, k)
}

// check finds what a mail server can't be reached with.
func (a *SMTPAccess) check() error {
	const maxPort = 65535

	if a == nil {
		return nil
	}

	if err := smtp.CheckHost(a.Host); err != nil && a.Host != "" {
		return err
	}

	if a.Port < 0 || a.Port > maxPort {
		return fmt.Errorf("%d isn't a port", a.Port)
	}

	return smtp.CheckSecurity(a.Security)
}

// CheckAddress says what is wrong with an email address.
func CheckAddress(s string) error {
	if _, err := mail.ParseAddress(s); err != nil {
		return fmt.Errorf("%q isn't an email address", s)
	}

	return nil
}

// check finds settings that would silently do nothing.
func (c Config) check() error {
	kinds := slices.Clone(c.Events)
	for _, a := range c.Agents {
		kinds = append(kinds, a.Events...)
	}

	for _, k := range kinds {
		if !k.Valid() {
			return fmt.Errorf("unknown event %q, it must be one of %v", k, event.Kinds())
		}
	}

	if !slices.Contains([]string{"", Resend, SES, SMTP}, c.Provider) {
		return fmt.Errorf("unknown provider %q, it must be %s, %s or %s", c.Provider, Resend, SES, SMTP)
	}

	if err := c.SMTP.check(); err != nil {
		return err
	}

	// It becomes a part of the URL the key is used with.
	if c.SES != nil && c.SES.Region != "" {
		if err := ses.CheckRegion(c.SES.Region); err != nil {
			return err
		}
	}

	addresses := c.To
	if c.From != "" {
		addresses = append([]string{c.From}, c.To...)
	}

	for _, a := range addresses {
		if err := CheckAddress(a); err != nil {
			return err
		}
	}

	for _, r := range c.Routes {
		if err := r.Check(); err != nil {
			return err
		}
	}

	return nil
}
