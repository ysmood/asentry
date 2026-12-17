// Package launch starts asentry's background processes, detached from the agent
// whose hook asked for them, so they outlive both.
package launch

import (
	"os"
	"os/exec"
	"strings"

	"github.com/ysmood/asentry/pkg/config"
)

// SettleCommand is the hidden subcommand that waits to learn whether a turn
// failed (see package settle).
const SettleCommand = "__settle"

// Server starts the server of home p as a process of asentry's own. Any number
// may be started: every one but the first finds another running and exits.
func Server(exe string, p config.Paths) error { return start(exe, p, "server") }

// Ensure has home p's server started, the best way there is (see
// service.Service.Start), by a process in the background: that can take a moment
// an agent shouldn't wait.
func Ensure(exe string, p config.Paths) error { return start(exe, p, "server", "--detach") }

// Settle has the turn recorded in file waited for in the background.
func Settle(exe string, p config.Paths, file string) error {
	return start(exe, p, SettleCommand, file)
}

// start runs `exe args...` for home p in the background and returns without
// waiting for it.
func start(exe string, p config.Paths, args ...string) error {
	if err := os.MkdirAll(p.Home, 0o700); err != nil {
		return err
	}

	// Its output goes nowhere, rather than to the hook's: the agent would wait for
	// whoever holds that to finish.
	cmd := exec.Command(exe, args...)
	cmd.Env = env(p)
	// It pins no directory a user might want to remove.
	cmd.Dir = p.Home
	detach(cmd)

	if err := cmd.Start(); err != nil {
		return err
	}

	return cmd.Process.Release()
}

// env is this process's environment with the home pinned to p, which may have
// been given to this process otherwise (see agent.Claude).
func env(p config.Paths) []string {
	out := make([]string, 0, len(os.Environ())+1)

	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, config.EnvHome+"=") {
			out = append(out, kv)
		}
	}

	return append(out, config.EnvHome+"="+p.Home)
}
