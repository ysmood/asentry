package app_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/skill"
)

// skillIn is where the skill is in a directory of skills.
func skillIn(skills string) string { return filepath.Join(skills, "asentry-cli", "SKILL.md") }

// What someone does who wants their agent to know asentry.
func TestSkill(t *testing.T) {
	e := setup(t)
	e.configure(config.Default())
	e.E(os.MkdirAll(filepath.Join(e.home, ".claude-work", "projects"), 0o755))

	const command, install = "skill", "install"

	e.Eq(e.must("", command), skill.Text)

	read := func(path string) string {
		b, err := os.ReadFile(path)
		e.E(err)

		return string(b)
	}

	first := skillIn(filepath.Join(e.home, ".claude", "skills"))
	second := skillIn(filepath.Join(e.home, ".claude-work", "skills"))

	out := e.must("", command, install)
	e.Has(out, "Installed the skill: "+first+"\nInstalled the skill: "+second+"\n")
	e.Eq(read(first), skill.Text)

	// The one of an older asentry is brought up to date.
	e.E(os.WriteFile(second, []byte("<!-- `asentry skill install` wrote this file, long ago -->"), 0o600))
	e.must("", command, install)
	e.Eq(read(second), skill.Text)

	// It gets along with the plugin, which is a skill to Claude Code too.
	e.must("", "setup", "claude")
	e.Eq(read(first), skill.Text)

	project := filepath.Join("app", ".claude", "skills")
	e.Has(e.must("", command, install, "--dir", project), skillIn(project))
	e.Eq(read(skillIn(filepath.Join(e.home, project))), skill.Text)

	// One the user wrote stays.
	e.E(os.WriteFile(second, []byte("mine"), 0o600))

	out, code := e.run("", command, install)
	e.Eq(code, 1)
	e.Has(out, second+" is there already and isn't asentry's")

	out = e.must("", remove)
	e.Has(out, "Removed claude: "+first)
	e.False(strings.Contains(out, second))
	e.Eq(read(second), "mine")

	_, err := os.Lstat(filepath.Dir(first))
	e.Err(err)
}

func TestSkillRefuses(t *testing.T) {
	e := setup(t)

	for _, tc := range []struct {
		code int
		want string
		args []string
	}{
		{2, "unknown command \"instal\"\nDid you mean: asentry skill install", []string{"instal"}},
		{2, `unexpected argument "claude"`, []string{"install", "claude"}},
		{2, "--dir is empty", []string{"install", "--dir", ""}},
	} {
		out, code := e.run("", append([]string{"skill"}, tc.args...)...)
		e.Desc("%v", tc.args).Eq(code, tc.code)
		e.Desc("%v", tc.args).Has(out, tc.want)
	}

	e.E(os.RemoveAll(filepath.Join(e.home, ".claude")))

	out, code := e.run("", "skill", "install")
	e.Eq(code, 1)
	e.Has(out, "there is no claude on this machine\nFor another agent, name its directory of skills with --dir")
}

// What the skill tells an agent to run has to exist.
func TestSkillCommands(t *testing.T) {
	e := setup(t)

	// The one it tells never to run has no help, as an agent must never get to see any.
	text := strings.ReplaceAll(skill.Text, "`asentry hook`", "")
	code := strings.Join(regexp.MustCompile("(?s)```.*?```|`[^`\n]+`").FindAllString(text, -1), "\n")
	commands := regexp.MustCompile(`\basentry ((?:route |service |skill )?[a-z]+)((?: --[a-z]+)*)`).
		FindAllStringSubmatch(code, -1)
	e.Gt(len(commands), 20)

	flags := regexp.MustCompile(`--[a-z]+`)

	for _, c := range commands {
		args := append(strings.Fields(c[1]), "--help")
		out := e.must("", args...)
		e.Desc("%s", c[0]).Has(out, "asentry "+c[1]+" - ")

		for _, f := range flags.FindAllString(c[2], -1) {
			e.Desc("%s", c[0]).Has(out, f)
		}
	}
}
