//go:build !darwin && !linux && !windows

package service

// Manager names the service manager the service is kept by: none here.
func (s *Service) Manager() string { return "" }

// Where is where the service is kept: nowhere here.
func (s *Service) Where() string { return "" }

// Install fails: asentry knows no service manager on this system.
func (s *Service) Install() error { return ErrUnsupported }

// Uninstall fails: asentry knows no service manager on this system.
func (s *Service) Uninstall() (bool, error) { return false, ErrUnsupported }

// Status fails: asentry knows no service manager on this system.
func (s *Service) Status() (State, error) { return State{Running: s.running()}, ErrUnsupported }

// Start fails: asentry knows no service manager to start the server with here.
func (s *Service) Start() error { return ErrUnsupported }

// installedExe is the program an installed service runs: none here.
func installedExe(string) string { return "" }

// DropJob has nothing to do, as Start doesn't.
func (s *Service) DropJob() error { return nil }
