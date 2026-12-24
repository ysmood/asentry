package service

import (
	"errors"
	"fmt"
	"html"
	"strings"

	"github.com/ysmood/asentry/pkg/version"
)

// The files each service manager is given are rendered here, whatever the OS
// being built for, so every one of them is tested everywhere.

// launchdLabel is the service's launchd label.
func (s *Service) launchdLabel() string { return "io.github.ysmood." + s.Name }

// jobName names the server Start has the service manager run on demand, where
// no service is installed: the service's name, with "-server".
func (s *Service) jobName() string { return s.Name + "-server" }

// jobLabel is the launchd label of the on-demand job (see jobPlist).
func (s *Service) jobLabel() string { return "io.github.ysmood." + s.jobName() }

// launchdPlist is the launchd agent running the server. KeepAlive restarts a
// server that crashed, but not one that exited cleanly — stopped, or because
// another server already holds the home.
func (s *Service) launchdPlist() string { return s.plist(s.launchdLabel(), s.Env, true) }

// jobPlist is the launchd job Start loads to run the server on demand where
// no agent is installed: the agent's, under a label of its own,
// and never restarted by launchd — whoever needs a server next starts it
// again, as they would one asentry started itself.
func (s *Service) jobPlist() string { return s.plist(s.jobLabel(), s.Env, false) }

// plist is a launchd job running `asentry server` under label with env, kept
// alive as the agent is when keepAlive.
func (s *Service) plist(label string, env []string, keepAlive bool) string {
	var b strings.Builder

	w := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	str := func(indent, v string) { w("%s<string>%s</string>", indent, html.EscapeString(v)) }

	w(`<?xml version="1.0" encoding="UTF-8"?>`)
	w(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">`)
	w(`<plist version="1.0">`)
	w(`<dict>`)
	w("\t<key>Label</key>")
	str("\t", label)
	w("\t<key>ProgramArguments</key>")
	w("\t<array>")
	str("\t\t", s.Exe)
	str("\t\t", "server")
	w("\t</array>")

	if len(env) > 0 {
		w("\t<key>EnvironmentVariables</key>")
		w("\t<dict>")

		for _, kv := range env {
			k, v, _ := strings.Cut(kv, "=")
			w("\t\t<key>%s</key>", html.EscapeString(k))
			str("\t\t", v)
		}

		w("\t</dict>")
	}

	for _, kv := range [][2]string{
		{"WorkingDirectory", s.Paths.Home},
		{"StandardOutPath", s.Paths.ServerLog()},
		{"StandardErrorPath", s.Paths.ServerLog()},
	} {
		w("\t<key>%s</key>", kv[0])
		str("\t", kv[1])
	}

	w("\t<key>RunAtLoad</key>\n\t<true/>")

	if keepAlive {
		w("\t<key>KeepAlive</key>\n\t<dict>\n\t\t<key>SuccessfulExit</key>\n\t\t<false/>\n\t</dict>")
	}

	w("</dict>\n</plist>")

	return b.String()
}

// systemdUnit is the systemd user unit running the server. Restart=on-failure
// restarts a server that crashed, but not one that exited cleanly: stopped, or
// because another server already holds the home.
func (s *Service) systemdUnit() string {
	var b strings.Builder

	w := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }

	w("[Unit]")
	w("Description=asentry server for %s", systemdEscape(s.Paths.Home))
	w("Documentation=" + version.Repo)
	w("")
	w("[Service]")
	w("ExecStart=%s server", systemdQuote(s.Exe, true))

	for _, kv := range s.Env {
		w("Environment=%s", systemdQuote(kv, false))
	}

	w("WorkingDirectory=%s", systemdEscape(s.Paths.Home))
	w("StandardOutput=append:%s", systemdEscape(s.Paths.ServerLog()))
	w("StandardError=inherit")
	w("Restart=on-failure")
	w("")
	w("[Install]")
	w("WantedBy=default.target")

	return b.String()
}

// systemdRunArgs are the arguments of the systemd-run that Start runs the server
// on demand with, where no unit is installed: a transient unit named unit, which
// systemd forgets once it is done (--collect). Values reach systemd over D-Bus,
// where nothing is expanded, so they need no escaping.
func (s *Service) systemdRunArgs(unit string) []string {
	args := []string{
		"--user", "--quiet", "--collect",
		"--unit=" + unit,
		"--working-directory=" + s.Paths.Home,
		"--property=StandardOutput=append:" + s.Paths.ServerLog(),
		"--property=StandardError=inherit",
	}

	for _, kv := range s.Env {
		args = append(args, "--setenv="+kv)
	}

	return append(args, "--", s.Exe, "server")
}

// systemdEscape escapes the specifiers systemd expands in a unit's values.
func systemdEscape(v string) string { return strings.ReplaceAll(v, "%", "%%") }

// systemdQuote quotes v as one word of a unit's value. In a command line
// (exec) a $ would also start a variable.
func systemdQuote(v string, exec bool) string {
	v = strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(systemdEscape(v))

	if exec {
		v = strings.ReplaceAll(v, "$", "$$")
	}

	return `"` + v + `"`
}

// errCmdUnsafe is a value the Windows Run entry can't pass through cmd.exe.
var errCmdUnsafe = errors.New(`a value holding " or % can't be passed to the server on Windows`)

// runCommand is the command line of the Windows Run entry: `asentry
// server --detach`, which starts the server in the background and returns, so the
// console window Windows opens for it at login closes again. A Run entry
// carries no environment, so one the server needs is set by cmd.exe first.
func (s *Service) runCommand() (string, error) {
	if strings.ContainsAny(s.Exe, `"%`) {
		return "", errCmdUnsafe
	}

	cmd := `"` + s.Exe + `" server --detach`

	var env []string

	for _, kv := range s.Env {
		if strings.ContainsAny(kv, `"%`) {
			return "", errCmdUnsafe
		}

		env = append(env, `set "`+kv+`"&&`)
	}

	if len(env) == 0 {
		return cmd, nil
	}

	return `cmd.exe /d /c ` + strings.Join(env, " ") + " " + cmd, nil
}
