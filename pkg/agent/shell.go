package agent

import (
	"runtime"
	"strings"
)

// shellHook is a hook that an agent has a shell run.
type shellHook struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	// Timeout is in seconds.
	Timeout int `json:"timeout"`
}

// shellHook is the hook that has the agent of that name report to asentry.
func (e Env) shellHook(name string, timeout int) shellHook {
	return shellHook{Type: commandHook, Command: shellCommand(e.Exe, e.hookArgs(name)...), Timeout: timeout}
}

// shellCommand is the command line that has a shell run exe with args.
func shellCommand(exe string, args ...string) string {
	words := make([]string, 0, len(args)+1)
	for _, w := range append([]string{exe}, args...) {
		words = append(words, quote(w))
	}

	return strings.Join(words, " ")
}

// quote makes w one word to the shell: sh, or cmd.exe on Windows, where a path
// can't hold a double quote.
func quote(w string) string {
	const safe = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-./:"

	if w != "" && strings.Trim(w, safe) == "" {
		return w
	}

	if runtime.GOOS == "windows" {
		return `"` + w + `"`
	}

	return "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
}
