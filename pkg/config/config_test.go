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
	c.ResendKey, c.From, c.To = key, "a@b.c", []string{"d@e.f"}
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
