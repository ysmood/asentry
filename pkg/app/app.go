package app

import (
	"cmp"
	"os"
	"path/filepath"

	"github.com/ysmood/asentry/pkg/agent"
	"github.com/ysmood/asentry/pkg/config"
)

// What Claude Code tells the hooks of a session that is at claude.ai too: its id
// there, of one that has Remote Control on, and of one that runs in the cloud.
const (
	claudeBridgeEnv = "CLAUDE_CODE_BRIDGE_SESSION_ID"
	claudeRemoteEnv = "CLAUDE_CODE_REMOTE_SESSION_ID"
)

// agentEnv is what the agents need to know, for the asentry home p.
func agentEnv(p config.Paths, c config.Config) (agent.Env, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return agent.Env{}, err
	}

	exe, err := os.Executable()
	if err != nil {
		return agent.Env{}, err
	}

	return agent.Env{
		Paths:         p,
		UserHome:      home,
		Exe:           exe,
		ClaudeDir:     os.Getenv("CLAUDE_CONFIG_DIR"),
		ClaudeWeb:     cmp.Or(os.Getenv(claudeBridgeEnv), os.Getenv(claudeRemoteEnv)),
		ClaudeDirs:    c.ClaudeDirs,
		CodexHome:     os.Getenv("CODEX_HOME"),
		OpenCodeDir:   openCodeDir(home),
		OpenCodeState: openCodeState(home),
		Selects:       c.Selects,
	}, nil
}

// openCodeDir is where OpenCode looks for its config, on every OS.
func openCodeDir(home string) string {
	if d := os.Getenv("OPENCODE_CONFIG_DIR"); d != "" {
		return d
	}

	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "opencode")
	}

	return filepath.Join(home, ".config", "opencode")
}

// openCodeState is where OpenCode keeps its state, on every OS.
func openCodeState(home string) string {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "opencode")
	}

	return filepath.Join(home, ".local", "state", "opencode")
}
