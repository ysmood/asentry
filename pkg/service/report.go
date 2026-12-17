package service

import (
	"fmt"

	"github.com/ysmood/asentry/pkg/server"
)

// Action is what `asentry service` does.
type Action string

// The actions, as `asentry service` names them.
const (
	ActionStatus    Action = "status"
	ActionInstall   Action = "install"
	ActionUninstall Action = "uninstall"
)

// Actions is every action, in the order they are offered.
var Actions = []Action{ActionStatus, ActionInstall, ActionUninstall}

// Run carries out a and returns what to tell the user, a line each.
func (s *Service) Run(a Action) ([]string, error) {
	switch a {
	case ActionStatus:
		return s.statusLines()
	case ActionInstall:
		return s.install()
	case ActionUninstall:
		return s.uninstall()
	default:
		return nil, fmt.Errorf("unknown action %q: use install, uninstall or status", a)
	}
}

// install installs the service, then waits for the server it starts.
func (s *Service) install() ([]string, error) {
	before, err := s.Status()
	if err != nil {
		return nil, err
	}

	// One started on demand makes way, as the service manager wouldn't start it
	// again if it crashed. What is queued waits for the next.
	if before.Running && before.PID == 0 {
		if _, err := server.Stop(s.Paths); err != nil {
			return nil, err
		}
	}

	if err := s.DropJob(); err != nil {
		return nil, err
	}

	if err := s.Install(); err != nil {
		return nil, err
	}

	var lines []string

	if before.Installed && before.Current && before.Loaded {
		lines = append(lines, "Already installed: "+s.Where())
	} else {
		lines = append(lines, "Installed "+s.Where())
	}

	if err := server.AwaitStart(s.Paths); err != nil {
		return lines, err
	}

	lines = append(lines, "The server runs, and starts at login from now on.")

	if before.LingerOff {
		lines = append(lines, enableLinger)
	}

	return lines, nil
}

// enableLinger is the advice for a user whose systemd runs only while they are
// logged in.
const enableLinger = "To start the server at boot, and keep it running after you log out, run: loginctl enable-linger"

// uninstall removes the service, which ends the server if it runs that. The next
// event starts one on demand.
func (s *Service) uninstall() ([]string, error) {
	removed, err := s.Uninstall()
	if err != nil {
		return nil, err
	}

	if !removed {
		return []string{"The service isn't installed."}, nil
	}

	return []string{
		"Removed " + s.Where(),
		"The server no longer starts at login, but with the next event of an agent.",
	}, nil
}

// statusLines says whether the service is installed, and whether a server runs.
// On Linux it also says when the user's systemd runs only while they are logged
// in, and how to have it run from boot.
func (s *Service) statusLines() ([]string, error) {
	st, err := s.Status()
	if err != nil {
		return nil, err
	}

	var lines []string

	switch {
	case !st.Installed:
		lines = append(lines, "service  not installed")
	case st.Loaded:
		lines = append(lines, fmt.Sprintf("service  %s (%s, enabled)", s.Where(), s.Manager()))
	default:
		lines = append(lines, fmt.Sprintf("service  %s (%s, not enabled)", s.Where(), s.Manager()))
	}

	switch {
	case st.PID > 0:
		lines = append(lines, fmt.Sprintf("server   running, pid %d, started by the service", st.PID))
	case st.Running:
		lines = append(lines, "server   running, started by asentry")
	default:
		lines = append(lines, "server   not running, it starts with the next event of an agent")
	}

	if st.Installed && st.LingerOff {
		lines = append(lines, "linger   not enabled: the server starts at login and stops at logout")
	}

	if st.Installed && !st.Current {
		lines = append(lines, "The service was installed from another asentry: install it again to update it.")
	}

	if st.Installed && st.LingerOff {
		lines = append(lines, enableLinger)
	}

	return lines, nil
}
