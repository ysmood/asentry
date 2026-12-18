package config_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/event"
	"github.com/ysmood/got"
)

const key = "re_secret"

func write(t *testing.T, g got.G, content string) config.Paths {
	p := config.Paths{Home: t.TempDir()}
	g.E(os.WriteFile(p.ConfigFile(), []byte(content), 0o600))

	return p
}

func TestLoadDefaults(t *testing.T) {
	g := got.T(t)

	c, err := config.Load(config.Paths{Home: t.TempDir()})
	g.E(err)

	g.Eq(c.ResendKey, "")
	g.False(c.Ready())
	g.True(c.IncludeText)

	for _, k := range event.Kinds() {
		g.Desc("%s", k).Eq(c.Selects("claude", k), k != event.Start && k != event.End)
	}
}

// A setting a config file leaves out keeps its default.
func TestLoadPartial(t *testing.T) {
	g := got.T(t)

	c, err := config.Load(write(t, g, `{"resend_key": "`+key+`", "from": "a <a@b.c>", "to": ["d@e.f"]}`))
	g.E(err)

	g.Eq(c.ResendKey, key)
	g.Eq(c.Provider, config.Resend) // the only one there was
	g.True(c.Ready())
	g.True(c.IncludeText)
	g.True(c.Selects("claude", event.Done))
}

func TestSelectsPerAgent(t *testing.T) {
	g := got.T(t)

	c, err := config.Load(write(t, g, `{
		"events": ["done", "idle"],
		"agents": {"codex": {"events": ["failed"]}, "agy": {"events": []}, "opencode": {}}
	}`))
	g.E(err)

	g.True(c.Selects("claude", event.Idle))
	g.False(c.Selects("claude", event.Failed))

	g.True(c.Selects("codex", event.Failed))
	g.False(c.Selects("codex", event.Done))

	g.False(c.Selects("agy", event.Done))

	g.True(c.Selects("opencode", event.Done))
}

func TestLoadRefusesMistakes(t *testing.T) {
	g := got.T(t)

	_, err := config.Load(write(t, g, `{"events": ["finished"]}`))
	g.Has(err.Error(), `unknown event "finished"`)

	_, err = config.Load(write(t, g, `{"agents": {"claude": {"events": ["nope"]}}}`))
	g.Has(err.Error(), `unknown event "nope"`)

	_, err = config.Load(write(t, g, `{`))
	g.Err(err)

	_, err = config.Load(write(t, g, `{"provider": "pigeon"}`))
	g.Has(err.Error(), `unknown provider "pigeon"`)

	// The region becomes a part of the host the key is used with.
	_, err = config.Load(write(t, g, `{"provider": "ses", "ses": {"region": "x.evil.example/"}}`))
	g.Has(err.Error(), "isn't an AWS region")

	// The host is what the password is sent to.
	for smtp, want := range map[string]string{
		`{"host": "smtp.example.org/x", "port": 587}`:                    "isn't the name of a mail server",
		`{"host": "smtp.example.org", "port": 70000}`:                    "70000 isn't a port",
		`{"host": "smtp.example.org", "port": 587, "security": "maybe"}`: `unknown security "maybe"`,
	} {
		_, err = config.Load(write(t, g, `{"provider": "smtp", "smtp": `+smtp+`}`))
		g.Desc("%s", smtp).Has(err.Error(), want)
	}

	for _, bad := range []string{`{"from": "me"}`, `{"to": ["me@b.c", "you"]}`} {
		_, err = config.Load(write(t, g, bad))
		g.Desc("%s", bad).Err(err)
		g.Has(err.Error(), "isn't an email address")
	}
}

func TestSave(t *testing.T) {
	g := got.T(t)
	p := config.Paths{Home: t.TempDir()}

	c := config.Default()
	c.Provider, c.From, c.To = config.SES, "a@b.c", []string{"d@e.f"}
	c.SES = &config.SESAccess{AccessKeyID: "AKIA", SecretAccessKey: "s", Region: "eu-west-1"}
	g.True(c.Ready())
	c.ClaudeDirs = []string{"/somewhere"}
	g.E(c.Save(p))

	back, err := config.Load(p)
	g.E(err)
	g.Eq(back, c)

	if runtime.GOOS != "windows" {
		fi, err := os.Stat(p.ConfigFile())
		g.E(err)
		g.Eq(fi.Mode().Perm(), os.FileMode(0o600))
	}
}

func TestHome(t *testing.T) {
	g := got.T(t)
	home := t.TempDir()

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv(config.EnvHome, "")

	def := config.Paths{Home: filepath.Join(home, ".config", "asentry"), IsDefault: true}

	p, err := config.New()
	g.E(err)
	g.Eq(p, def)

	t.Setenv(config.EnvHome, def.Home)

	p, err = config.New()
	g.E(err)
	g.Eq(p, def) // agents needn't be told of it

	t.Setenv(config.EnvHome, filepath.Join(home, "elsewhere"))

	p, err = config.New()
	g.E(err)
	g.Eq(p, config.Paths{Home: filepath.Join(home, "elsewhere")})
}

func TestReady(t *testing.T) {
	g := got.T(t)
	ready := config.Config{Provider: config.SES, From: "a@b.c", To: []string{"d@e.f"}}

	g.False(ready.Ready())

	ready.SES = &config.SESAccess{AccessKeyID: "AKIA", SecretAccessKey: "s"}
	g.False(ready.Ready())

	ready.SES.Region = "eu-west-1"
	g.True(ready.Ready())

	ready.Provider = config.Resend // whose key is missing
	g.False(ready.Ready())

	// A mail server may ask for nobody.
	ready.Provider = config.SMTP
	g.False(ready.Ready())

	ready.SMTP = &config.SMTPAccess{Host: "localhost"}
	g.False(ready.Ready())

	ready.SMTP.Port = 25
	g.True(ready.Ready())
}
