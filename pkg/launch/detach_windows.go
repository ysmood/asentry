//go:build windows

package launch

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// detach has the process survive the agent and its console closing:
// DETACHED_PROCESS gives it no console, CREATE_NEW_PROCESS_GROUP isolates it
// from Ctrl-C, and HideWindow avoids flashing a window.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP,
		HideWindow:    true,
	}
}
