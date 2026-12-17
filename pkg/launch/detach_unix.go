//go:build !windows

package launch

import (
	"os/exec"
	"syscall"
)

// detach puts the process in a session of its own, so neither the agent nor its
// terminal closing takes it down.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
