// Package config resolves where asentry keeps its files, and reads and writes
// the user's settings.
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
)

// EnvHome overrides the directory asentry keeps its files in, ~/.config/asentry.
const EnvHome = "ASENTRY_HOME"

// EnvDirectServer has asentry, when it is set to anything but empty, start a
// server it needs as a process of its own, instead of asking the OS's service
// manager to (see service.Service.Start).
const EnvDirectServer = "ASENTRY_DIRECT_SERVER"

// Paths locates asentry's files.
type Paths struct {
	// Home is the directory everything is in.
	Home string
	// IsDefault is whether Home is where an asentry told nothing looks.
	IsDefault bool
}

// New resolves Paths from the environment: $ASENTRY_HOME if set, else
// ~/.config/asentry.
func New() (Paths, error) {
	hd, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, err
	}

	def := filepath.Join(hd, ".config", "asentry")

	h := os.Getenv(EnvHome)
	if h == "" {
		return Paths{Home: def, IsDefault: true}, nil
	}

	abs, err := filepath.Abs(h)
	if err != nil {
		return Paths{}, err
	}

	return Paths{Home: abs, IsDefault: abs == def}, nil
}

// ConfigFile holds the user's settings (see Config).
func (p Paths) ConfigFile() string { return filepath.Join(p.Home, "config.json") }

// Queue is the directory of events waiting to be sent, a file each.
func (p Paths) Queue() string { return filepath.Join(p.Home, "queue") }

// ServerLock is held by the server for as long as it runs, so there is only one.
func (p Paths) ServerLock() string { return filepath.Join(p.Home, "server.lock") }

// ServerStop asks the server to stop, by being there.
func (p Paths) ServerStop() string { return filepath.Join(p.Home, "server.stop") }

// ServerLog has what the server prints, which is only something when it crashes.
func (p Paths) ServerLog() string { return filepath.Join(p.Home, "server.log") }

// HomeHash is short, and stands for Home where its path can't be used.
func (p Paths) HomeHash() string {
	sum := sha256.Sum256([]byte(p.Home))

	return hex.EncodeToString(sum[:4])
}

// Waiting is the directory of marks of when a session last reported that it
// waits for the user, a file each (see queue.Queue.Repeats).
func (p Paths) Waiting() string { return filepath.Join(p.Home, "waiting") }

// Turns is the directory of turns not known yet to have failed, a file each
// (see package settle).
func (p Paths) Turns() string { return filepath.Join(p.Home, "turns") }

// Names is the directory of what sessions were called in their first email, a file
// each (see package names).
func (p Paths) Names() string { return filepath.Join(p.Home, "names") }

// Backups is the directory of the files asentry changed, as they were before.
func (p Paths) Backups() string { return filepath.Join(p.Home, "backups") }

// LogFile records every event asentry was told about and what became of it.
func (p Paths) LogFile() string { return filepath.Join(p.Home, "asentry.log") }

// ClaudePlugin is the plugin Claude Code loads, through a link in each of its
// accounts' directories.
func (p Paths) ClaudePlugin() string { return filepath.Join(p.Home, "claude-plugin") }
