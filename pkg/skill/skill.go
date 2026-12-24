// Package skill has the skill that teaches an AI agent to use asentry, and puts it
// where agents look for skills.
package skill

import (
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ysmood/asentry/pkg/fsx"
)

// Text is the skill, a SKILL.md.
//
//go:embed SKILL.md
var Text string

// Name is what the skill is called, and its directory. It isn't asentry, as that
// is the plugin with the hooks, which Claude Code has among its skills.
const Name = "asentry-cli"

// mark is in every skill that Install wrote, of whichever version.
const mark = "<!-- `asentry skill install` wrote this file"

// Install writes the skill into skills, a directory of skills, and returns the
// file. One that is there is replaced, unless it isn't asentry's.
func Install(skills string) (string, error) {
	path := file(skills)

	found, err := ours(path)
	if err != nil {
		return "", err
	}

	if !found {
		if _, err := os.Lstat(path); err == nil {
			return "", fmt.Errorf("%s is there already and isn't asentry's: move it away first", path)
		}
	}

	// Others may be meant to read a project's.
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}

	return path, fsx.WriteFile(path, []byte(Text), 0o644)
}

// Remove takes the skill out of skills, a directory of skills. It returns the
// file, empty when there was none of asentry's.
func Remove(skills string) (string, error) {
	path := file(skills)

	found, err := ours(path)
	if err != nil || !found {
		return "", err
	}

	if err := os.Remove(path); err != nil {
		return "", err
	}

	// Unless the user has something of their own in it.
	_ = os.Remove(filepath.Dir(path))

	return path, nil
}

func file(skills string) string { return filepath.Join(skills, Name, "SKILL.md") }

// ours reports whether the file at path is there, and was written by Install.
func ours(path string) (bool, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}

	return strings.Contains(string(b), mark), err
}
