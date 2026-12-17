//go:build !windows

package app

import (
	"os"
	"syscall"

	"github.com/ysmood/asentry/pkg/config"
)

// takeOver runs exe, which was replaced, as the server in place of this one. The
// process stays, so a service manager watching it sees it carry on.
func takeOver(_ config.Paths, exe string) error {
	return syscall.Exec(exe, []string{exe, "server"}, os.Environ()) //nolint:gosec // it is asentry itself
}
