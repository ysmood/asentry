// Package service has asentry's server started by the operating system's own
// service manager: launchd on macOS, systemd on Linux. It is adapted from
// ysmood/tm, which found out why.
//
// Start has the manager start the server on demand, so it runs apart from the app
// the agent was started in: a process keeps belonging to that app however it
// detaches, and goes down with it, or keeps it from quitting properly (see the
// OS's Start).
//
// Install has the server started at login too, so that what was queued before a
// reboot is sent without waiting for an agent's next event. On Windows that is a
// Run entry in the registry.
package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	"github.com/ysmood/asentry/pkg/config"
	"github.com/ysmood/asentry/pkg/server"
)

// ErrUnsupported is an operating system asentry knows no service manager of.
var ErrUnsupported = errors.New("there is no supported service manager on this system")

// Service is asentry's server for one home, as a service.
type Service struct {
	// Name names the service to the OS: "asentry" for the default home, and
	// "asentry-<hash>" for any other (see config.Paths.HomeHash), so each home can
	// have its own.
	Name string
	// Exe is the asentry binary the service runs.
	Exe string
	// Paths is the home whose server the service runs.
	Paths config.Paths
	// Env is what the server is given on top of what the service manager
	// provides, as KEY=VALUE (see pinnedEnv).
	Env []string

	// home is the user's home directory, and configDir the user's config
	// directory: per-user units live under them.
	home, configDir string
	// lingerDir is where systemd-logind marks the users it starts a systemd for
	// at boot, a file each (Linux only).
	lingerDir string
	// run runs one of the service manager's commands and returns its output.
	run func(name string, args ...string) (string, error)
}

// State is what Status finds.
type State struct {
	// Installed is whether the service's file — or registry entry — exists.
	Installed bool
	// Current is whether what is installed is what Install would install now: a
	// service installed from an asentry since moved, or from another version,
	// isn't.
	Current bool
	// Loaded is whether the service manager has the service: launchd has it
	// loaded, systemd has it enabled. Always Installed on Windows.
	Loaded bool
	// LingerOff is whether systemd runs the service only from the user's login
	// to their logout, as lingering is off for them (`loginctl enable-linger`
	// turns it on). Linux only: always false elsewhere.
	LingerOff bool
	// PID is the process id of the server the service manager runs, 0 when it
	// runs none (or doesn't track one).
	PID int
	// Running is whether the home has a server running, the service's or not.
	Running bool
}

// New describes the service running home p's server from exe, keeping what it
// needs from environ (see pinnedEnv).
func New(exe string, p config.Paths, environ []string) (*Service, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}

	configDir := lookupEnv(environ, "XDG_CONFIG_HOME")
	if configDir == "" {
		configDir = filepath.Join(home, ".config")
	}

	return newService(exe, p, environ, home, configDir), nil
}

func newService(exe string, p config.Paths, environ []string, home, configDir string) *Service {
	name := "asentry"
	if !isUsersOwn(p) {
		name += "-" + p.HomeHash()
	}

	return &Service{
		Name:      name,
		Exe:       exe,
		Paths:     p,
		Env:       pinnedEnv(p, environ),
		home:      home,
		configDir: configDir,
		lingerDir: "/var/lib/systemd/linger",
		run:       run,
	}
}

// isUsersOwn reports whether p is where the user's asentry is by default. It asks
// the system for the user's home directory: $HOME can be another, as in a test,
// and the names of services are the same for both.
func isUsersOwn(p config.Paths) bool {
	u, err := user.Current()

	return err == nil && p.Home == filepath.Join(u.HomeDir, ".config", "asentry")
}

// keptEnv is what the server keeps of the environment it is first started from,
// as a service manager starts it with next to none: how to reach the network.
var keptEnv = []string{
	config.EnvResendURL, config.EnvSESURL,
	"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy",
	"SSL_CERT_FILE", "SSL_CERT_DIR",
}

// pinnedEnv is the part of environ the server must keep when a service manager
// starts it, with where its home is, when that isn't the default.
func pinnedEnv(p config.Paths, environ []string) []string {
	var env []string

	// A service manager gives it the user's home directory, not $HOME.
	if !isUsersOwn(p) {
		env = append(env, config.EnvHome+"="+p.Home)
	}

	for _, k := range keptEnv {
		if v := lookupEnv(environ, k); v != "" {
			env = append(env, k+"="+v)
		}
	}

	return env
}

// lookupEnv is key's value in environ, empty when unset.
func lookupEnv(environ []string, key string) string {
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok && k == key {
			return v
		}
	}

	return ""
}

// running reports whether the home has a server running, whoever started it.
func (s *Service) running() bool {
	return server.Running(s.Paths)
}

// installFile writes the service's file, creating its directory and the home
// the server runs in (a service manager won't start a process in a missing
// directory).
func (s *Service) installFile(path, content string) error {
	if err := os.MkdirAll(s.Paths.Home, 0o700); err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	return os.WriteFile(path, []byte(content), 0o644) //nolint:gosec // a unit file is read by the service manager
}

// programGone reports whether the installed service runs a program that is no
// longer there: asentry was moved, or removed, since it was installed. The service
// manager can't start that, and launchd doesn't say so: it takes a kickstart
// of it and never answers.
func (s *Service) programGone() bool {
	b, err := os.ReadFile(s.Where())
	if err != nil {
		return false
	}

	exe := installedExe(string(b))
	if exe == "" {
		return false
	}

	_, err = os.Stat(exe)

	return errors.Is(err, fs.ErrNotExist)
}

// fileState fills in what a service kept as a file reports: whether it exists,
// and whether it holds content.
func fileState(path, content string) (installed, current bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return false, false
	}

	return true, string(b) == content
}

// runTimeout bounds how long a service manager's command may take: launchctl kickstart, for one,
// never returns for an agent whose program is gone.
var runTimeout = 15 * time.Second

// run runs a command and returns its combined output, trimmed, with the
// output folded into the error when it fails, or when it takes longer than
// runTimeout, when it is killed.
func run(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()

	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	s := strings.TrimSpace(string(out))

	if ctx.Err() != nil {
		return s, fmt.Errorf("%s %s: no answer in %s", name, strings.Join(args, " "), runTimeout)
	}

	if err != nil {
		if s != "" {
			return s, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, s)
		}

		return s, fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}

	return s, nil
}
